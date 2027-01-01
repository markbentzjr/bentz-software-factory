package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/procx"
	"github.com/poteto/noodle/internal/reducer"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/internal/taskreg"
	"github.com/poteto/noodle/mise"
	"github.com/poteto/noodle/monitor"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/skill"
)

const (
	completionBufferSize = 1024
	shutdownDeadline     = 10 * time.Second
)

func New(projectDir, noodleBin string, cfg config.Config, deps Dependencies) *Loop {
	projectDir = strings.TrimSpace(projectDir)
	cfg.Routing.Assignments = config.EnsureModelAssignments(cfg.Routing.Assignments, cfg.Routing.Defaults)
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if deps.Runtimes == nil || deps.Worktree == nil || deps.Adapter == nil || deps.Mise == nil || deps.Monitor == nil {
		defaults := defaultDependencies(projectDir, runtimeDir, noodleBin, cfg, deps.Logger, deps.EventSink)
		if deps.Runtimes == nil {
			deps.Runtimes = defaults.Runtimes
		}
		if deps.Worktree == nil {
			deps.Worktree = defaults.Worktree
		}
		if deps.Adapter == nil {
			deps.Adapter = defaults.Adapter
		}
		if deps.Mise == nil {
			deps.Mise = defaults.Mise
		}
		if deps.Monitor == nil {
			deps.Monitor = defaults.Monitor
		}
		if deps.Now == nil {
			deps.Now = defaults.Now
		}
		if deps.StatusFile == "" {
			deps.StatusFile = defaults.StatusFile
		}
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.OrdersFile == "" {
		deps.OrdersFile = filepath.Join(runtimeDir, "orders.json")
	}
	if deps.OrdersNextFile == "" {
		deps.OrdersNextFile = filepath.Join(runtimeDir, "orders-next.json")
	}
	if deps.StatusFile == "" {
		deps.StatusFile = filepath.Join(runtimeDir, "status.json")
	}
	modelLimits, err := readModelLimitState(filepath.Join(runtimeDir, modelLimitStateFilename))
	if err != nil {
		deps.Logger.Warn("load model rate limit state failed", "error", err)
		modelLimits = modelLimitState{Version: modelLimitStateVersion, Pools: map[string]modelLimitRecord{}}
	}

	registry := deps.Registry
	var registryErr error
	if len(registry.All()) == 0 {
		registry, registryErr = discoverRegistry(projectDir, cfg)
	}
	if builder, ok := deps.Mise.(*mise.Builder); ok {
		builder.TaskTypes = registryToTaskTypeSummaries(registry)
	}

	eventsWriter := event.NewLoopEventWriter(filepath.Join(runtimeDir, "loop-events.ndjson"))

	loop := &Loop{
		projectDir:  projectDir,
		runtimeDir:  runtimeDir,
		config:      cfg,
		registry:    registry,
		registryErr: registryErr,
		deps:        deps,
		logger:      deps.Logger,
		events:      eventsWriter,
		state:       StateRunning, // Direct assignment; setState() is not used here to avoid logging the initial state.
		cooks: cookTracker{
			activeCooksByOrder: map[string]*cookHandle{},
			adoptedTargets:     map[string]string{},
			adoptedSessions:    []string{},
			adoptedCooks:       map[string]*cookHandle{},
			pendingReview:      map[string]*pendingReviewCook{},
		},
		cmds: cmdProcessor{
			processedIDs: map[string]struct{}{},
		},
		completionBuf: completionBuffer{
			completions:        make(chan StageResult, completionBufferSize),
			completionOverflow: make([]StageResult, 0, completionBufferSize),
		},
		activeSummary: mise.ActiveSummary{
			ByTaskKey: map[string]int{},
			ByStatus:  map[string]int{},
			ByRuntime: map[string]int{},
		},
		recentHistory: make([]mise.HistoryItem, 0, 20),
		modelLimits:   modelLimits,
	}
	loop.mergeQueue = NewMergeQueue(context.Background(), func(ctx context.Context, req MergeRequest) error {
		if req.Cook == nil {
			return nil
		}
		return loop.mergeCookWorktree(ctx, req.Cook)
	})
	loop.canonical = state.State{
		Orders: map[string]state.OrderNode{},
		Mode:   state.RunMode(cfg.Mode),
	}
	loop.effectLedger = reducer.NewEffectLedger()
	loop.publishState()
	return loop
}

func (l *Loop) setState(next State) {
	if l.state == next {
		return
	}
	l.logger.Info("state changed", "from", string(l.state), "to", string(next))
	l.state = next
}

func discoverRegistry(projectDir string, cfg config.Config) (taskreg.Registry, error) {
	resolver := skill.Resolver{SearchPaths: cfg.Skills.Paths}
	skills, err := resolver.DiscoverTaskTypes()
	if err != nil {
		return taskreg.NewFromSkills(nil), fmt.Errorf("task type discovery failed: %w", err)
	}
	return taskreg.NewFromSkills(skills), nil
}

func (l *Loop) rebuildRegistry() {
	oldRegistry := l.registry
	registry, err := discoverRegistry(l.projectDir, l.config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "skill.rebuild-registry: %v\n", err)
		return
	}
	l.registry = registry
	l.registryErr = nil
	l.registryFailCount = 0
	if builder, ok := l.deps.Mise.(*mise.Builder); ok {
		builder.TaskTypes = registryToTaskTypeSummaries(registry)
	}

	// Track what changed and emit events.
	diff := diffRegistryKeys(oldRegistry, registry)
	if len(diff.Added) > 0 || len(diff.Removed) > 0 {
		fmt.Fprintf(os.Stderr, "skill registry rebuilt: added %v, removed %v\n", diff.Added, diff.Removed)
	}

	_ = l.events.Emit(LoopEventRegistryRebuilt, RegistryRebuiltPayload{
		Added:   diff.Added,
		Removed: diff.Removed,
	})

	l.auditOrders()
}

// Shutdown kills all active agent sessions. Called during process exit.
func (l *Loop) Shutdown() {
	l.shutdownOnce.Do(func() {
		if l.mergeQueue != nil {
			closed := make(chan struct{})
			go func() {
				defer close(closed)
				l.mergeQueue.Close()
			}()
			select {
			case <-closed:
			case <-time.After(shutdownDeadline):
				l.logger.Warn("shutdown merge queue close timed out", "timeout", shutdownDeadline)
			}
		}

		l.materializeAdoptedCookHandles()
		activeSessions := l.activeSessionsSnapshot()
		adoptedSessions := l.adoptedSessionHandlesSnapshot()
		adoptedSessionIDs := l.adoptedSessionIDsSnapshot()
		pidOnlyAdoptedSessions := unhandledAdoptedSessionIDs(adoptedSessionIDs, adoptedSessions)
		allSessions := append(append([]loopruntime.SessionHandle(nil), activeSessions...), adoptedSessions...)

		l.preserveActiveCooksForShutdown()
		l.terminateActiveSessions(activeSessions)
		l.terminateAdoptedSessions(adoptedSessions)
		l.terminateAdoptedSessionsByPID(pidOnlyAdoptedSessions)
		if l.waitForActiveSessionExit(shutdownDeadline, allSessions, pidOnlyAdoptedSessions) {
			return
		}

		l.logger.Warn("shutdown terminate deadline exceeded; escalating to force kill",
			"timeout", shutdownDeadline,
			"sessions_pending", l.countPendingSessions(allSessions, pidOnlyAdoptedSessions),
		)

		l.forceKillActiveSessions(activeSessions)
		l.forceKillAdoptedSessions(adoptedSessions)
		l.forceKillAdoptedSessionsByPID(pidOnlyAdoptedSessions)
		if l.waitForActiveSessionExit(shutdownDeadline, allSessions, pidOnlyAdoptedSessions) {
			return
		}

		l.logger.Warn("shutdown force kill deadline exceeded",
			"timeout", shutdownDeadline,
			"sessions_pending", l.countPendingSessions(allSessions, pidOnlyAdoptedSessions),
		)
	})
}

func (l *Loop) activeSessionsSnapshot() []loopruntime.SessionHandle {
	sessions := make([]loopruntime.SessionHandle, 0, len(l.cooks.activeCooksByOrder))
	for _, cook := range l.cooks.activeCooksByOrder {
		if cook == nil || cook.session == nil {
			continue
		}
		sessions = append(sessions, cook.session)
	}
	return sessions
}

func (l *Loop) adoptedSessionIDsSnapshot() []string {
	sessionIDs := make([]string, 0, len(l.cooks.adoptedSessions))
	for _, sessionID := range l.cooks.adoptedSessions {
		id := strings.TrimSpace(sessionID)
		if id == "" {
			continue
		}
		sessionIDs = append(sessionIDs, id)
	}
	return sessionIDs
}

// materializeAdoptedCookHandles upgrades metadata-only adoption entries into
// recovery handles before shutdown preservation. Entries recovered through the
// normal runtime path already have kill-capable handles; entries rebuilt only
// from order metadata keep placeholder sessions for identity and continue to
// use PID-file termination fallback.
func (l *Loop) materializeAdoptedCookHandles() {
	if len(l.cooks.adoptedTargets) == 0 {
		return
	}
	if l.cooks.adoptedCooks == nil {
		l.cooks.adoptedCooks = map[string]*cookHandle{}
	}
	for targetID, sessionID := range l.cooks.adoptedTargets {
		if cook := l.cooks.adoptedCooks[targetID]; cook != nil {
			continue
		}
		status, found, err := l.readSessionStatus(sessionID)
		if err != nil {
			l.logger.Warn("shutdown adopted session status read degraded", "order", targetID, "session", sessionID, "error", err)
		}
		if err != nil || !found {
			status = "running"
		}
		cook, processable, err := l.buildAdoptedCook(targetID, sessionID, status)
		if err != nil {
			l.logger.Warn("shutdown adopted recovery handle build failed", "order", targetID, "session", sessionID, "error", err)
			continue
		}
		if !processable {
			continue
		}
		l.repairRecoveredCookIdentity(cook)
		l.cooks.adoptedCooks[targetID] = cook
	}
}

func (l *Loop) adoptedSessionHandlesSnapshot() []loopruntime.SessionHandle {
	sessions := make([]loopruntime.SessionHandle, 0, len(l.cooks.adoptedCooks))
	seen := map[string]struct{}{}
	for _, cook := range l.cooks.adoptedCooks {
		if cook == nil || cook.session == nil {
			continue
		}
		if _, placeholder := cook.session.(*adoptedSession); placeholder {
			continue
		}
		id := strings.TrimSpace(cook.session.ID())
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		sessions = append(sessions, cook.session)
	}
	return sessions
}

func unhandledAdoptedSessionIDs(sessionIDs []string, handles []loopruntime.SessionHandle) []string {
	handled := make(map[string]struct{}, len(handles))
	for _, session := range handles {
		if session != nil {
			handled[session.ID()] = struct{}{}
		}
	}
	unhandled := make([]string, 0, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		if _, ok := handled[sessionID]; !ok {
			unhandled = append(unhandled, sessionID)
		}
	}
	return unhandled
}

func (l *Loop) terminateActiveSessions(sessions []loopruntime.SessionHandle) {
	for _, session := range sessions {
		if err := session.Terminate(); err != nil {
			l.logger.Warn("shutdown terminate session failed", "session", session.ID(), "error", err)
		}
	}
}

func (l *Loop) forceKillActiveSessions(sessions []loopruntime.SessionHandle) {
	cooksBySession := make(map[string]*cookHandle, len(l.cooks.activeCooksByOrder))
	for _, cook := range l.cooks.activeCooksByOrder {
		if cook != nil && cook.session != nil {
			cooksBySession[cook.session.ID()] = cook
		}
	}
	for _, session := range sessions {
		var err error
		if cook := cooksBySession[session.ID()]; cook != nil {
			err = l.forceKillCookDuringShutdown(cook)
		} else {
			err = session.ForceKill()
		}
		if err != nil {
			l.logger.Warn("shutdown force kill session failed", "session", session.ID(), "error", err)
		}
	}
}

func (l *Loop) terminateAdoptedSessions(sessions []loopruntime.SessionHandle) {
	for _, session := range sessions {
		if err := session.Terminate(); err != nil {
			l.logger.Warn("shutdown terminate adopted session failed", "session", session.ID(), "error", err)
		}
	}
}

func (l *Loop) forceKillAdoptedSessions(sessions []loopruntime.SessionHandle) {
	for _, session := range sessions {
		if err := session.ForceKill(); err != nil {
			l.logger.Warn("shutdown force kill adopted session failed", "session", session.ID(), "error", err)
		}
	}
}

func (l *Loop) terminateAdoptedSessionsByPID(sessionIDs []string) {
	for _, sessionID := range sessionIDs {
		monitor.TerminateSessionByPID(l.runtimeDir, sessionID)
	}
}

func (l *Loop) forceKillAdoptedSessionsByPID(sessionIDs []string) {
	for _, sessionID := range sessionIDs {
		monitor.ForceKillSessionByPID(l.runtimeDir, sessionID)
	}
}

func (l *Loop) waitForActiveSessionExit(timeout time.Duration, sessions []loopruntime.SessionHandle, pidOnlySessionIDs []string) bool {
	deadline := time.Now().Add(timeout)
	for {
		if l.allSessionsExited(sessions, pidOnlySessionIDs) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (l *Loop) allSessionsExited(sessions []loopruntime.SessionHandle, pidOnlySessionIDs []string) bool {
	for _, session := range sessions {
		if !l.sessionHandleExited(session) {
			return false
		}
	}
	for _, sessionID := range pidOnlySessionIDs {
		if monitor.SessionPIDAlive(l.runtimeDir, sessionID) {
			return false
		}
	}
	return true
}

func (l *Loop) sessionHandleExited(session loopruntime.SessionHandle) bool {
	if session == nil {
		return true
	}
	pidPath := filepath.Join(l.runtimeDir, "sessions", session.ID(), "process.json")
	if pid, err := procx.ReadPIDFile(pidPath); err == nil {
		return !procx.IsPIDAlive(pid)
	}
	done := session.Done()
	if done == nil {
		return false
	}
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func (l *Loop) countPendingSessions(sessions []loopruntime.SessionHandle, pidOnlySessionIDs []string) int {
	pending := 0
	for _, session := range sessions {
		if !l.sessionHandleExited(session) {
			pending++
		}
	}
	for _, sessionID := range pidOnlySessionIDs {
		if monitor.SessionPIDAlive(l.runtimeDir, sessionID) {
			pending++
		}
	}
	return pending
}

func (l *Loop) Run(ctx context.Context) error {
	if strings.TrimSpace(l.projectDir) == "" {
		return fmt.Errorf("project directory not set")
	}
	if err := os.MkdirAll(l.runtimeDir, 0o755); err != nil {
		return fmt.Errorf("create runtime directory: %w", err)
	}
	if err := l.loadOrdersState(); err != nil {
		return err
	}
	if err := l.loadOrBootstrapCanonical(); err != nil {
		return err
	}
	if err := l.reconcile(ctx); err != nil {
		return err
	}
	if err := l.hydrateProcessedCommands(); err != nil {
		return err
	}
	if err := l.Cycle(ctx); err != nil {
		return err
	}

	// Watch skill paths for hot-reload.
	skillWatcher, skillWatchErr := skill.NewSkillWatcher(l.config.Skills.Paths, func() {
		l.registryStale.Store(true)
	})
	if skillWatchErr != nil {
		fmt.Fprintf(os.Stderr, "skill.watcher: %v\n", skillWatchErr)
	} else {
		go skillWatcher.Run(ctx)
		defer skillWatcher.Close()
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create fsnotify watcher: %w", err)
	}
	defer watcher.Close()
	if err := watcher.Add(l.runtimeDir); err != nil {
		return fmt.Errorf("watch runtime directory: %w", err)
	}

	ticker := time.NewTicker(l.pollInterval())
	defer ticker.Stop()
	cycleTrigger := make(chan struct{}, 1)
	watchErr := make(chan error, 1)
	go l.forwardRuntimeWatcher(ctx, watcher.Events, watcher.Errors, cycleTrigger, watchErr)

	for {
		select {
		case <-ctx.Done():
			l.shutdownAndDrain()
			return nil
		case <-ticker.C:
			enqueueRuntimeCycle(cycleTrigger)
		case <-cycleTrigger:
			if err := l.runOnce(ctx); err != nil {
				return err
			}
		case err := <-watchErr:
			if err != nil {
				return err
			}
		}
	}
}

func (l *Loop) runOnce(ctx context.Context) error {
	if err := l.Cycle(ctx); err != nil {
		return err
	}
	mergeSettled := true
	if l.mergeQueue != nil {
		mergeSettled = l.mergeQueue.Pending() == 0 && l.mergeQueue.InFlight() == 0
	}
	if l.state != StateDraining || l.watcherCount.Load() != 0 || !mergeSettled {
		return nil
	}
	if err := l.drainCompletions(context.Background()); err != nil {
		return err
	}
	if err := l.drainMergeResults(context.Background()); err != nil {
		return err
	}
	return nil
}

func (l *Loop) forwardRuntimeWatcher(
	ctx context.Context,
	events <-chan fsnotify.Event,
	errors <-chan error,
	cycleTrigger chan<- struct{},
	watchErr chan<- error,
) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if shouldTriggerRuntimeCycle(ev.Name) {
				enqueueRuntimeCycle(cycleTrigger)
			}
		case err, ok := <-errors:
			if !ok {
				return
			}
			if err == nil {
				continue
			}
			select {
			case watchErr <- fmt.Errorf("watch runtime directory: %w", err):
			default:
			}
			return
		}
	}
}

func enqueueRuntimeCycle(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func shouldTriggerRuntimeCycle(path string) bool {
	switch filepath.Base(path) {
	case "orders.json", "orders-next.json", "control.ndjson":
		return true
	default:
		return false
	}
}

func (l *Loop) Cycle(ctx context.Context) error {
	if l.registryStale.Load() {
		l.rebuildRegistry()
		l.registryStale.Store(false)
	}
	if !l.canonicalLoaded {
		if err := l.loadOrBootstrapCanonical(); err != nil {
			return l.classifySystemHard(
				"cycle.load_canonical",
				formatCycleFailureMessage("cycle.load_canonical", "load canonical state"),
				err,
			)
		}
	}

	// Snapshot capacity before control commands can mutate it.
	cycleCapacity := l.config.Concurrency.MaxConcurrency

	ready, err := l.runCycleMaintenance(ctx)
	if err != nil {
		return l.classifySystemHard(
			"cycle.maintenance",
			formatCycleFailureMessage("cycle.maintenance", "maintenance"),
			err,
		)
	}
	if !ready {
		if err := l.stampStatus(); err != nil {
			return l.classifySystemHard(
				"persist.status_stamp",
				formatCycleFailureMessage("persist.status_stamp", "stamp status"),
				err,
			)
		}
		return nil
	}

	l.lastMiseWarnings = nil
	brief, warnings, running, miseChanged, err := l.buildCycleBrief(ctx)
	if err != nil {
		if mise.IsSyncError(err) {
			l.classifyDegrade(
				"build.brief.backlog_sync",
				"backlog sync degraded; skipping scheduling cycle",
				err,
			)
			l.emitSyncDegradedThrottled(err.Error())
			if stampErr := l.stampStatus(); stampErr != nil {
				return l.classifySystemHard(
					"persist.status_stamp",
					formatCycleFailureMessage("persist.status_stamp", "stamp status"),
					stampErr,
				)
			}
			return nil
		}
		return l.classifySystemHard(
			"build.brief",
			formatCycleFailureMessage("build.brief", "build cycle brief"),
			err,
		)
	}
	l.lastMiseWarnings = warnings
	if !running {
		if err := l.stampStatus(); err != nil {
			return l.classifySystemHard(
				"persist.status_stamp",
				formatCycleFailureMessage("persist.status_stamp", "stamp status"),
				err,
			)
		}
		return nil
	}

	orders, shouldContinue, err := l.prepareOrdersForCycle(brief, warnings, miseChanged)
	if err != nil {
		return l.classifySystemHard(
			"build.prepare_orders",
			formatCycleFailureMessage("build.prepare_orders", "prepare orders"),
			err,
		)
	}
	if !shouldContinue {
		if err := l.stampStatus(); err != nil {
			return l.classifySystemHard(
				"persist.status_stamp",
				formatCycleFailureMessage("persist.status_stamp", "stamp status"),
				err,
			)
		}
		return nil
	}

	candidates, err := l.planCycleSpawns(orders, brief, cycleCapacity)
	if err != nil {
		return l.classifySystemHard(
			"cycle.plan_dispatch",
			formatCycleFailureMessage("cycle.plan_dispatch", "plan dispatch"),
			err,
		)
	}
	if err := l.spawnPlannedCandidates(ctx, candidates, orders); err != nil {
		return l.classifySystemHard(
			"cycle.spawn",
			formatCycleFailureMessage("cycle.spawn", "spawn cooks"),
			err,
		)
	}
	// Flush all in-memory state to disk at cycle end.
	if err := l.flushState(); err != nil {
		return l.classifySystemHard(
			"persist.flush_state",
			formatCycleFailureMessage("persist.flush_state", "flush state"),
			err,
		)
	}
	l.publishState()
	if err := l.stampStatus(); err != nil {
		return l.classifySystemHard(
			"persist.status_stamp",
			formatCycleFailureMessage("persist.status_stamp", "stamp status"),
			err,
		)
	}
	return nil
}

func (l *Loop) runCycleMaintenance(ctx context.Context) (bool, error) {
	if l.registryErr != nil {
		l.registryFailCount++
		if l.registryFailCount >= 3 {
			return false, l.registryErr
		}
		fmt.Fprintf(os.Stderr, "skill registry error (attempt %d/3, skipping cycle): %v\n", l.registryFailCount, l.registryErr)
		return false, nil
	}
	l.runMonitorPass(ctx)
	if err := l.enqueueTerminalActiveCompletions(ctx); err != nil {
		return false, err
	}
	if err := l.drainCompletions(ctx); err != nil {
		return false, err
	}
	if err := l.drainMergeResults(ctx); err != nil {
		return false, err
	}
	if err := l.processControlCommands(); err != nil {
		return false, err
	}
	if err := l.drainCompletions(ctx); err != nil {
		return false, err
	}
	if err := l.drainMergeResults(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (l *Loop) shutdownAndDrain() {
	l.Shutdown()

	done := make(chan struct{})
	go func() {
		l.watcherWG.Wait()
		close(done)
	}()

	select {
	case <-done:
		// All watchers quiesced normally.
	case <-time.After(shutdownDeadline + time.Second):
		l.logger.Warn("shutdown timeout exceeded, killing leaked sessions",
			"timeout", shutdownDeadline+time.Second,
			"leaked_watchers", l.watcherCount.Load(),
		)
		for orderID, cook := range l.cooks.activeCooksByOrder {
			if err := l.forceKillCookDuringShutdown(cook); err != nil {
				l.logger.Warn("force kill leaked session failed", "order_id", orderID, "session_id", cook.session.ID(), "error", err)
			}
			l.logger.Warn("cancelled leaked session", "order_id", orderID, "session_id", cook.session.ID())
		}
	}

	_ = l.drainCompletions(context.Background())
}

// emitEvent creates a StateEvent and applies it to the canonical state via the
// reducer. Effects are logged but not executed — the loop already handles
// execution via its existing paths.
func (l *Loop) emitEvent(eventType ingest.EventType, payload any) {
	if err := l.emitEventChecked(eventType, payload); err != nil {
		l.logger.Warn("canonical event apply failed", "type", string(eventType), "error", err)
	}
}

func (l *Loop) emitEventChecked(eventType ingest.EventType, payload any) error {
	id := l.eventCounter.Add(1)
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("canonical event payload encoding failed: %w", err)
	}
	evt := ingest.StateEvent{
		ID:        ingest.EventID(id),
		Source:    string(ingest.SourceInternal),
		Type:      string(eventType),
		Timestamp: l.deps.Now(),
		Payload:   json.RawMessage(raw),
	}
	next, effects, err := reducer.Reduce(l.canonical, evt)
	if err != nil {
		return fmt.Errorf("canonical reducer failed: %w", err)
	}
	l.canonical = next
	if l.effectLedger == nil {
		l.effectLedger = reducer.NewEffectLedger()
	}
	for _, effect := range effects {
		l.effectLedger.Record(effect)
	}
	if err := l.persistCanonicalCheckpoint(); err != nil {
		return fmt.Errorf("canonical checkpoint persistence failed: %w", err)
	}
	if len(effects) > 0 {
		l.logger.Debug("canonical effects emitted", "type", string(eventType), "count", len(effects))
	}
	return nil
}
