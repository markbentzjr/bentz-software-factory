package loop

import (
	"errors"
	"fmt"
	"strings"

	"github.com/poteto/noodle/internal/stringx"
)

type cancellationPreservationError struct {
	err error
}

func (e *cancellationPreservationError) Error() string {
	return e.err.Error()
}

func (e *cancellationPreservationError) Unwrap() error {
	return e.err
}

type cancellationMetadataError struct {
	err error
}

func (e *cancellationMetadataError) Error() string {
	return e.err.Error()
}

func (e *cancellationMetadataError) Unwrap() error {
	return e.err
}

// cancellationPreservationRecord builds the cancellation record monotonically.
// Identity captured before an irreversible kill is never replaced by weaker
// post-kill metadata; post-kill inspection only refreshes mutable dirty and
// checkpoint state.
func (l *Loop) cancellationPreservationRecord(cook *cookHandle) (*worktreePreservation, error) {
	fresh, err := l.buildWorktreePreservationWithError(cook, failureKindCancellation, nil)
	if err != nil {
		metadataErr := &cancellationMetadataError{err: fmt.Errorf("read spawn delivery metadata: %w", err)}
		if fresh != nil {
			fresh.MetadataError = appendPreservationMetadataError(fresh.MetadataError, metadataErr.Error())
			record := mergeCancellationPreservationRecords(cook.preservation, fresh)
			record.FailureKind = failureKindCancellation
			cook.failureKind = failureKindCancellation
			cook.preservation = record
			return record, metadataErr
		}
		if cook != nil && cook.preservation != nil {
			record := *cook.preservation
			record.FailureKind = failureKindCancellation
			record.MetadataError = appendPreservationMetadataError(record.MetadataError, metadataErr.Error())
			cook.failureKind = failureKindCancellation
			cook.preservation = &record
			return &record, metadataErr
		}
		return nil, metadataErr
	}
	record := mergeCancellationPreservationRecords(cook.preservation, fresh)
	if record == nil {
		return nil, nil
	}
	record.FailureKind = failureKindCancellation
	cook.failureKind = failureKindCancellation
	cook.preservation = record
	return record, nil
}

func mergeCancellationPreservationRecords(base, fresh *worktreePreservation) *worktreePreservation {
	if base == nil {
		return fresh
	}
	if fresh == nil {
		record := *base
		return &record
	}
	merged := *fresh
	if base.OrderID != "" {
		merged.OrderID = base.OrderID
	}
	merged.StageIndex = base.StageIndex
	if base.SessionID != "" {
		merged.SessionID = base.SessionID
	}
	if base.WorktreeName != "" {
		merged.WorktreeName = base.WorktreeName
	}
	if base.WorktreePath != "" {
		merged.WorktreePath = base.WorktreePath
	}
	if base.Branch != "" {
		merged.Branch = base.Branch
	}
	if base.Head != "" {
		merged.Head = base.Head
	}
	if base.WorktreeHead != "" {
		merged.WorktreeHead = base.WorktreeHead
	}
	if base.RemoteBranch != "" {
		merged.RemoteBranch = base.RemoteBranch
		if base.RemoteHead != "" {
			merged.RemoteHead = base.RemoteHead
		} else if fresh.RemoteBranch != base.RemoteBranch {
			merged.RemoteHead = ""
		}
	}
	merged.Mode = strongerCancellationMode(base.Mode, fresh.Mode)
	if base.CheckpointPath != "" && merged.CheckpointPath == "" {
		merged.CheckpointPath = base.CheckpointPath
		merged.UntrackedFiles = base.UntrackedFiles
	}
	merged.MetadataError = appendPreservationMetadataError(base.MetadataError, fresh.MetadataError)
	return &merged
}

func strongerCancellationMode(base, fresh string) string {
	base = stringx.Normalize(base)
	fresh = stringx.Normalize(fresh)
	if base == "remote" || fresh == "remote" {
		return "remote"
	}
	if base != "" {
		return base
	}
	return fresh
}

func appendPreservationMetadataError(existing, next string) string {
	existing = strings.TrimSpace(existing)
	next = strings.TrimSpace(next)
	if existing == "" {
		return next
	}
	if next == "" || strings.Contains(existing, next) {
		return existing
	}
	return existing + "; " + next
}

func cancellationRuntimeName(cook *cookHandle) string {
	if cook == nil {
		return ""
	}
	if runtimeName := stringx.Normalize(cook.dispatchedRuntime); runtimeName != "" {
		return runtimeName
	}
	return stringx.Normalize(cook.stage.Runtime)
}

// remoteDeliveryBranchForRuntime is the bounded legacy repair fallback for
// remote dispatchers that write noodle/<session> delivery metadata at spawn.
// New delivery identity must come from dispatcher metadata; this is not a
// general remote-capability classification.
func remoteDeliveryBranchForRuntime(runtimeName, sessionID string) string {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return ""
	}
	switch stringx.Normalize(runtimeName) {
	case "devin", "sprites":
		return "noodle/" + sessionID
	default:
		return ""
	}
}

func dispatchKnownRemoteBranch(cook *cookHandle) string {
	return remoteDeliveryBranchForRuntime(cancellationRuntimeName(cook), cookSessionID(cook))
}

// persistCancellationBaseline writes the branch/head/path recovery metadata
// before cancellation irreversibly stops the session. The post-stop finalizer
// refreshes this record with a dirty-work checkpoint.
func (l *Loop) persistCancellationBaseline(cook *cookHandle) error {
	hadDurableBaseline := cook != nil && cook.preservation != nil
	record, err := l.cancellationPreservationRecord(cook)
	if err != nil {
		var metadataErr *cancellationMetadataError
		if !hadDurableBaseline || !errors.As(err, &metadataErr) {
			return err
		}
	}
	if record == nil {
		return nil
	}
	if err := l.persistWorktreePreservationMetadata(cook); err != nil {
		return &cancellationPreservationError{err: fmt.Errorf("persist cancellation recovery baseline: %w", err)}
	}
	return nil
}

func (l *Loop) finalizeCancellationPreservation(cook *cookHandle) error {
	if _, err := l.prepareCancellationPreservation(cook); err != nil {
		return &cancellationPreservationError{err: err}
	}
	if err := l.persistWorktreePreservationMetadata(cook); err != nil {
		return &cancellationPreservationError{err: fmt.Errorf("persist cancellation recovery metadata: %w", err)}
	}
	return nil
}

func (l *Loop) prepareCancellationPreservation(cook *cookHandle) (*worktreePreservation, error) {
	record, err := l.cancellationPreservationRecord(cook)
	if err != nil && record == nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	if record.Dirty {
		checkpointPath, err := l.writeCancellationCheckpoint(record)
		if err != nil {
			return record, fmt.Errorf("preserve dirty cook worktree checkpoint: %w", err)
		}
		record.CheckpointPath = checkpointPath
	}
	return record, nil
}

// forceKillCookDuringShutdown is the emergency cleanup variant of the shared
// preserve-then-kill invariant. Shutdown cannot refuse process cleanup, so
// metadata degradation is made durable where possible and surfaced in logs,
// but the force kill still proceeds.
func (l *Loop) forceKillCookDuringShutdown(cook *cookHandle) error {
	if cook == nil || cook.session == nil {
		return fmt.Errorf("force kill session missing")
	}
	l.persistCancellationBaselineForShutdown(cook)
	return cook.session.ForceKill()
}

func (l *Loop) preserveActiveCooksForShutdown() {
	for _, cook := range l.cooks.activeCooksByOrder {
		l.persistCancellationBaselineForShutdown(cook)
	}
	for _, cook := range l.cooks.adoptedCooks {
		l.persistCancellationBaselineForShutdown(cook)
	}
}

func (l *Loop) persistCancellationBaselineForShutdown(cook *cookHandle) {
	if cook == nil {
		return
	}
	err := l.persistCancellationBaseline(cook)
	if err == nil {
		return
	}
	var metadataErr *cancellationMetadataError
	if errors.As(err, &metadataErr) {
		tombstone := l.cancellationMetadataTombstone(cook, metadataErr)
		cook.failureKind = failureKindCancellation
		cook.preservation = tombstone
		applyPreservationMergeIdentity(cook)
		if persistErr := l.persistWorktreePreservationMetadata(cook); persistErr != nil {
			l.logger.Warn("shutdown cancellation metadata degraded and tombstone persistence failed",
				"order", cook.orderID,
				"session", cookSessionID(cook),
				"metadata_error", metadataErr,
				"persistence_error", persistErr)
		} else {
			l.logger.Warn("shutdown cancellation delivery metadata degraded; preserved tombstone",
				"order", cook.orderID,
				"session", cookSessionID(cook),
				"error", metadataErr)
		}
		return
	}
	l.logger.Warn("shutdown cancellation preservation baseline failed",
		"order", cook.orderID,
		"session", cookSessionID(cook),
		"error", err)
}

func (l *Loop) cancellationMetadataTombstone(cook *cookHandle, cause error) *worktreePreservation {
	var record worktreePreservation
	if cook.preservation != nil {
		record = *cook.preservation
	}
	record.OrderID = cook.orderID
	record.StageIndex = cook.stageIndex
	if record.SessionID == "" {
		record.SessionID = cookSessionID(cook)
	}
	if record.WorktreeName == "" {
		record.WorktreeName = strings.TrimSpace(cook.worktreeName)
	}
	if record.WorktreePath == "" {
		record.WorktreePath = strings.TrimSpace(cook.worktreePath)
	}
	if record.WorktreePath == "" && record.WorktreeName != "" {
		record.WorktreePath = l.worktreePath(record.WorktreeName)
	}
	if branch := dispatchKnownRemoteBranch(cook); branch != "" {
		record.Mode = "remote"
		if record.RemoteBranch == "" {
			record.RemoteBranch = branch
		}
		if record.RemoteHead == "" {
			record.RemoteHead = l.remoteBranchHead(record.RemoteBranch)
		}
	} else if record.Mode == "" {
		if cancellationRuntimeName(cook) == "process" {
			record.Mode = "local"
		} else {
			record.Mode = "unknown"
		}
	}
	if record.Branch == "" {
		record.Branch = record.RemoteBranch
	}
	if record.Branch == "" {
		record.Branch = record.WorktreeName
	}
	if record.Head == "" {
		record.Head = record.WorktreeHead
	}
	if record.Head == "" && record.Mode == "remote" {
		record.Head = record.RemoteHead
	}
	record.FailureKind = failureKindCancellation
	record.PreservedAt = timeNowUTC(l.deps.Now)
	if cause != nil {
		record.MetadataError = appendPreservationMetadataError(record.MetadataError, cause.Error())
	}
	return &record
}
