package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/markbentzjr/noodle/devinapi"
	"github.com/markbentzjr/noodle/dispatcher"
	"github.com/markbentzjr/noodle/parse"
)

type devinCloudRuntimeFakeAPI struct {
	mu sync.Mutex

	sessions map[string]devinapi.Session
	getErrs  map[string]error

	getCalls  map[string]int
	listCalls map[string]int
}

func newDevinCloudRuntimeFakeAPI() *devinCloudRuntimeFakeAPI {
	return &devinCloudRuntimeFakeAPI{
		sessions:  make(map[string]devinapi.Session),
		getErrs:   make(map[string]error),
		getCalls:  make(map[string]int),
		listCalls: make(map[string]int),
	}
}

func (f *devinCloudRuntimeFakeAPI) CreateSession(context.Context, devinapi.CreateSessionRequest) (*devinapi.Session, error) {
	return nil, fmt.Errorf("unexpected create session call")
}

func (f *devinCloudRuntimeFakeAPI) GetSession(_ context.Context, sessionID string) (*devinapi.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls[sessionID]++
	if err := f.getErrs[sessionID]; err != nil {
		return nil, err
	}
	session, ok := f.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("unknown remote session %s", sessionID)
	}
	return &session, nil
}

func (f *devinCloudRuntimeFakeAPI) ListMessages(_ context.Context, sessionID string, _ devinapi.ListMessagesParams) (*devinapi.MessagePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls[sessionID]++
	return &devinapi.MessagePage{}, nil
}

func (f *devinCloudRuntimeFakeAPI) SendMessage(_ context.Context, sessionID string, _ devinapi.SendMessageRequest) (*devinapi.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("unknown remote session %s", sessionID)
	}
	return &session, nil
}

func (f *devinCloudRuntimeFakeAPI) TerminateSession(_ context.Context, sessionID string, _ bool) (*devinapi.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("unknown remote session %s", sessionID)
	}
	return &session, nil
}

func (f *devinCloudRuntimeFakeAPI) getCallCount(sessionID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.getCalls[sessionID]
}

func (f *devinCloudRuntimeFakeAPI) totalGetCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0
	for _, count := range f.getCalls {
		total += count
	}
	return total
}

func devinCloudRuntimeRemoteSession(sessionID string, status devinapi.SessionStatus, detail devinapi.SessionStatusDetail) devinapi.Session {
	session := devinapi.Session{
		SessionID: sessionID,
		Status:    status,
		URL:       "https://devin.ai/sessions/" + sessionID,
	}
	if detail != "" {
		session.StatusDetail = &detail
	}
	return session
}

type devinCloudRecoverFixtureOptions struct {
	cloud        bool
	remoteID     string
	metaStatus   string
	prompt       string
	includeSpawn bool
}

func writeDevinCloudRecoverFixture(t *testing.T, runtimeDir, sessionID string, options devinCloudRecoverFixtureOptions) string {
	t.Helper()
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session fixture: %v", err)
	}

	devinMetadata := map[string]any{
		"cloud": options.cloud,
	}
	if strings.TrimSpace(options.remoteID) != "" {
		devinMetadata["remote_session_id"] = options.remoteID
		devinMetadata["sync_branch"] = "noodle/" + sessionID
	}
	writeDevinCloudRecoverJSON(t, filepath.Join(sessionDir, "devin.json"), devinMetadata)
	writeDevinCloudRecoverJSON(t, filepath.Join(sessionDir, "meta.json"), map[string]any{
		"session_id": sessionID,
		"status":     options.metaStatus,
	})

	if options.prompt != "" {
		if err := os.WriteFile(filepath.Join(sessionDir, "prompt.txt"), []byte(options.prompt), 0o644); err != nil {
			t.Fatalf("write prompt fixture: %v", err)
		}
	}
	if options.includeSpawn {
		writeDevinCloudRecoverJSON(t, filepath.Join(sessionDir, "spawn.json"), map[string]any{
			"session_id": sessionID,
			"provider":   "devin",
			"runtime":    "devin",
			"created_at": time.Now().UTC().Format(time.RFC3339Nano),
		})
	}
	return sessionDir
}

func writeDevinCloudRecoverJSON(t *testing.T, path string, value map[string]any) {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fixture %s: %v", path, err)
	}
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write fixture %s: %v", path, err)
	}
}

func newDevinCloudRuntimeForRecoverTest(api *devinCloudRuntimeFakeAPI, runtimeDir string) Runtime {
	cloudDispatcher := dispatcher.NewDevinCloudDispatcher(dispatcher.DevinCloudDispatcherConfig{
		RuntimeDir:   runtimeDir,
		API:          api,
		PollInterval: 5 * time.Millisecond,
	})
	return NewDevinCloudRuntime(cloudDispatcher, runtimeDir, 0)
}

func waitForDevinCloudRuntimeCondition(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func waitForDevinCloudRuntimeDone(t *testing.T, handle SessionHandle) {
	t.Helper()
	select {
	case <-handle.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session handle did not finish")
	}
}

func terminateDevinCloudRuntimeSession(t *testing.T, handle SessionHandle) {
	t.Helper()
	if err := handle.Terminate(); err != nil {
		t.Fatalf("terminate recovered session: %v", err)
	}
	waitForDevinCloudRuntimeDone(t, handle)
}

func forceKillRecoveredDevinCloudSessions(recovered []RecoveredSession) {
	for _, session := range recovered {
		if session.SessionHandle != nil {
			_ = session.SessionHandle.ForceKill()
		}
	}
}

func TestDevinCloudRuntimeRecoverSkipsLocalACPAndAdoptsCloudMetadata(t *testing.T) {
	runtimeDir := t.TempDir()
	writeDevinCloudRecoverFixture(t, runtimeDir, "cook-local-acp", devinCloudRecoverFixtureOptions{
		cloud:        false,
		remoteID:     "devin-local-acp",
		metaStatus:   "running",
		prompt:       "[order:local-order]\nRun locally.",
		includeSpawn: true,
	})
	writeDevinCloudRecoverFixture(t, runtimeDir, "cook-not-running", devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     "devin-not-running",
		metaStatus:   "completed",
		prompt:       "[order:finished-order]\nAlready done.",
		includeSpawn: true,
	})

	api := newDevinCloudRuntimeFakeAPI()
	api.sessions["devin-local-acp"] = devinCloudRuntimeRemoteSession("devin-local-acp", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking)
	api.sessions["devin-not-running"] = devinCloudRuntimeRemoteSession("devin-not-running", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking)
	rt := newDevinCloudRuntimeForRecoverTest(api, runtimeDir)

	recovered, err := rt.Recover(context.Background())
	t.Cleanup(func() { forceKillRecoveredDevinCloudSessions(recovered) })
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if len(recovered) != 1 {
		t.Fatalf("recovered %d sessions, want 1 cloud session: %#v", len(recovered), recovered)
	}
	if recovered[0].OrderID != "finished-order" {
		t.Fatalf("order ID = %q, want finished-order", recovered[0].OrderID)
	}
}

func TestDevinCloudRuntimeRecoverResumesCloudPollingAndExtractsOrder(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-cloud-live"
	remoteID := "devin-remote-live"
	writeDevinCloudRecoverFixture(t, runtimeDir, sessionID, devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     remoteID,
		metaStatus:   "running",
		prompt:       "[order:phase/alpha-1]\nImplement alpha.",
		includeSpawn: true,
	})

	api := newDevinCloudRuntimeFakeAPI()
	api.sessions[remoteID] = devinCloudRuntimeRemoteSession(remoteID, devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking)
	rt := newDevinCloudRuntimeForRecoverTest(api, runtimeDir)

	recovered, err := rt.Recover(context.Background())
	t.Cleanup(func() { forceKillRecoveredDevinCloudSessions(recovered) })
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if len(recovered) != 1 {
		t.Fatalf("recovered %d sessions, want 1", len(recovered))
	}

	session := recovered[0]
	if session.OrderID != "phase/alpha-1" {
		t.Fatalf("order ID = %q, want %q", session.OrderID, "phase/alpha-1")
	}
	if session.SessionHandle == nil {
		t.Fatal("recovered session handle is nil")
	}
	if session.SessionHandle.ID() != sessionID {
		t.Fatalf("session handle ID = %q, want %q", session.SessionHandle.ID(), sessionID)
	}
	if session.RuntimeName != "devin" {
		t.Fatalf("runtime name = %q, want devin", session.RuntimeName)
	}
	if session.Reason != "live Devin Cloud session found" {
		t.Fatalf("reason = %q", session.Reason)
	}

	waitForDevinCloudRuntimeCondition(t, "resumed polling", func() bool {
		return api.getCallCount(remoteID) >= 3
	})
	select {
	case <-session.SessionHandle.Done():
		t.Fatal("running remote session finished while API still reported it running")
	default:
	}

	terminateDevinCloudRuntimeSession(t, session.SessionHandle)
}

func TestDevinCloudRuntimeRecoverAdoptsSessionsDespiteInspectErrors(t *testing.T) {
	runtimeDir := t.TempDir()
	badSessionID := "cook-a-inspect-error"
	badRemoteID := "devin-inspect-error"
	validSessionID := "cook-z-valid"
	validRemoteID := "devin-valid"
	writeDevinCloudRecoverFixture(t, runtimeDir, badSessionID, devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     badRemoteID,
		metaStatus:   "running",
		prompt:       "[order:inspect-error]\nBroken inspect.",
		includeSpawn: true,
	})
	writeDevinCloudRecoverFixture(t, runtimeDir, validSessionID, devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     validRemoteID,
		metaStatus:   "running",
		prompt:       "[order:valid-order]\nKeep going.",
		includeSpawn: true,
	})

	api := newDevinCloudRuntimeFakeAPI()
	api.getErrs[badRemoteID] = fmt.Errorf("inspect unavailable")
	api.sessions[validRemoteID] = devinCloudRuntimeRemoteSession(validRemoteID, devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking)
	rt := newDevinCloudRuntimeForRecoverTest(api, runtimeDir)

	recovered, err := rt.Recover(context.Background())
	t.Cleanup(func() { forceKillRecoveredDevinCloudSessions(recovered) })
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if len(recovered) != 2 {
		t.Fatalf("recovered %d sessions, want both cloud sessions", len(recovered))
	}
	ids := map[string]bool{}
	for _, session := range recovered {
		if session.SessionHandle != nil {
			ids[session.SessionHandle.ID()] = true
		}
	}
	if !ids[badSessionID] || !ids[validSessionID] {
		t.Fatalf("recovered session ids = %#v, want %q and %q", ids, badSessionID, validSessionID)
	}

	for _, session := range recovered {
		_ = session.SessionHandle.ForceKill()
		waitForDevinCloudRuntimeDone(t, session.SessionHandle)
	}
}

func TestDevinCloudRuntimeRecoverSkipsBrokenResumeAndRecoversValidSessions(t *testing.T) {
	runtimeDir := t.TempDir()
	badSessionID := "cook-a-resume-error"
	badRemoteID := "devin-resume-error"
	validSessionID := "cook-z-valid"
	validRemoteID := "devin-valid"
	writeDevinCloudRecoverFixture(t, runtimeDir, badSessionID, devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     badRemoteID,
		metaStatus:   "running",
		prompt:       "[order:resume-error]\nMissing spawn metadata.",
		includeSpawn: false,
	})
	writeDevinCloudRecoverFixture(t, runtimeDir, validSessionID, devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     validRemoteID,
		metaStatus:   "running",
		prompt:       "[order:valid-order]\nKeep going.",
		includeSpawn: true,
	})

	api := newDevinCloudRuntimeFakeAPI()
	api.sessions[badRemoteID] = devinCloudRuntimeRemoteSession(badRemoteID, devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking)
	api.sessions[validRemoteID] = devinCloudRuntimeRemoteSession(validRemoteID, devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking)
	rt := newDevinCloudRuntimeForRecoverTest(api, runtimeDir)

	recovered, err := rt.Recover(context.Background())
	t.Cleanup(func() { forceKillRecoveredDevinCloudSessions(recovered) })
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if len(recovered) != 1 {
		t.Fatalf("recovered %d sessions, want 1 valid session", len(recovered))
	}
	if recovered[0].SessionHandle == nil {
		t.Fatal("valid recovered session handle is nil")
	}
	if recovered[0].SessionHandle.ID() != validSessionID {
		t.Fatalf("recovered session = %q, want %q", recovered[0].SessionHandle.ID(), validSessionID)
	}

	terminateDevinCloudRuntimeSession(t, recovered[0].SessionHandle)
}

func TestDevinCloudRuntimeRecoverAdoptsTerminalRemoteSessionForCanonicalCompletion(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-cloud-terminal"
	remoteID := "devin-remote-terminal"
	writeDevinCloudRecoverFixture(t, runtimeDir, sessionID, devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     remoteID,
		metaStatus:   "running",
		prompt:       "[order:terminal-order]\nAlready finished remotely.",
		includeSpawn: true,
	})

	api := newDevinCloudRuntimeFakeAPI()
	api.sessions[remoteID] = devinCloudRuntimeRemoteSession(remoteID, devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished)
	rt := newDevinCloudRuntimeForRecoverTest(api, runtimeDir)

	recovered, err := rt.Recover(context.Background())
	t.Cleanup(func() { forceKillRecoveredDevinCloudSessions(recovered) })
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if len(recovered) != 1 {
		t.Fatalf("recovered %d sessions, want 1 terminal remote session", len(recovered))
	}
	handle := recovered[0].SessionHandle
	if handle == nil {
		t.Fatal("terminal remote session was not adopted")
	}

	waitForDevinCloudRuntimeDone(t, handle)
	outcome := handle.Outcome()
	if outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed", outcome)
	}
	if !outcome.HasDeliverable {
		t.Fatalf("outcome = %#v, want deliverable from canonical completion", outcome)
	}

	canonicalPayload, err := os.ReadFile(filepath.Join(runtimeDir, "sessions", sessionID, "canonical.ndjson"))
	if err != nil {
		t.Fatalf("read canonical events: %v", err)
	}
	foundResult := false
	for _, line := range strings.Split(string(canonicalPayload), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var canonical parse.CanonicalEvent
		if err := json.Unmarshal([]byte(line), &canonical); err != nil {
			t.Fatalf("parse canonical line %q: %v", line, err)
		}
		if canonical.Type == parse.EventResult {
			foundResult = true
		}
	}
	if !foundResult {
		t.Fatalf("canonical events missing result completion:\n%s", canonicalPayload)
	}
}

func TestDevinCloudRuntimeRecoverSkipsConsumedAdoption(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-cloud-consumed"
	remoteID := "devin-remote-consumed"
	sessionDir := writeDevinCloudRecoverFixture(t, runtimeDir, sessionID, devinCloudRecoverFixtureOptions{
		cloud:        true,
		remoteID:     remoteID,
		metaStatus:   "completed",
		prompt:       "[order:consumed-order]\nAlready collected.",
		includeSpawn: true,
	})
	writeDevinCloudRecoverJSON(t, filepath.Join(sessionDir, dispatcher.SessionRecoveryCompleteFilename), map[string]any{
		"completed_at": time.Now().UTC().Format(time.RFC3339Nano),
	})

	api := newDevinCloudRuntimeFakeAPI()
	api.sessions[remoteID] = devinCloudRuntimeRemoteSession(remoteID, devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished)
	rt := newDevinCloudRuntimeForRecoverTest(api, runtimeDir)

	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if len(recovered) != 0 {
		t.Fatalf("recovered %d sessions, want consumed adoption skipped", len(recovered))
	}
	if got := api.totalGetCalls(); got != 0 {
		t.Fatalf("remote get calls = %d, want 0", got)
	}
}
