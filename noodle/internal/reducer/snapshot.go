package reducer

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/poteto/noodle/internal/filex"
	"github.com/poteto/noodle/internal/state"
)

// DurableSnapshot is the canonical persisted form used by the reducer loop
// checkpoint step in the crash-consistency protocol.
type DurableSnapshot struct {
	State            state.State             `json:"state"`
	EffectLedger     []EffectLedgerRecord    `json:"effect_ledger"`
	AppliedMutations AppliedMutationRegistry `json:"applied_mutations"`
	GeneratedAt      time.Time               `json:"generated_at"`
}

// AppliedMutation records the durable result of one canonical mutation.
type AppliedMutation struct {
	MutationID    string    `json:"mutation_id"`
	MutationType  string    `json:"mutation_type"`
	EventID       uint64    `json:"event_id"`
	PayloadDigest string    `json:"payload_digest"`
	Actor         string    `json:"actor,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	AppliedAt     time.Time `json:"applied_at"`
}

// AppliedMutationRegistry is append-only evidence for applied canonical mutations.
type AppliedMutationRegistry map[string]AppliedMutation

// Clone returns a copy suitable for building the next durable snapshot.
func (r AppliedMutationRegistry) Clone() AppliedMutationRegistry {
	cloned := make(AppliedMutationRegistry, len(r))
	for mutationID, mutation := range r {
		cloned[mutationID] = mutation
	}
	return cloned
}

// BuildSnapshot materializes canonical state, effects, and applied mutations
// into one atomic persistence payload.
func BuildSnapshot(
	canonical state.State,
	ledger *EffectLedger,
	generatedAt time.Time,
	appliedMutations AppliedMutationRegistry,
) DurableSnapshot {
	records := []EffectLedgerRecord{}
	if ledger != nil {
		records = ledger.All()
	}
	return DurableSnapshot{
		State:            canonical,
		EffectLedger:     records,
		AppliedMutations: appliedMutations.Clone(),
		GeneratedAt:      generatedAt,
	}
}

// WriteSnapshotAtomic atomically persists canonical state, effects, and the
// applied-mutation registry to keep reducer recovery deterministic.
func WriteSnapshotAtomic(path string, snapshot DurableSnapshot) error {
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("encode reducer snapshot: %w", err)
	}
	if err := filex.WriteFileAtomic(path, append(data, '\n')); err != nil {
		return fmt.Errorf("persist reducer snapshot: %w", err)
	}
	return nil
}

// ReadSnapshot loads one durable snapshot from disk.
func ReadSnapshot(path string) (DurableSnapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return DurableSnapshot{}, fmt.Errorf("read reducer snapshot: %w", err)
	}
	var snapshot DurableSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return DurableSnapshot{}, fmt.Errorf("decode reducer snapshot: %w", err)
	}
	return snapshot, nil
}
