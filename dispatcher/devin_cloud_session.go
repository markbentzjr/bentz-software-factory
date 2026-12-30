package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/markbentzjr/noodle/devinapi"
	"github.com/markbentzjr/noodle/event"
	"github.com/markbentzjr/noodle/internal/filex"
)

const devinCloudPollPagesPerTick = 5

type devinCloudSessionConfig struct {
	id                  string
	remoteID            string
	api                 devinCloudAPI
	eventWriter         *event.EventWriter
	stampedPath         string
	canonicalPath       string
	prompt              string
	cloudPrompt         string
	warnings            []string
	sink                SessionEventSink
	pollInterval        time.Duration
	runtimeDir          string
	worktreePath        string
	baseBranch          string
	syncBranch          string
	persistedSyncBranch string
	remoteBranchExists  func(context.Context, string, string) (bool, error)
	deleteRemoteBranch  func(context.Context, string, string) error
}

type devinCloudTerminal struct {
	kind   string
	detail string
}

// devinCloudSession is the local representative of one Devin Cloud session.
// It synthesizes an ACP-shaped NDJSON stream from REST status and transcript
// polling so the shared stamp and canonical event pipeline remains unchanged.
type devinCloudSession struct {
	sessionBase
	api                 devinCloudAPI
	remoteID            string
	cloudPrompt         string
	pollInterval        time.Duration
	runtimeDir          string
	worktreePath        string
	baseBranch          string
	syncBranch          string
	persistedSyncBranch string
	remoteBranchExists  func(context.Context, string, string) (bool, error)
	deleteRemoteBranch  func(context.Context, string, string) error

	terminal          chan devinCloudTerminal
	terminalRequested atomic.Int32
	startWarn         []string
}

func newDevinCloudSession(cfg devinCloudSessionConfig) *devinCloudSession {
	pollInterval := cfg.pollInterval
	if pollInterval <= 0 {
		pollInterval = defaultDevinCloudPollInterval
	}
	return &devinCloudSession{
		sessionBase: newSessionBase(sessionBaseConfig{
			id:            cfg.id,
			eventWriter:   cfg.eventWriter,
			stampedPath:   cfg.stampedPath,
			canonicalPath: cfg.canonicalPath,
			prompt:        cfg.prompt,
			sink:          cfg.sink,
		}),
		api:                 cfg.api,
		remoteID:            strings.TrimSpace(cfg.remoteID),
		cloudPrompt:         cfg.cloudPrompt,
		pollInterval:        pollInterval,
		runtimeDir:          strings.TrimSpace(cfg.runtimeDir),
		worktreePath:        strings.TrimSpace(cfg.worktreePath),
		baseBranch:          strings.TrimSpace(cfg.baseBranch),
		syncBranch:          strings.TrimSpace(cfg.syncBranch),
		persistedSyncBranch: strings.TrimSpace(cfg.persistedSyncBranch),
		remoteBranchExists:  cfg.remoteBranchExists,
		deleteRemoteBranch:  cfg.deleteRemoteBranch,
		terminal:            make(chan devinCloudTerminal, 1),
		startWarn:           append([]string(nil), cfg.warnings...),
	}
}

func (s *devinCloudSession) start(ctx context.Context) {
	s.writeInitialHeartbeat()
	rawReader, rawWriter := io.Pipe()

	s.wg.Add(3)
	go func() {
		defer s.wg.Done()
		defer s.closeStreamDone()
		defer rawReader.Close()
		interceptor := &canonicalLineInterceptor{onLine: func(line []byte) {
			s.consumeCanonicalLine(line, s.observeCanonicalEvent)
		}}
		s.processStream(ctx, rawReader, interceptor)
	}()

	go func() {
		defer s.wg.Done()
		s.pollLoop(ctx, rawWriter)
	}()

	go func() {
		defer s.wg.Done()
		interval := min(s.pollInterval, heartbeatThrottleInterval)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-s.done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.writeHeartbeat(nowUTC())
			}
		}
	}()

	go s.closeEventsWhenDone()

	for _, warning := range s.startWarn {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   warning,
			Timestamp: nowUTC(),
		})
	}
}

func (s *devinCloudSession) pollLoop(ctx context.Context, rawWriter *io.PipeWriter) {
	stream := &devinCloudEventStream{writer: rawWriter, sessionID: s.remoteID}

	exitCode := 0
	ctxCancelled := false
	finish := func() {
		_ = rawWriter.Close()
		s.resolveAndMarkDone(exitCode, ctxCancelled)
	}

	if err := stream.init(s.remoteID); err != nil {
		exitCode = 1
		finish()
		return
	}
	if err := stream.state("running", "", ""); err != nil {
		exitCode = 1
		finish()
		return
	}

	transcript := s.loadTranscriptState()
	statusNotices := map[devinapi.State]bool{}
	nextWait := time.Duration(0)

	pollOnce := func() (devinCloudTerminal, bool) {
		if terminal, ok := s.requestedTerminal(); ok && s.persistedSyncBranch == "" {
			return terminal, true
		}
		select {
		case terminal := <-s.terminal:
			if s.persistedSyncBranch == "" {
				return terminal, true
			}
		default:
		}

		s.writeHeartbeat(nowUTC())
		remote, err := s.api.GetSession(ctx, s.remoteID)
		if err != nil {
			if s.persistedSyncBranch != "" {
				return devinCloudTerminal{kind: "completed"}, true
			}
			if terminal, ok := s.requestedTerminal(); ok {
				return terminal, true
			}
			if ctx.Err() != nil {
				return devinCloudTerminal{kind: "cancelled", detail: "context cancelled"}, true
			}
			if devinapi.IsRetryable(err) {
				nextWait = devinCloudRetryAfter(err, s.pollInterval)
				s.publish(SessionEvent{
					Type:      "warning",
					Message:   "devin cloud poll failed: " + err.Error(),
					Timestamp: nowUTC(),
				})
				return devinCloudTerminal{}, false
			}
			return devinCloudTerminal{kind: "failed", detail: "devin cloud poll failed: " + err.Error()}, true
		}

		nextWait = 0
		state := remote.State()
		terminalKnown := state.IsTerminal() || s.persistedSyncBranch != ""
		transcriptChanged, messageErr := s.pollMessages(ctx, stream, transcript, terminalKnown)
		if transcriptChanged {
			if err := s.saveTranscriptState(transcript); err != nil {
				s.publish(SessionEvent{
					Type:      "warning",
					Message:   "write devin cloud transcript state: " + err.Error(),
					Timestamp: nowUTC(),
				})
			}
		}
		if err := messageErr; err != nil {
			if terminalKnown {
				s.publish(SessionEvent{
					Type:      "warning",
					Message:   "devin cloud transcript poll failed: " + err.Error(),
					Timestamp: nowUTC(),
				})
			} else {
				if terminal, ok := s.requestedTerminal(); ok {
					return terminal, true
				}
				if ctx.Err() != nil {
					return devinCloudTerminal{kind: "cancelled", detail: "context cancelled"}, true
				}
				if !devinapi.IsRetryable(err) {
					return devinCloudTerminal{kind: "failed", detail: "devin cloud transcript poll failed: " + err.Error()}, true
				}
				nextWait = devinCloudRetryAfter(err, s.pollInterval)
				s.publish(SessionEvent{
					Type:      "warning",
					Message:   "devin cloud transcript poll failed: " + err.Error(),
					Timestamp: nowUTC(),
				})
			}
		}

		if s.persistedSyncBranch != "" {
			return devinCloudTerminal{kind: "completed"}, true
		}
		switch state {
		case devinapi.StateCompleted:
			return devinCloudTerminal{kind: "completed"}, true
		case devinapi.StateFailed:
			if terminal, ok := s.requestedTerminal(); ok {
				return terminal, true
			}
			return devinCloudTerminal{kind: "failed", detail: devinCloudFailureDetail(remote)}, true
		case devinapi.StateCancelled:
			if terminal, ok := s.requestedTerminal(); ok {
				return terminal, true
			}
			return devinCloudTerminal{kind: "cancelled", detail: devinCloudCancellationDetail(remote)}, true
		case devinapi.StateWaitingForUser, devinapi.StateWaitingForApproval, devinapi.StateSuspended:
			if !statusNotices[state] {
				statusNotices[state] = true
				_ = stream.agentMessage("status-"+string(state), "devin cloud status: "+string(state))
			}
		}
		return devinCloudTerminal{}, false
	}

	waitDuration := func() time.Duration {
		if nextWait > 0 {
			return nextWait
		}
		return s.pollInterval
	}

	for {
		terminal, done := pollOnce()
		if done {
			terminal = s.finishTerminal(stream, terminal)
			if terminal.kind == "cancelled" {
				ctxCancelled = true
			}
			if terminal.kind == "failed" || terminal.kind == "killed" {
				exitCode = 1
			}
			finish()
			return
		}

		timer := time.NewTimer(waitDuration())
		select {
		case <-ctx.Done():
			timer.Stop()
			ctxCancelled = true
			s.finishTerminal(stream, devinCloudTerminal{kind: "cancelled", detail: "context cancelled"})
			finish()
			return
		case terminal := <-s.terminal:
			timer.Stop()
			terminal = s.finishTerminal(stream, terminal)
			if terminal.kind == "cancelled" {
				ctxCancelled = true
			}
			if terminal.kind == "failed" || terminal.kind == "killed" {
				exitCode = 1
			}
			finish()
			return
		case <-timer.C:
		}
	}
}

func (s *devinCloudSession) pollMessages(ctx context.Context, stream *devinCloudEventStream, state *devinCloudTranscriptState, drain bool) (bool, error) {
	changed := false
	after := strings.TrimSpace(state.Cursor)
	for pageIndex := 0; drain || pageIndex < devinCloudPollPagesPerTick; pageIndex++ {
		page, err := s.api.ListMessages(ctx, s.remoteID, devinapi.ListMessagesParams{After: after, First: 100})
		if err != nil {
			return changed, err
		}
		for _, message := range page.Items {
			key := strings.TrimSpace(message.EventID)
			if key == "" {
				key = fmt.Sprintf("%d/%s/%s", message.CreatedAt, message.Source, message.Message)
			}
			if state.Seen[key] {
				continue
			}
			text := strings.TrimSpace(message.Message)
			if text != "" {
				if message.Source == devinapi.MessageSourceUser {
					if text != strings.TrimSpace(s.cloudPrompt) {
						if err := stream.userMessage(key, text); err != nil {
							return changed, err
						}
					}
				} else if err := stream.agentMessage(key, text); err != nil {
					return changed, err
				}
			}
			state.Seen[key] = true
			changed = true
		}
		previousAfter := after
		if page.EndCursor != nil && strings.TrimSpace(*page.EndCursor) != "" {
			after = strings.TrimSpace(*page.EndCursor)
			if state.Cursor != after {
				state.Cursor = after
				changed = true
			}
		} else if page.HasNextPage {
			return changed, fmt.Errorf("devin cloud transcript pagination missing end cursor")
		}
		if !page.HasNextPage {
			return changed, nil
		}
		if after == previousAfter {
			return changed, fmt.Errorf("devin cloud transcript pagination cursor did not advance")
		}
	}
	return changed, nil
}

type devinCloudTranscriptState struct {
	Cursor string          `json:"cursor"`
	Seen   map[string]bool `json:"seen"`
}

func (s *devinCloudSession) transcriptStatePath() string {
	return filepath.Join(filepath.Dir(s.canonicalPath), "cloud_messages.json")
}

func (s *devinCloudSession) loadTranscriptState() *devinCloudTranscriptState {
	state := &devinCloudTranscriptState{Seen: map[string]bool{}}
	data, err := os.ReadFile(s.transcriptStatePath())
	if err != nil {
		return state
	}
	if err := json.Unmarshal(data, state); err != nil {
		return &devinCloudTranscriptState{Seen: map[string]bool{}}
	}
	if state.Seen == nil {
		state.Seen = map[string]bool{}
	}
	return state
}

func (s *devinCloudSession) saveTranscriptState(state *devinCloudTranscriptState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode devin cloud transcript state: %w", err)
	}
	if err := filex.WriteFileAtomic(s.transcriptStatePath(), data); err != nil {
		return fmt.Errorf("write devin cloud transcript state: %w", err)
	}
	return nil
}

func (s *devinCloudSession) finishTerminal(stream *devinCloudEventStream, terminal devinCloudTerminal) devinCloudTerminal {
	final := terminal
	if final.kind == "completed" {
		if err := s.syncCompletedBranch(); err != nil {
			final = devinCloudTerminal{kind: "failed", detail: err.Error()}
		}
	} else {
		s.writeNoneSyncResult()
	}

	switch final.kind {
	case "completed":
		_ = stream.state("idle", "end_turn", "")
	case "cancelled":
		detail := strings.TrimSpace(final.detail)
		if detail == "" {
			detail = "devin cloud session cancelled"
		}
		_ = stream.state("error", "error", detail)
	case "failed", "killed":
		detail := strings.TrimSpace(final.detail)
		if detail == "" {
			detail = "devin cloud session " + final.kind
		}
		_ = stream.state("error", "error", detail)
	default:
		_ = stream.state("error", "error", "devin cloud session ended unexpectedly")
	}
	s.cleanupBaseBranch()
	return final
}

func (s *devinCloudSession) syncCompletedBranch() error {
	if s.persistedBranchResult() != "" {
		return nil
	}
	if s.remoteBranchExists == nil || s.worktreePath == "" || s.syncBranch == "" {
		s.writeCloudSyncResult(SyncResult{Type: SyncResultTypeNone})
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	exists, err := s.remoteBranchExists(ctx, s.worktreePath, s.syncBranch)
	if err != nil {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   "devin cloud branch check failed: " + err.Error(),
			Timestamp: nowUTC(),
		})
		return fmt.Errorf("verify devin cloud delivery branch %s: %w", s.syncBranch, err)
	}
	result := SyncResult{Type: SyncResultTypeNone}
	if exists {
		result = SyncResult{Type: SyncResultTypeBranch, Branch: s.syncBranch}
	}
	s.writeCloudSyncResult(result)
	return nil
}

func (s *devinCloudSession) persistedBranchResult() string {
	if s.persistedSyncBranch != "" {
		return s.persistedSyncBranch
	}
	if s.runtimeDir == "" || s.id == "" {
		return ""
	}
	result, ok, err := readSyncResult(s.runtimeDir, s.id)
	if err != nil || !ok {
		return ""
	}
	if strings.EqualFold(result.Type, SyncResultTypeBranch) {
		return result.Branch
	}
	return ""
}

func (s *devinCloudSession) writeNoneSyncResult() {
	s.writeCloudSyncResult(SyncResult{Type: SyncResultTypeNone})
}

func (s *devinCloudSession) writeCloudSyncResult(result SyncResult) {
	if s.runtimeDir == "" || s.id == "" {
		return
	}
	if err := writeSyncResult(s.runtimeDir, s.id, result); err != nil {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   "write sync result: " + err.Error(),
			Timestamp: nowUTC(),
		})
	}
}

func (s *devinCloudSession) cleanupBaseBranch() {
	if s.deleteRemoteBranch == nil || s.worktreePath == "" || s.baseBranch == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := s.deleteRemoteBranch(ctx, s.worktreePath, s.baseBranch); err != nil {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   "devin cloud base branch cleanup failed: " + err.Error(),
			Timestamp: nowUTC(),
		})
	}
}

func devinCloudRetryAfter(err error, fallback time.Duration) time.Duration {
	var apiErr *devinapi.APIError
	if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
		return apiErr.RetryAfter
	}
	return fallback
}

func devinCloudFailureDetail(remote *devinapi.Session) string {
	if remote != nil && remote.StatusDetail != nil {
		return "devin cloud session failed: " + string(*remote.StatusDetail)
	}
	return "devin cloud session failed"
}

func devinCloudCancellationDetail(remote *devinapi.Session) string {
	if remote != nil && remote.StatusDetail != nil {
		return "devin cloud session cancelled: " + string(*remote.StatusDetail)
	}
	return "devin cloud session cancelled"
}

func (s *devinCloudSession) requestedTerminal() (devinCloudTerminal, bool) {
	switch s.terminalRequested.Load() {
	case 1:
		return devinCloudTerminal{kind: "cancelled", detail: "terminated by user"}, true
	case 2:
		return devinCloudTerminal{kind: "killed", detail: "killed by user"}, true
	default:
		return devinCloudTerminal{}, false
	}
}

func (s *devinCloudSession) signalTerminal(terminal devinCloudTerminal) {
	select {
	case s.terminal <- terminal:
	default:
	}
}

// Terminate asks Devin Cloud to terminate the remote session without archiving it.
func (s *devinCloudSession) Terminate() error {
	if s.api == nil || s.remoteID == "" {
		return nil
	}
	s.terminalRequested.Store(1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err := s.api.TerminateSession(ctx, s.remoteID, false)
	if err != nil {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   "devin cloud termination failed: " + err.Error(),
			Timestamp: nowUTC(),
		})
	}
	s.signalTerminal(devinCloudTerminal{kind: "cancelled", detail: "terminated by user"})
	return err
}

// ForceKill terminates and archives the remote session, then marks the local
// representative killed even if the final poll has not finished yet.
func (s *devinCloudSession) ForceKill() error {
	if s.api == nil || s.remoteID == "" {
		return nil
	}
	s.terminalRequested.Store(2)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	_, err := s.api.TerminateSession(ctx, s.remoteID, true)
	cancel()
	if err != nil {
		s.publish(SessionEvent{
			Type:      "warning",
			Message:   "devin cloud kill failed: " + err.Error(),
			Timestamp: nowUTC(),
		})
	}
	s.signalTerminal(devinCloudTerminal{kind: "killed", detail: "killed by user"})
	s.markDone("killed")
	return err
}

func (s *devinCloudSession) Controller() AgentController {
	return &devinCloudController{api: s.api, remoteID: s.remoteID}
}

type devinCloudController struct {
	api      devinCloudAPI
	remoteID string
	mu       sync.Mutex
}

func (c *devinCloudController) Steerable() bool { return true }

func (c *devinCloudController) SendMessage(ctx context.Context, prompt string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.api.SendMessage(ctx, c.remoteID, devinapi.SendMessageRequest{Message: prompt})
	return err
}

func (c *devinCloudController) Interrupt(ctx context.Context) error {
	return c.SendMessage(ctx, "Pause your current work and wait for the next instruction.")
}

func devinCloudRemoteBranchExists(ctx context.Context, worktreePath, branch string) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", worktreePath, "ls-remote", "--exit-code", "--heads", "origin", branch)
	output, err := cmd.CombinedOutput()
	if err == nil {
		return true, nil
	}
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 {
		return false, nil
	}
	return false, fmt.Errorf("%s: %w", strings.TrimSpace(string(output)), err)
}

var _ Session = (*devinCloudSession)(nil)
