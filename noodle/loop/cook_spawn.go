package loop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/stringx"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/worktree"
)

// ensureSkillFresh verifies the skill is resolvable via the registry.
// If not found, it rebuilds the registry once and retries.
// Returns true if the skill exists after potential rebuild.
func (l *Loop) ensureSkillFresh(skillName string) bool {
	if _, ok := l.registry.ByKey(skillName); ok {
		return true
	}
	l.rebuildRegistry()
	_, ok := l.registry.ByKey(skillName)
	return ok
}

type spawnOptions struct {
	attempt     int
	resume      string
	displayName string // preserved across retries; empty = compute from session ID
}

func (l *Loop) atMaxConcurrency() bool {
	maxCooks := l.config.Concurrency.MaxConcurrency
	if maxCooks <= 0 {
		maxCooks = 1
	}
	return len(l.cooks.activeCooksByOrder)+len(l.cooks.adoptedTargets) >= maxCooks
}

func (l *Loop) spawnCook(ctx context.Context, cand dispatchCandidate, order Order, opts spawnOptions) error {
	stage := cand.Stage
	if cand.PersistRouting {
		if err := l.ensureOrderStageModelAssignment(
			cand.OrderID,
			cand.StageIndex,
			stage.Provider,
			stage.Model,
			cand.ModelInherited,
			cand.ModelRole,
		); err != nil {
			return fmt.Errorf("persist stage model assignment: %w", err)
		}
	}
	if cand.PersistRouting && cand.StageIndex >= 0 && cand.StageIndex < len(order.Stages) {
		order.Stages[cand.StageIndex].Provider = nonEmpty(order.Stages[cand.StageIndex].Provider, stage.Provider)
		if cand.ModelInherited {
			order.Stages[cand.StageIndex].Model = stage.Model
		} else {
			order.Stages[cand.StageIndex].Model = nonEmpty(order.Stages[cand.StageIndex].Model, stage.Model)
		}
		order.Stages[cand.StageIndex].Extra = cloneStageExtra(stage.Extra)
	}
	if isScheduleStage(stage) {
		return l.spawnSchedule(ctx, order, opts.attempt, opts.resume)
	}

	// Belt-and-suspenders: give the registry one last chance to pick up
	// the skill before dispatch, in case fsnotify missed an event.
	if skillName := strings.TrimSpace(stage.Skill); skillName != "" {
		l.ensureSkillFresh(skillName)
	}

	name := cookBaseName(cand.OrderID, cand.StageIndex, stage.TaskKey)

	created, err := l.ensureWorktree(name)
	if err != nil {
		return l.handleCookWorktreeSetupFailure(cand, order, name, opts.attempt, err)
	}

	// Guard: only one cook may use a worktree at a time.
	for _, active := range l.cooks.activeCooksByOrder {
		if active.worktreeName == name {
			return fmt.Errorf("worktree %s already in use by session %s", name, active.session.ID())
		}
	}

	resumePrompt := opts.resume
	worktreePath := l.worktreePath(name)
	if !created {
		hasPreservation := hasWorktreePreservationMetadata(stage.Extra)
		if opts.attempt > 0 && !hasPreservation {
			state, inspectErr := l.deps.Worktree.Inspect(name)
			if inspectErr != nil {
				return l.handleCookWorktreeSetupFailure(cand, order, name, opts.attempt,
					fmt.Errorf("inspect retry worktree before reset: %w", inspectErr))
			}
			if state.Dirty {
				return l.handleCookWorktreeSetupFailure(cand, order, name, opts.attempt,
					fmt.Errorf("retry parked because worktree %q is dirty without preservation metadata", name))
			}
			resetWorktreeState(worktreePath)
		}
		if hint := preservedWorktreeResumeContext(stage.Extra); hint != "" {
			resumePrompt = stringx.JoinNonEmpty("\n\n", hint, resumePrompt)
		}
		if hint := worktreeResumeContext(worktreePath, name); hint != "" {
			resumePrompt = stringx.JoinNonEmpty("\n\n", hint, resumePrompt)
		}
	}
	prompt := buildCookPrompt(cand.OrderID, stage, order.Plan, order.Title, order.Rationale, resumePrompt)

	taskType, _ := l.registry.ByKey(stage.TaskKey)
	req := loopruntime.DispatchRequest{
		Name:         name,
		Prompt:       prompt,
		Provider:     nonEmpty(stage.Provider, l.config.Routing.Defaults.Provider),
		Model:        nonEmpty(stage.Model, l.config.Routing.Defaults.Model),
		Skill:        stage.Skill,
		WorktreePath: worktreePath,
		TaskKey:      taskType.Key,
		Runtime:      nonEmpty(stage.Runtime, "process"),
		DisplayName:  opts.displayName,
		Title:        order.Title,
		RetryCount:   opts.attempt,
	}
	attemptID := dispatchAttemptID(cand.OrderID, cand.StageIndex, opts.attempt)
	if result := l.emitEventChecked(ingest.EventDispatchRequested, map[string]any{
		"order_id":    cand.OrderID,
		"stage_index": cand.StageIndex,
		"attempt_id":  attemptID,
	}); result.Err() != nil {
		return result.Err()
	}

	session, fallbackOutcome, err := l.dispatchSession(ctx, req)
	if err != nil {
		return l.handleCookDispatchFailure(cand, stage, name, created, attemptID, err)
	}
	if err := l.ensureOrderStageStatus(cand.OrderID, cand.StageIndex, StageStatusActive); err != nil {
		l.logger.Warn("mirror active stage status failed",
			"order", cand.OrderID,
			"stage", cand.StageIndex,
			"error", err)
	}

	displayName := strings.TrimSpace(opts.displayName)
	if displayName == "" {
		displayName = stringx.KitchenName(session.ID())
	}

	dispatchedRuntime := stringx.Normalize(req.Runtime)
	if fallbackOutcome.Class == AgentStartFailureClassFallback {
		dispatchedRuntime = stringx.Normalize(fallbackOutcome.SelectedRuntime)
	}
	if dispatchedRuntime == "" {
		dispatchedRuntime = "process"
	}

	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    cand.OrderID,
			stageIndex: cand.StageIndex,
			stage:      stage,
			plan:       order.Plan,
		},
		orderStatus:       order.Status,
		session:           session,
		worktreeName:      name,
		worktreePath:      req.WorktreePath,
		attempt:           opts.attempt,
		generation:        l.nextDispatchGeneration(),
		displayName:       displayName,
		dispatchedRuntime: dispatchedRuntime,
	}
	l.trackCookStarted(cook)
	l.cooks.activeCooksByOrder[cand.OrderID] = cook
	l.startSessionWatcher(ctx, cook, false)

	// Emit V2 canonical state events for dispatch.
	if result := l.emitEventChecked(ingest.EventDispatchCompleted, map[string]any{
		"order_id":      cand.OrderID,
		"stage_index":   cand.StageIndex,
		"attempt_id":    attemptID,
		"session_id":    session.ID(),
		"worktree_name": name,
	}); result.Err() != nil {
		return result.Err()
	}

	l.logger.Info("cook dispatched", "order", cand.OrderID, "stage", cand.StageIndex, "session", session.ID(), "worktree", name, "attempt", opts.attempt)
	return nil
}

func (l *Loop) dispatchSession(ctx context.Context, req loopruntime.DispatchRequest) (loopruntime.SessionHandle, RuntimeFallbackOutcome, error) {
	runtimeName := stringx.Normalize(req.Runtime)
	if runtimeName == "" {
		runtimeName = stringx.Normalize(l.config.Runtime.Default)
	}
	if runtimeName == "" {
		runtimeName = "process"
	}

	runtime := l.deps.Runtimes[runtimeName]
	if runtime == nil {
		notConfigured := newRuntimeNotConfiguredError(runtimeName)
		return nil, RuntimeFallbackOutcome{}, classifyAgentStartFailure(runtimeName, notConfigured)
	}

	req.Runtime = runtimeName
	session, err := runtime.Dispatch(ctx, req)
	if err == nil {
		return session, RuntimeFallbackOutcome{}, nil
	}
	if runtimeName != "process" {
		if fallback := l.deps.Runtimes["process"]; fallback != nil {
			l.logger.Warn("runtime dispatch failed, falling back to process", "runtime", runtimeName, "error", err)
			req.Runtime = "process"
			req.DispatchWarning = fmt.Sprintf("%s dispatch failed: %v", runtimeName, err)
			outcome := newRuntimeFallbackOutcome(
				runtimeName,
				"process",
				"runtime fallback used process dispatcher",
				err,
			)
			fallbackSession, fallbackErr := fallback.Dispatch(ctx, req)
			if fallbackErr != nil {
				return nil, outcome, classifyAgentStartFailure("process", fallbackErr)
			}
			return fallbackSession, outcome, nil
		}
	}
	return nil, RuntimeFallbackOutcome{}, classifyAgentStartFailure(runtimeName, err)
}

func (l *Loop) handleCookDispatchFailure(cand dispatchCandidate, stage Stage, worktreeName string, created bool, attemptID string, err error) error {
	if created && !hasWorktreePreservationMetadata(stage.Extra) {
		_ = l.deps.Worktree.Cleanup(worktreeName, worktree.CleanupOpts{Force: true})
	}
	envelope, ok := asDispatchFailureEnvelope(err)
	if !ok {
		envelope = classifyAgentStartFailure(stage.Runtime, err)
	}

	reason := "dispatch failed: " + envelope.Error()
	if err := l.mutateOrdersState(func(orders *OrdersFile) (bool, error) {
		updated, err := failStage(*orders, cand.OrderID, reason)
		if err != nil {
			return false, err
		}
		*orders = updated
		return true, nil
	}); err != nil {
		return err
	}
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    cand.OrderID,
			stageIndex: cand.StageIndex,
			stage:      stage,
		},
	}
	if err := l.recordStageFailure(cook, reason, OrderFailureClassStageTerminal, nil); err != nil {
		return err
	}
	if result := l.emitEventChecked(ingest.EventStageFailed, map[string]any{
		"order_id":      cand.OrderID,
		"stage_index":   cand.StageIndex,
		"attempt_id":    attemptID,
		"worktree_name": worktreeName,
		"error":         reason,
	}); result.Err() != nil {
		return result.Err()
	}
	l.forwardToScheduler(cook, "dispatch_failed", reason, nil)
	l.classifyOrderHard(
		"cycle.dispatch_terminal",
		OrderFailureClassStageTerminal,
		cand.OrderID,
		cand.StageIndex,
		reason,
		err,
	)
	l.logger.Warn("cook dispatch failed; order marked failed",
		"order", cand.OrderID, "stage", cand.StageIndex, "error", err, "class", envelope.Class)
	return nil
}

func (l *Loop) handleCookWorktreeSetupFailure(cand dispatchCandidate, order Order, worktreeName string, attempt int, err error) error {
	reason := "worktree setup failed: " + err.Error()
	if err := l.mutateOrdersState(func(orders *OrdersFile) (bool, error) {
		updated, err := failStage(*orders, cand.OrderID, reason)
		if err != nil {
			return false, err
		}
		*orders = updated
		return true, nil
	}); err != nil {
		return fmt.Errorf("record worktree setup failure: %w", err)
	}

	attemptID := dispatchAttemptID(cand.OrderID, cand.StageIndex, attempt)
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    cand.OrderID,
			stageIndex: cand.StageIndex,
			stage:      cand.Stage,
			plan:       order.Plan,
		},
		worktreeName: worktreeName,
		worktreePath: l.worktreePath(worktreeName),
		attempt:      attempt,
	}
	if err := l.recordStageFailure(cook, reason, OrderFailureClassStageTerminal, nil); err != nil {
		return err
	}
	if result := l.emitEventChecked(ingest.EventStageFailed, map[string]any{
		"order_id":      cand.OrderID,
		"stage_index":   cand.StageIndex,
		"attempt_id":    attemptID,
		"worktree_name": worktreeName,
		"error":         reason,
	}); result.Err() != nil {
		return result.Err()
	}
	l.forwardToScheduler(cook, "worktree_setup_failed", reason, nil)
	l.classifyOrderHard(
		"cycle.dispatch_terminal",
		OrderFailureClassStageTerminal,
		cand.OrderID,
		cand.StageIndex,
		reason,
		err,
	)
	l.logger.Warn("cook worktree setup failed; order marked failed",
		"order", cand.OrderID,
		"stage", cand.StageIndex,
		"worktree", worktreeName,
		"error", err)
	return nil
}

func (l *Loop) worktreePath(name string) string {
	return filepath.Join(l.projectDir, ".worktrees", name)
}

// resetWorktreeState discards uncommitted changes in a worktree so the next
// agent starts from a clean working tree. Committed progress on the worktree
// branch is preserved. Errors are logged but not fatal — a dirty worktree is
// better than failing to dispatch.
func resetWorktreeState(worktreePath string) {
	// Reset tracked files to HEAD.
	checkout := exec.Command("git", "-C", worktreePath, "checkout", ".")
	checkout.Stdout, checkout.Stderr = nil, nil
	_ = checkout.Run()

	// Remove untracked files and directories.
	clean := exec.Command("git", "-C", worktreePath, "clean", "-fd")
	clean.Stdout, clean.Stderr = nil, nil
	_ = clean.Run()
}

func (l *Loop) ensureWorktree(name string) (bool, error) {
	path := l.worktreePath(name)
	info, err := os.Stat(path)
	if err == nil {
		if !info.IsDir() {
			return false, fmt.Errorf("worktree path %s is not a directory", path)
		}
		_, validateErr := worktree.ValidateLinkedCheckout(path)
		if validateErr == nil {
			return false, nil
		}
		if !shouldQuarantineInvalidWorktree(path) {
			return false, fmt.Errorf("existing worktree %s is not a valid linked checkout: %w", path, validateErr)
		}
		quarantined, quarantineErr := l.quarantineInvalidWorktree(path)
		if quarantineErr != nil {
			return false, fmt.Errorf("quarantine invalid worktree %s: %w", path, quarantineErr)
		}
		l.logger.Warn("quarantined invalid managed worktree", "path", path, "quarantined_to", quarantined, "error", validateErr)
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("stat worktree path %s: %w", path, err)
	}

	if err := l.deps.Worktree.Create(name); err != nil {
		if isWorktreeAlreadyExistsError(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func shouldQuarantineInvalidWorktree(path string) bool {
	markerPath := filepath.Join(path, ".git")
	info, err := os.Lstat(markerPath)
	if err != nil {
		return os.IsNotExist(err)
	}
	if info.IsDir() {
		return true
	}
	if !info.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(markerPath)
	if err != nil {
		return false
	}
	content := strings.TrimSpace(string(data))
	if !strings.HasPrefix(content, "gitdir:") {
		return true
	}
	target := strings.TrimSpace(strings.TrimPrefix(content, "gitdir:"))
	if target == "" {
		return true
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(path, target)
	}
	_, err = os.Stat(target)
	return os.IsNotExist(err)
}

func (l *Loop) quarantineInvalidWorktree(path string) (string, error) {
	stamp := timeNowUTC(l.deps.Now).Format("20060102-150405")
	base := path + ".invalid-" + stamp
	for i := 0; i < 100; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d", base, i)
		}
		if _, err := os.Stat(candidate); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		if err := os.Rename(path, candidate); err != nil {
			return "", err
		}
		return candidate, nil
	}
	return "", fmt.Errorf("quarantine path unavailable for %s", path)
}

func dispatchAttemptID(orderID string, stageIndex, attempt int) string {
	return fmt.Sprintf("%s-%d-attempt-%d", strings.TrimSpace(orderID), stageIndex, attempt)
}
