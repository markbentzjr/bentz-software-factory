package loop

import (
	"testing"

	"github.com/poteto/noodle/config"
)

func TestSnapshotActiveSummaryIncludesActiveOrderIdentity(t *testing.T) {
	l := &Loop{
		config: config.Config{Runtime: config.RuntimeConfig{Default: "process"}},
		cooks: cookTracker{
			activeCooksByOrder: map[string]*cookHandle{},
			adoptedTargets:     map[string]string{},
		},
	}
	l.cooks.activeCooksByOrder["z-order"] = &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "z-order",
			stageIndex: 1,
			stage:      Stage{TaskKey: "quality", Runtime: "process"},
		},
		worktreeName: "z-order-1-quality",
	}
	l.cooks.adoptedTargets["a-order"] = "sess-adopted"

	summary := l.snapshotActiveSummary()
	if len(summary.Orders) != 2 {
		t.Fatalf("active order summaries = %#v, want 2 entries", summary.Orders)
	}

	adopted := summary.Orders[0]
	if adopted.OrderID != "a-order" || adopted.SessionID != "sess-adopted" || adopted.Status != "adopted" {
		t.Fatalf("adopted summary mismatch: %#v", adopted)
	}

	active := summary.Orders[1]
	if active.OrderID != "z-order" || active.TaskKey != "quality" || active.StageIndex != 1 || active.Runtime != "process" || active.Status != "active" || active.WorktreeName != "z-order-1-quality" {
		t.Fatalf("active summary mismatch: %#v", active)
	}
}

func TestSnapshotActiveSummaryDoesNotDuplicateActiveAdoptedOrder(t *testing.T) {
	l := &Loop{
		cooks: cookTracker{
			activeCooksByOrder: map[string]*cookHandle{},
			adoptedTargets:     map[string]string{},
		},
	}
	l.cooks.activeCooksByOrder["same-order"] = &cookHandle{
		cookIdentity: cookIdentity{orderID: "same-order", stage: Stage{TaskKey: "execute"}},
	}
	l.cooks.adoptedTargets["same-order"] = "sess-old"

	summary := l.snapshotActiveSummary()
	if len(summary.Orders) != 1 {
		t.Fatalf("active order summaries = %#v, want one deduplicated entry", summary.Orders)
	}
	if summary.Orders[0].Status != "active" {
		t.Fatalf("duplicate order status = %q, want active", summary.Orders[0].Status)
	}
}
