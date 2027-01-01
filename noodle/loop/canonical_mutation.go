package loop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/reducer"
	"github.com/poteto/noodle/internal/state"
)

type MutationOutcome string

const (
	MutationApplied          MutationOutcome = "applied"
	MutationDuplicateApplied MutationOutcome = "duplicate_applied"
	MutationConflict         MutationOutcome = "conflict"
)

type MutationFailureKind string

const (
	MutationFailureValidation  MutationFailureKind = "validation"
	MutationFailureReduction   MutationFailureKind = "reduction"
	MutationFailurePersistence MutationFailureKind = "persistence"
	MutationFailureConflict    MutationFailureKind = "conflict"
)

type ProjectionStatus string

const (
	ProjectionNotAttempted ProjectionStatus = "not_attempted"
	ProjectionCurrent      ProjectionStatus = "current"
	ProjectionRegenerated  ProjectionStatus = "regenerated"
	ProjectionPending      ProjectionStatus = "pending"
	ProjectionFailed       ProjectionStatus = "failed"
)

type MutationError struct {
	Kind MutationFailureKind
	Err  error
}

func (e *MutationError) Error() string {
	return fmt.Sprintf("canonical mutation %s: %v", e.Kind, e.Err)
}

func (e *MutationError) Unwrap() error {
	return e.Err
}

type MutationResult struct {
	Outcome          MutationOutcome
	CanonicalEventID ingest.EventID
	Projection       ProjectionStatus
	Failure          *MutationError
	ProjectionError  error
}

func (r MutationResult) Err() error {
	if r.Failure != nil {
		return r.Failure
	}
	if r.ProjectionError != nil {
		return fmt.Errorf("canonical mutation is durable but projection regeneration failed: %w", r.ProjectionError)
	}
	return nil
}

type CanonicalMutation struct {
	EventType      ingest.EventType
	Payload        json.RawMessage
	MutationID     string
	IdempotencyKey string
	PayloadDigest  string
	Actor          string
	Reason         string
	OrderID        string
	StageID        string
	AttemptID      string
}

// NewCanonicalMutation creates an externally retryable mutation envelope.
// Reusing an idempotency key with different content is reported as a conflict.
func NewCanonicalMutation(
	idempotencyKey string,
	eventType ingest.EventType,
	payload any,
	actor string,
	reason string,
) (CanonicalMutation, error) {
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey == "" {
		return CanonicalMutation{}, errors.New("canonical mutation idempotency key is empty")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return CanonicalMutation{}, fmt.Errorf("encode canonical mutation payload: %w", err)
	}
	mutation := CanonicalMutation{
		EventType:      eventType,
		Payload:        raw,
		MutationID:     mutationIDForKey(idempotencyKey),
		IdempotencyKey: idempotencyKey,
		PayloadDigest:  payloadDigest(raw),
		Actor:          strings.TrimSpace(actor),
		Reason:         strings.TrimSpace(reason),
	}
	if err := populateMutationIdentity(&mutation); err != nil {
		return CanonicalMutation{}, err
	}
	return mutation, nil
}

// CanonicalMutationExecutor serializes canonical reduction, snapshot writes,
// in-memory commits, and projection regeneration.
type CanonicalMutationExecutor struct {
	loop *Loop
	mu   sync.Mutex

	testHooks canonicalMutationTestHooks
}

type canonicalMutationTestHooks struct {
	beforeSnapshotWrite func()
	afterSnapshotWrite  func()
	afterProjection     func()
	writeProjection     func() error
}

func (l *Loop) canonicalMutationExecutor() *CanonicalMutationExecutor {
	l.canonicalMutationOnce.Do(func() {
		l.canonicalMutations = &CanonicalMutationExecutor{loop: l}
	})
	return l.canonicalMutations
}

func (e *CanonicalMutationExecutor) Apply(mutation CanonicalMutation) MutationResult {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := validateCanonicalMutation(mutation); err != nil {
		return mutationFailure(MutationFailureValidation, err)
	}

	if mutation.MutationID != "" {
		if prior, ok := e.loop.appliedMutations[mutation.MutationID]; ok {
			if prior.MutationType != string(mutation.EventType) ||
				prior.PayloadDigest != mutation.PayloadDigest ||
				prior.Actor != mutation.Actor ||
				prior.Reason != mutation.Reason {
				return MutationResult{
					Outcome:    MutationConflict,
					Projection: ProjectionNotAttempted,
					Failure: &MutationError{
						Kind: MutationFailureConflict,
						Err:  fmt.Errorf("mutation id %q was already applied with different content", mutation.MutationID),
					},
				}
			}
			result := MutationResult{
				Outcome:          MutationDuplicateApplied,
				CanonicalEventID: ingest.EventID(prior.EventID),
				Projection:       ProjectionCurrent,
			}
			if e.loop.projectionDirty {
				e.regenerateProjectionForResult(&result)
			}
			return result
		}
	}

	eventID := ingest.EventID(e.loop.eventCounter.Add(1))
	if mutation.MutationID == "" {
		mutation.MutationID = mutationIDForEvent(eventID, mutation.EventType, mutation.PayloadDigest)
	}
	return e.applyLocked(mutation, eventID)
}

func (e *CanonicalMutationExecutor) ApplyEvent(eventType ingest.EventType, payload any) MutationResult {
	raw, err := json.Marshal(payload)
	if err != nil {
		return mutationFailure(MutationFailureValidation, fmt.Errorf("encode canonical event payload: %w", err))
	}
	mutation := CanonicalMutation{
		EventType:     eventType,
		Payload:       raw,
		PayloadDigest: payloadDigest(raw),
	}
	if err := populateMutationIdentity(&mutation); err != nil {
		return mutationFailure(MutationFailureValidation, err)
	}
	return e.Apply(mutation)
}

func (e *CanonicalMutationExecutor) applyLocked(mutation CanonicalMutation, eventID ingest.EventID) MutationResult {
	now := timeNowUTC(e.loop.deps.Now)
	event := ingest.StateEvent{
		ID:        eventID,
		Source:    string(ingest.SourceInternal),
		Type:      string(mutation.EventType),
		Timestamp: now,
		Payload:   append(json.RawMessage(nil), mutation.Payload...),
	}

	next, effects, err := reducer.Reduce(e.loop.canonical.Clone(), event)
	if err != nil {
		return mutationFailure(MutationFailureReduction, fmt.Errorf("reduce %s: %w", mutation.EventType, err))
	}
	nextLedger := cloneEffectLedger(e.loop.effectLedger)
	for _, effect := range effects {
		nextLedger.Record(effect)
	}
	nextRegistry := e.loop.appliedMutations.Clone()
	nextRegistry[mutation.MutationID] = reducer.AppliedMutation{
		MutationID:    mutation.MutationID,
		MutationType:  string(mutation.EventType),
		EventID:       uint64(eventID),
		PayloadDigest: mutation.PayloadDigest,
		Actor:         mutation.Actor,
		Reason:        mutation.Reason,
		AppliedAt:     now,
	}

	e.callTestHook(e.testHooks.beforeSnapshotWrite)
	if err := e.writeSnapshotLocked(next, nextLedger, nextRegistry, now); err != nil {
		return mutationFailure(MutationFailurePersistence, err)
	}

	e.loop.canonical = next
	e.loop.effectLedger = nextLedger
	e.loop.appliedMutations = nextRegistry
	e.loop.projectionDirty = true
	e.callTestHook(e.testHooks.afterSnapshotWrite)

	result := MutationResult{
		Outcome:          MutationApplied,
		CanonicalEventID: eventID,
		Projection:       ProjectionPending,
	}
	e.regenerateProjectionForResult(&result)
	e.callTestHook(e.testHooks.afterProjection)
	if len(effects) > 0 {
		e.loop.logger.Debug("canonical effects emitted", "type", string(mutation.EventType), "count", len(effects))
	}
	return result
}

func (e *CanonicalMutationExecutor) regenerateProjectionForResult(result *MutationResult) {
	if !e.loop.canonicalLoaded {
		e.loop.projectionDirty = true
		result.Projection = ProjectionPending
		return
	}
	if err := e.writeProjectionLocked(); err != nil {
		e.loop.projectionDirty = true
		result.Projection = ProjectionFailed
		result.ProjectionError = err
		return
	}
	e.loop.projectionDirty = false
	result.Projection = ProjectionRegenerated
}

func (e *CanonicalMutationExecutor) EnsureProjection() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.loop.projectionDirty {
		return nil
	}
	if !e.loop.canonicalLoaded {
		return nil
	}
	if err := e.writeProjectionLocked(); err != nil {
		return err
	}
	e.loop.projectionDirty = false
	return nil
}

func (e *CanonicalMutationExecutor) RegenerateProjection() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.writeProjectionLocked(); err != nil {
		e.loop.projectionDirty = true
		return err
	}
	e.loop.projectionDirty = false
	return nil
}

func (e *CanonicalMutationExecutor) writeProjectionLocked() error {
	if e.testHooks.writeProjection != nil {
		return e.testHooks.writeProjection()
	}
	return e.loop.writeProjectionStateFromCanonical()
}

func (e *CanonicalMutationExecutor) PersistCheckpoint() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.writeSnapshotLocked(
		e.loop.canonical.Clone(),
		cloneEffectLedger(e.loop.effectLedger),
		e.loop.appliedMutations.Clone(),
		timeNowUTC(e.loop.deps.Now),
	)
}

func (e *CanonicalMutationExecutor) callTestHook(hook func()) {
	if hook != nil {
		hook()
	}
}

func (e *CanonicalMutationExecutor) writeSnapshotLocked(
	canonicalState state.State,
	ledger *reducer.EffectLedger,
	appliedMutations reducer.AppliedMutationRegistry,
	generatedAt time.Time,
) error {
	path := e.loop.canonicalSnapshotPath()
	if path == "" {
		return errors.New("canonical snapshot path is unavailable")
	}
	snapshot := reducer.BuildSnapshot(canonicalState, ledger, generatedAt, appliedMutations)
	return reducer.WriteSnapshotAtomic(path, snapshot)
}

func cloneEffectLedger(ledger *reducer.EffectLedger) *reducer.EffectLedger {
	if ledger == nil {
		return reducer.NewEffectLedger()
	}
	return restoreEffectLedger(ledger.All())
}

func mutationFailure(kind MutationFailureKind, err error) MutationResult {
	return MutationResult{
		Projection: ProjectionNotAttempted,
		Failure:    &MutationError{Kind: kind, Err: err},
	}
}
