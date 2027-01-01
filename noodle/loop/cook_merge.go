package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/stringx"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/worktree"
)

type mergeWarningReporter interface {
	MergeWithWarnings(name string, opts ...worktree.MergeOpts) (worktree.MergeReport, error)
}

// mergeCookWorktree merges the cook's worktree to main.
func (l *Loop) mergeCookWorktree(ctx context.Context, cook *cookHandle) error {
	if !hasExplicitMergeRecovery(cook) {
		if _, _, err := l.readSessionSyncResult(cookSessionID(cook)); err != nil {
			return err
		}
	}
	mergeMode, mergeBranch, mergeHead := l.resolveMergeMode(cook)
	mergeWarnings := []string(nil)
	if mergeMode == "remote" && mergeBranch != "" {
		if mergeHead == "" {
			return fmt.Errorf("merge remote branch %s: exact remote head unavailable", mergeBranch)
		}
		if err := l.deps.Worktree.MergeRemoteBranch(mergeBranch, worktree.MergeRemoteOpts{ExpectedHead: mergeHead}); err != nil {
			return fmt.Errorf("merge remote branch %s: %w", mergeBranch, err)
		}
	} else {
		warnings, err := l.mergeLocalWorktree(cook.worktreeName)
		if err != nil {
			return fmt.Errorf("merge %s: %w", cook.worktreeName, err)
		}
		mergeWarnings = warnings
	}
	for _, warning := range mergeWarnings {
		l.logger.Warn("worktree merge left preserved recovery state",
			"order", cook.orderID,
			"stage", cook.stageIndex,
			"worktree", cook.worktreeName,
			"warning", warning)
	}
	l.logger.Info("cook merged", "order", cook.orderID, "worktree", cook.worktreeName)
	_ = l.events.Emit(LoopEventWorktreeMerged, WorktreeMergedPayload{
		OrderID:      cook.orderID,
		StageIndex:   cook.stageIndex,
		WorktreeName: cook.worktreeName,
		Warnings:     mergeWarnings,
	})

	// NOTE: V2 canonical merge events are emitted by callers on the main
	// goroutine (handleCompletion / drainMergeResults), NOT here, because
	// mergeCookWorktree runs on the merge queue's background goroutine and
	// emitEvent mutates l.canonical without synchronization.

	return nil
}

func (l *Loop) mergeLocalWorktree(name string) ([]string, error) {
	if reporter, ok := l.deps.Worktree.(mergeWarningReporter); ok {
		report, err := reporter.MergeWithWarnings(name)
		return append([]string(nil), report.Warnings...), err
	}
	if err := l.deps.Worktree.Merge(name); err != nil {
		return nil, err
	}
	return nil, nil
}

func hasExplicitMergeRecovery(cook *cookHandle) bool {
	if cook == nil {
		return false
	}
	mode := stringx.Normalize(cook.mergeMode)
	return mode == "local" || (mode == "remote" && strings.TrimSpace(cook.mergeBranch) != "")
}

// resolveMergeMode determines whether the merge uses a local worktree or a
// remote branch push. Canonical recovery metadata on the cook wins over
// respawning session metadata because restart recovery must not depend on a
// synthetic session identity. It returns the mode, remote branch, and exact
// remote head when those are known.
func (l *Loop) resolveMergeMode(cook *cookHandle) (mode string, branch string, head string) {
	if cook != nil {
		mode = stringx.Normalize(cook.mergeMode)
		branch = strings.TrimSpace(cook.mergeBranch)
		head = strings.TrimSpace(cook.mergeHead)
		if mode == "remote" && branch != "" {
			return mode, branch, head
		}
		if mode == "local" {
			return "local", "", ""
		}
	}
	syncResult, hasSyncResult, _ := l.readSessionSyncResult(cookSessionID(cook))
	if hasSyncResult && syncResult.Type == loopruntime.SyncResultTypeBranch && strings.TrimSpace(syncResult.Branch) != "" {
		branch = strings.TrimSpace(syncResult.Branch)
		return "remote", branch, l.remoteBranchHead(branch)
	}
	return "local", "", ""
}

func cookSessionID(cook *cookHandle) string {
	if cook == nil {
		return ""
	}
	if cook.session != nil {
		return strings.TrimSpace(cook.session.ID())
	}
	return strings.TrimSpace(cook.sessionID)
}

func (l *Loop) validateMergeLifecycle(cook *cookHandle) error {
	mergeMode, mergeBranch, mergeHead := l.resolveMergeMode(cook)
	if cook != nil {
		cook.mergeMode = mergeMode
		cook.mergeBranch = mergeBranch
		cook.mergeHead = mergeHead
	}
	if mergeMode == "remote" && strings.TrimSpace(mergeBranch) != "" && strings.TrimSpace(mergeHead) == "" {
		return fmt.Errorf("remote merge missing exact head")
	}
	return nil
}

func (l *Loop) mergeLifecyclePayload(cook *cookHandle, mergeable bool) map[string]any {
	payload := map[string]any{
		"order_id":      cook.orderID,
		"stage_index":   cook.stageIndex,
		"worktree_name": cook.worktreeName,
		"mergeable":     mergeable,
	}
	if !mergeable {
		return payload
	}
	mergeMode, mergeBranch, mergeHead := l.resolveMergeMode(cook)
	if cook != nil {
		cook.mergeMode = mergeMode
		cook.mergeBranch = mergeBranch
		cook.mergeHead = mergeHead
	}
	payload["merge_mode"] = mergeMode
	if strings.TrimSpace(mergeBranch) != "" {
		payload["merge_branch"] = mergeBranch
	}
	if strings.TrimSpace(mergeHead) != "" {
		payload["merge_head"] = mergeHead
	}
	return payload
}

func (l *Loop) worktreeHasChanges(cook *cookHandle) (bool, error) {
	if cook == nil {
		return false, nil
	}

	// Path 1: runtime sync metadata (remote branch push).
	syncResult, hasSyncResult, err := l.readSessionSyncResult(cookSessionID(cook))
	if err != nil {
		return false, err
	}
	if hasSyncResult && syncResult.Type == loopruntime.SyncResultTypeBranch && strings.TrimSpace(syncResult.Branch) != "" {
		return true, nil
	}

	// Path 2: local worktree branch status.
	worktreeName := strings.TrimSpace(cook.worktreeName)
	if worktreeName == "" {
		return false, nil
	}
	return l.deps.Worktree.HasUnmergedCommits(worktreeName)
}

type sessionSpawnMetadata struct {
	Sync         loopruntime.SyncResult `json:"sync"`
	Delivery     loopruntime.SyncResult `json:"delivery"`
	Runtime      string                 `json:"runtime"`
	WorktreePath string                 `json:"worktree_path"`
}

func (l *Loop) readSessionSpawnMetadata(sessionID string) (sessionSpawnMetadata, bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return sessionSpawnMetadata{}, false, nil
	}
	path := filepath.Join(l.runtimeDir, "sessions", sessionID, "spawn.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return sessionSpawnMetadata{}, false, nil
		}
		return sessionSpawnMetadata{}, false, fmt.Errorf("read spawn metadata: %w", err)
	}
	var payload sessionSpawnMetadata
	if err := json.Unmarshal(data, &payload); err != nil {
		return sessionSpawnMetadata{}, false, fmt.Errorf("parse spawn metadata: %w", err)
	}
	return payload, true, nil
}

func (l *Loop) readSessionSyncResult(sessionID string) (loopruntime.SyncResult, bool, error) {
	payload, found, err := l.readSessionSpawnMetadata(sessionID)
	if err != nil || !found {
		return loopruntime.SyncResult{}, false, err
	}
	if strings.TrimSpace(payload.Sync.Type) == "" && strings.TrimSpace(payload.Sync.Branch) == "" {
		return loopruntime.SyncResult{}, false, nil
	}
	payload.Sync.Type = stringx.Normalize(payload.Sync.Type)
	payload.Sync.Branch = strings.TrimSpace(payload.Sync.Branch)
	return payload.Sync, true, nil
}

// readSessionDeliveryResult reads the delivery-branch identity known when a
// remote session was dispatched. Unlike the terminal sync result, this metadata
// exists before the session finishes and is therefore available to force-kill
// cancellation preservation.
func (l *Loop) readSessionDeliveryResult(sessionID string) (loopruntime.SyncResult, bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	payload, found, err := l.readSessionSpawnMetadata(sessionID)
	if err != nil || !found {
		return loopruntime.SyncResult{}, false, err
	}
	if branch := strings.TrimSpace(payload.Delivery.Branch); branch != "" {
		return loopruntime.SyncResult{Type: loopruntime.SyncResultTypeBranch, Branch: branch}, true, nil
	}
	if branch := remoteDeliveryBranchForRuntime(payload.Runtime, sessionID); branch != "" {
		return loopruntime.SyncResult{Type: loopruntime.SyncResultTypeBranch, Branch: branch}, true, nil
	}
	return loopruntime.SyncResult{}, false, nil
}

func (l *Loop) handleMergeConflict(cook *cookHandle, err error) error {
	return l.handleMergeError(cook, err)
}

func (l *Loop) handleMergeError(cook *cookHandle, err error) error {
	var conflictErr *worktree.MergeConflictError
	if errors.As(err, &conflictErr) {
		if isScheduleStage(cook.stage) {
			return err
		}
		kind := mergeFailureKind(err)
		preservation := l.buildWorktreePreservation(cook, kind, err)
		cook.failureKind = kind
		cook.preservation = preservation
		applyPreservationMergeIdentity(cook)
		// Forward conflict to scheduler and park the exact work for review.
		reason := mergeFailureReasonPrefix(kind) + ": " + err.Error()
		if summary := worktreePreservationSummary(preservation); summary != "" {
			reason += "; " + summary
		}
		l.logger.Warn("merge conflict, forwarding to scheduler", "order", cook.orderID, "reason", reason)
		if err := l.ensureCanonicalOrderFromOrders(cook.orderID); err != nil {
			return err
		}
		if err := l.writeStageFailureMetadata(cook, reason); err != nil {
			return fmt.Errorf("persist merge preservation metadata before review: %w", err)
		}
		l.forwardToScheduler(cook, "merge_conflict", reason, nil)
		_ = l.events.Emit(LoopEventMergeConflict, MergeConflictPayload{
			OrderID:      cook.orderID,
			StageIndex:   cook.stageIndex,
			WorktreeName: cook.worktreeName,
		})
		if result := l.emitEventChecked(ingest.EventMergeFailed, map[string]any{
			"order_id":    cook.orderID,
			"stage_index": cook.stageIndex,
			"error":       reason,
		}); result.Err() != nil {
			return result.Err()
		}

		// Park for pending review so the chef can decide.
		if parkErr := l.parkPendingReview(cook, reason); parkErr != nil {
			return parkErr
		}
		return nil
	}

	if isScheduleStage(cook.stage) {
		return err
	}
	kind := mergeFailureKind(err)
	preservation := l.buildWorktreePreservation(cook, kind, err)
	cook.failureKind = kind
	cook.preservation = preservation
	applyPreservationMergeIdentity(cook)
	reason := mergeFailureReasonPrefix(kind) + ": " + err.Error()
	if summary := worktreePreservationSummary(preservation); summary != "" {
		reason += "; " + summary
	}
	schedulerHint := mergeFailureSchedulerHint(cook, reason)
	l.logger.Warn("merge failed, requesting scheduler recovery", "order", cook.orderID, "kind", kind, "reason", reason)
	if err := l.ensureCanonicalOrderFromOrders(cook.orderID); err != nil {
		return err
	}
	if err := l.writeStageFailureMetadata(cook, reason); err != nil {
		return fmt.Errorf("persist merge preservation metadata before scheduler recovery: %w", err)
	}
	if result := l.emitEventChecked(ingest.EventStageFailed, map[string]any{
		"order_id":      cook.orderID,
		"stage_index":   cook.stageIndex,
		"attempt_id":    dispatchAttemptID(cook.orderID, cook.stageIndex, cook.attempt),
		"session_id":    sessionIDPtr(cook),
		"worktree_name": cook.worktreeName,
		"merge_mode":    cook.mergeMode,
		"merge_branch":  cook.mergeBranch,
		"merge_head":    cook.mergeHead,
		"error":         reason,
	}); result.Err() != nil {
		return result.Err()
	}
	if err := l.mirrorLegacyOrderFromCanonical(cook.orderID); err != nil {
		return err
	}
	if err := l.syncPendingReviewProjection(); err != nil {
		return err
	}
	if err := l.recordStageFailure(cook, reason, OrderFailureClassStageTerminal, nil); err != nil {
		return err
	}
	if err := l.queueSchedulerAfterMergeFailure(cook, reason, schedulerHint); err != nil {
		return err
	}
	l.classifyOrderHard(
		"cycle.merge_terminal",
		OrderFailureClassStageTerminal,
		cook.orderID,
		cook.stageIndex,
		reason,
		err,
	)
	return nil
}

func mergeFailureSchedulerHint(cook *cookHandle, reason string) string {
	orderID := ""
	stageKey := ""
	if cook != nil {
		orderID = cook.orderID
		stageKey = cook.stage.TaskKey
	}
	return fmt.Sprintf(
		"Order %q stage %q completed but failed during merge: %s. Use Skill(schedule) and create a new order to fix this issue before retrying. Do not blindly repeat completed implementation work. When preservation details are present, reuse the preserved branch/worktree exactly instead of rerunning implementation or discarding its commits; preserve any cancellation checkpoint as well. Check the session evidence for an existing PR and continue safe review work if one exists. Never commit, stash, reset, or overwrite dirty root-checkout changes to bypass the merge guard.",
		orderID,
		stageKey,
		reason,
	)
}

func (l *Loop) queueSchedulerAfterMergeFailure(cook *cookHandle, reason, hint string) error {
	if cook == nil {
		return nil
	}

	failure := reconciledFailure{
		OrderID: cook.orderID,
		TaskKey: cook.stage.TaskKey,
		Reason:  reason,
	}
	orders, err := l.currentOrders()
	if err != nil {
		return err
	}
	for _, order := range orders.Orders {
		if order.ID == cook.orderID {
			failure.Title = order.Title
			break
		}
	}
	alreadyQueued := false
	for _, existing := range l.reconciledFailures {
		if existing.OrderID == failure.OrderID && existing.TaskKey == failure.TaskKey && existing.Reason == failure.Reason {
			alreadyQueued = true
			break
		}
	}
	if !alreadyQueued {
		l.reconciledFailures = append(l.reconciledFailures, failure)
	}

	if l.hasActiveScheduleCook() {
		l.forwardToScheduler(cook, "merge_failed", hint, nil)
	}

	return l.mutateOrdersState(func(orders *OrdersFile) (bool, error) {
		for i := range orders.Orders {
			if !isScheduleOrder(orders.Orders[i]) {
				continue
			}
			rationale := strings.TrimSpace(orders.Orders[i].Rationale)
			if strings.Contains(rationale, hint) {
				return false, nil
			}
			if rationale != "" {
				rationale += "\n\n"
			}
			orders.Orders[i].Rationale = rationale + hint
			return true, nil
		}
		orders.Orders = append(orders.Orders, scheduleOrder(l.config, hint))
		return true, nil
	})
}
