package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/poteto/noodle/devinapi"
	"github.com/poteto/noodle/internal/subagentgate"
	"github.com/poteto/noodle/parse"
)

type fakeDevinCloudAPI struct {
	mu sync.Mutex

	createRequests []devinapi.CreateSessionRequest
	createSession  devinapi.Session
	createErr      error

	sessionScript []devinapi.Session
	getErr        error
	getCalls      int

	messagePage  devinapi.MessagePage
	messagePages map[string]devinapi.MessagePage
	messageErr   error
	listAfter    []string

	sentMessages    []devinapi.SendMessageRequest
	sendErr         error
	terminateCalls  []bool
	terminateErr    error
	terminateResult devinapi.Session
}

func (f *fakeDevinCloudAPI) CreateSession(_ context.Context, request devinapi.CreateSessionRequest) (*devinapi.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createRequests = append(f.createRequests, request)
	if f.createErr != nil {
		return nil, f.createErr
	}
	session := f.createSession
	return &session, nil
}

func (f *fakeDevinCloudAPI) GetSession(_ context.Context, _ string) (*devinapi.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if len(f.sessionScript) == 0 {
		session := f.createSession
		return &session, nil
	}
	index := f.getCalls - 1
	if index >= len(f.sessionScript) {
		index = len(f.sessionScript) - 1
	}
	session := f.sessionScript[index]
	return &session, nil
}

func (f *fakeDevinCloudAPI) ListMessages(_ context.Context, _ string, params devinapi.ListMessagesParams) (*devinapi.MessagePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.messageErr != nil {
		return nil, f.messageErr
	}
	after := strings.TrimSpace(params.After)
	f.listAfter = append(f.listAfter, after)
	if f.messagePages != nil {
		page := f.messagePages[after]
		return &page, nil
	}
	page := f.messagePage
	return &page, nil
}

func (f *fakeDevinCloudAPI) SendMessage(_ context.Context, _ string, request devinapi.SendMessageRequest) (*devinapi.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sentMessages = append(f.sentMessages, request)
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	session := f.createSession
	return &session, nil
}

func (f *fakeDevinCloudAPI) TerminateSession(_ context.Context, _ string, archive bool) (*devinapi.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terminateCalls = append(f.terminateCalls, archive)
	if f.terminateErr != nil {
		return nil, f.terminateErr
	}
	session := f.terminateResult
	if session.SessionID == "" {
		session = f.createSession
	}
	return &session, nil
}

func devinCloudTestSession(id string, status devinapi.SessionStatus, detail devinapi.SessionStatusDetail) devinapi.Session {
	session := devinapi.Session{SessionID: id, URL: "https://devin.ai/sessions/" + id, Status: status}
	if detail != "" {
		session.StatusDetail = &detail
	}
	return session
}

func setupLinkedDevinCloudWorktree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitForDevinCloudTest(t, repo, "init")
	runGitForDevinCloudTest(t, repo, "config", "user.name", "Noodle Test")
	runGitForDevinCloudTest(t, repo, "config", "user.email", "noodle@example.test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitForDevinCloudTest(t, repo, "add", "README.md")
	runGitForDevinCloudTest(t, repo, "commit", "-m", "initial")
	linked := filepath.Join(root, "linked")
	runGitForDevinCloudTest(t, repo, "worktree", "add", "-b", "cook-test", linked)
	return linked
}

func runGitForDevinCloudTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func newDevinCloudTestDispatcher(t *testing.T, api *fakeDevinCloudAPI, runtimeDir string) *DevinCloudDispatcher {
	t.Helper()
	dispatcher := NewDevinCloudDispatcher(DevinCloudDispatcherConfig{
		RuntimeDir:   runtimeDir,
		API:          api,
		OrgID:        "org-test",
		Repository:   "https://github.com/example/project.git",
		Platform:     "linux",
		MaxACULimit:  7,
		PollInterval: time.Millisecond,
	})
	dispatcher.pushBranch = func(context.Context, string, string) error { return nil }
	dispatcher.remoteBranchExists = func(context.Context, string, string) (bool, error) { return true, nil }
	return dispatcher
}

func devinCloudDispatchRequest(worktreePath string) DispatchRequest {
	return DispatchRequest{
		Name:         "cloud-test",
		Prompt:       "Implement the cloud change.",
		Provider:     "devin",
		Model:        "swe-2-medium",
		WorktreePath: worktreePath,
		Title:        "Cloud test",
		Runtime:      "devin",
	}
}

func TestDevinCloudWorktreeDirtyIgnoresOnlyManagedSubagentGate(t *testing.T) {
	linked := setupLinkedDevinCloudWorktree(t)
	statePath := subagentgate.StatePath(filepath.Join(t.TempDir(), "session"))
	command := subagentgate.Command(statePath, 1)
	if err := subagentgate.Install(linked, command, statePath); err != nil {
		t.Fatalf("install managed gate: %v", err)
	}

	dirty, err := devinCloudWorktreeDirty(linked)
	if err != nil {
		t.Fatalf("devinCloudWorktreeDirty: %v", err)
	}
	if dirty {
		t.Fatal("managed-only subagent gate made the cloud worktree dirty")
	}

	if err := os.WriteFile(filepath.Join(linked, ".devin", "config.local.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write user devin config: %v", err)
	}
	dirty, err = devinCloudWorktreeDirty(linked)
	if err != nil {
		t.Fatalf("devinCloudWorktreeDirty with user config: %v", err)
	}
	if !dirty {
		t.Fatal("user-owned .devin config did not make the cloud worktree dirty")
	}
}

func waitForDevinCloudDone(t *testing.T, session Session) {
	t.Helper()
	select {
	case <-session.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("devin cloud session did not finish")
	}
}

func TestDevinCloudDispatchCreatesSessionAndCompletes(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking),
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
		messagePage: devinapi.MessagePage{Items: []devinapi.SessionMessage{{
			CreatedAt: 1,
			EventID:   "message-1",
			Message:   "Implemented the requested change.",
			Source:    devinapi.MessageSourceDevin,
		}}},
	}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	waitForDevinCloudDone(t, session)

	outcome := session.Outcome()
	if outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed", outcome)
	}
	if !outcome.HasDeliverable {
		t.Fatal("outcome should have a deliverable")
	}
	if !session.Controller().Steerable() {
		t.Fatal("cloud controller should be steerable")
	}

	api.mu.Lock()
	if len(api.createRequests) != 1 {
		t.Fatalf("create request count = %d", len(api.createRequests))
	}
	createReq := api.createRequests[0]
	api.mu.Unlock()
	if len(createReq.Repos) != 1 || createReq.Repos[0] != "example/project" {
		t.Fatalf("repos = %#v", createReq.Repos)
	}
	if createReq.BypassApproval == nil || !*createReq.BypassApproval {
		t.Fatal("bypass approval should be true")
	}
	if createReq.Resumable == nil || !*createReq.Resumable {
		t.Fatal("resumable should be true")
	}
	if createReq.MaxACULimit == nil || *createReq.MaxACULimit != 7 {
		t.Fatalf("max acu limit = %#v", createReq.MaxACULimit)
	}
	if createReq.DevinMode == nil || *createReq.DevinMode != devinapi.DevinModeSWE2Medium {
		t.Fatalf("devin mode = %#v, want swe-2-medium", createReq.DevinMode)
	}
	if !strings.Contains(createReq.Prompt, "Required git workflow") || !strings.Contains(createReq.Prompt, "Implement the cloud change.") {
		t.Fatalf("cloud prompt missing workflow or task: %q", createReq.Prompt)
	}

	sessionDir := filepath.Join(runtimeDir, "sessions", session.ID())
	metadataPayload, err := os.ReadFile(filepath.Join(sessionDir, "devin.json"))
	if err != nil {
		t.Fatalf("read devin metadata: %v", err)
	}
	var metadata devinMetadata
	if err := json.Unmarshal(metadataPayload, &metadata); err != nil {
		t.Fatalf("parse devin metadata: %v", err)
	}
	if !metadata.Cloud || metadata.RemoteSessionID != "devin-remote" || metadata.SyncBranch == "" {
		t.Fatalf("devin metadata = %#v", metadata)
	}

	spawnPayload, err := os.ReadFile(filepath.Join(sessionDir, "spawn.json"))
	if err != nil {
		t.Fatalf("read spawn metadata: %v", err)
	}
	var spawn map[string]json.RawMessage
	if err := json.Unmarshal(spawnPayload, &spawn); err != nil {
		t.Fatalf("parse spawn metadata: %v", err)
	}
	var syncResult SyncResult
	if err := json.Unmarshal(spawn["sync"], &syncResult); err != nil {
		t.Fatalf("parse sync result: %v", err)
	}
	if syncResult.Type != SyncResultTypeBranch || syncResult.Branch != metadata.SyncBranch {
		t.Fatalf("sync result = %#v, branch metadata %#v", syncResult, metadata)
	}

	canonicalPayload, err := os.ReadFile(filepath.Join(sessionDir, "canonical.ndjson"))
	if err != nil {
		t.Fatalf("read canonical events: %v", err)
	}
	canonical := string(canonicalPayload)
	if !strings.Contains(canonical, "Implemented the requested change.") {
		t.Fatalf("canonical events missing transcript message:\n%s", canonical)
	}
	if !strings.Contains(canonical, fmt.Sprintf("%q", parse.EventResult)) {
		t.Fatalf("canonical events missing result:\n%s", canonical)
	}
	if _, err := os.Stat(filepath.Join(sessionDir, "heartbeat.json")); err != nil {
		t.Fatalf("heartbeat missing: %v", err)
	}
}

func TestDevinCloudDispatchFailureMapsToFailedOutcome(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusError, devinapi.SessionStatusDetailOutOfCredits),
		},
	}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	waitForDevinCloudDone(t, session)
	outcome := session.Outcome()
	if outcome.Status != StatusFailed {
		t.Fatalf("outcome = %#v, want failed", outcome)
	}
	canonicalPayload, err := os.ReadFile(filepath.Join(runtimeDir, "sessions", session.ID(), "canonical.ndjson"))
	if err != nil {
		t.Fatalf("read canonical events: %v", err)
	}
	if !strings.Contains(string(canonicalPayload), "out_of_credits") {
		t.Fatalf("canonical events missing failure detail:\n%s", canonicalPayload)
	}
}

func TestDevinCloudTerminateFailureStillClosesLocalSession(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking),
		},
		terminateErr: fmt.Errorf("termination unavailable"),
	}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))
	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := session.Terminate(); err == nil {
		t.Fatal("Terminate should return the API error")
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusCancelled {
		t.Fatalf("outcome = %#v, want cancelled", outcome)
	}
}

func TestDevinCloudControllerSendsSteeringMessages(t *testing.T) {
	api := &fakeDevinCloudAPI{createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, "")}
	session := newDevinCloudSession(devinCloudSessionConfig{
		id:       "local-session",
		remoteID: "devin-remote",
		api:      api,
	})
	controller := session.Controller()
	if err := controller.Interrupt(context.Background()); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	if err := controller.SendMessage(context.Background(), "Use the narrower approach."); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.sentMessages) != 2 {
		t.Fatalf("sent messages = %#v", api.sentMessages)
	}
	if !strings.Contains(api.sentMessages[0].Message, "Pause your current work") {
		t.Fatalf("interrupt message = %q", api.sentMessages[0].Message)
	}
	if api.sentMessages[1].Message != "Use the narrower approach." {
		t.Fatalf("steering message = %q", api.sentMessages[1].Message)
	}
}

func TestDevinCloudResumeReattachesAndCompletes(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	sessionID := "cloud-resume-test"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	req := devinCloudDispatchRequest(worktreePath)
	req.Name = "cloud-resume"
	if err := writeDispatchMetadata(runtimeDir, sessionID, req, time.Now().UTC()); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}
	if err := writeDevinMetadata(sessionDir, devinMetadata{
		Cloud:           true,
		RemoteSessionID: "devin-remote",
		OrgID:           "org-test",
		Repository:      "example/project",
		BaseBranch:      "cook-test",
		SyncBranch:      "noodle/" + sessionID,
	}); err != nil {
		t.Fatalf("write devin metadata: %v", err)
	}
	prompt := "[order:order-1]\nImplement the cloud change."
	if err := os.WriteFile(filepath.Join(sessionDir, "prompt.txt"), []byte(prompt), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inputPath(sessionDir), []byte(prompt), 0o644); err != nil {
		t.Fatal(err)
	}

	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
	}
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)
	session, err := dispatcher.Resume(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed", outcome)
	}
	spawnPayload, err := os.ReadFile(filepath.Join(sessionDir, "spawn.json"))
	if err != nil {
		t.Fatalf("read spawn metadata: %v", err)
	}
	if !strings.Contains(string(spawnPayload), `"type":"branch"`) {
		t.Fatalf("spawn metadata missing branch sync result: %s", spawnPayload)
	}
}

func TestNormalizeDevinCloudRepository(t *testing.T) {
	tests := map[string]string{
		"https://github.com/example/project":       "example/project",
		"https://github.com/example/project.git":   "example/project",
		"git@github.com:example/project.git":       "example/project",
		"ssh://git@github.com/example/project.git": "example/project",
		"example/project":                          "example/project",
	}
	for input, want := range tests {
		if got := normalizeDevinCloudRepository(input); got != want {
			t.Errorf("normalizeDevinCloudRepository(%q) = %q, want %q", input, got, want)
		}
	}
}

func newDevinCloudPollingTestSession(t *testing.T, api *fakeDevinCloudAPI, sessionID string) (*devinCloudSession, string) {
	t.Helper()
	sessionDir := filepath.Join(t.TempDir(), "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	session := newDevinCloudSession(devinCloudSessionConfig{
		id:            sessionID,
		remoteID:      "devin-remote",
		api:           api,
		stampedPath:   filepath.Join(sessionDir, "stamped.ndjson"),
		canonicalPath: filepath.Join(sessionDir, "canonical.ndjson"),
		prompt:        "test prompt",
		pollInterval:  time.Millisecond,
	})
	return session, sessionDir
}

func readDevinCloudHeartbeatTime(t *testing.T, path string) time.Time {
	t.Helper()
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read heartbeat: %v", err)
	}
	var heartbeat struct {
		Timestamp time.Time `json:"timestamp"`
	}
	if err := json.Unmarshal(payload, &heartbeat); err != nil {
		t.Fatalf("parse heartbeat: %v", err)
	}
	return heartbeat.Timestamp
}

func TestDevinCloudHeartbeatContinuesDuringRetryableAPIOutage(t *testing.T) {
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking),
		getErr:        &devinapi.APIError{StatusCode: 500, Retryable: true, RetryAfter: time.Minute, Detail: "temporary outage"},
	}
	session, sessionDir := newDevinCloudPollingTestSession(t, api, "cloud-outage")
	ctx, cancel := context.WithCancel(context.Background())
	session.start(ctx)

	waitForDevinCloudTestCondition(t, "initial poll", func() bool {
		api.mu.Lock()
		defer api.mu.Unlock()
		return api.getCalls > 0
	})
	heartbeatPath := filepath.Join(sessionDir, "heartbeat.json")
	initial := readDevinCloudHeartbeatTime(t, heartbeatPath)
	session.trackerMu.Lock()
	session.lastHeartbeat = time.Now().Add(-time.Minute)
	session.trackerMu.Unlock()

	var refreshed time.Time
	waitForDevinCloudTestCondition(t, "heartbeat refresh during outage", func() bool {
		refreshed = readDevinCloudHeartbeatTime(t, heartbeatPath)
		return refreshed.After(initial)
	})
	cancel()
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusCancelled {
		t.Fatalf("outcome = %#v, want cancelled", outcome)
	}
}

func TestDevinCloudTranscriptPaginationAndResumeDeduplicatesMessages(t *testing.T) {
	endCursor := "cursor-1"
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
		messagePages: map[string]devinapi.MessagePage{
			"": {
				Items:       []devinapi.SessionMessage{{CreatedAt: 1, EventID: "message-1", Message: "first cloud message", Source: devinapi.MessageSourceDevin}},
				HasNextPage: true,
				EndCursor:   &endCursor,
			},
			"cursor-1": {
				Items: []devinapi.SessionMessage{{CreatedAt: 2, EventID: "message-2", Message: "second cloud message", Source: devinapi.MessageSourceDevin}},
			},
		},
	}
	session, sessionDir := newDevinCloudPollingTestSession(t, api, "cloud-transcript")
	session.start(context.Background())
	waitForDevinCloudDone(t, session)

	api.mu.Lock()
	afterCalls := append([]string(nil), api.listAfter...)
	api.mu.Unlock()
	if len(afterCalls) < 2 || afterCalls[0] != "" || afterCalls[1] != "cursor-1" {
		t.Fatalf("message pagination cursors = %#v", afterCalls)
	}
	if _, err := os.Stat(filepath.Join(sessionDir, "cloud_messages.json")); err != nil {
		t.Fatalf("transcript state missing: %v", err)
	}

	resumed := newDevinCloudSession(devinCloudSessionConfig{
		id:            "cloud-transcript",
		remoteID:      "devin-remote",
		api:           api,
		stampedPath:   filepath.Join(sessionDir, "stamped.ndjson"),
		canonicalPath: filepath.Join(sessionDir, "canonical.ndjson"),
		prompt:        "test prompt",
		pollInterval:  time.Millisecond,
	})
	resumed.start(context.Background())
	waitForDevinCloudDone(t, resumed)

	canonicalPayload, err := os.ReadFile(filepath.Join(sessionDir, "canonical.ndjson"))
	if err != nil {
		t.Fatalf("read canonical events: %v", err)
	}
	canonical := string(canonicalPayload)
	if count := strings.Count(canonical, "first cloud message"); count != 1 {
		t.Fatalf("first message count = %d, want 1:\n%s", count, canonical)
	}
	if count := strings.Count(canonical, "second cloud message"); count != 1 {
		t.Fatalf("second message count = %d, want 1:\n%s", count, canonical)
	}
}

func TestDevinCloudDispatchRejectsModelTheAPICannotHonor(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
	}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)
	pushed := false
	dispatcher.pushBranch = func(context.Context, string, string) error {
		pushed = true
		return nil
	}

	req := devinCloudDispatchRequest(worktreePath)
	req.Model = "gpt-6-luna-medium"
	if _, err := dispatcher.Dispatch(context.Background(), req); err == nil {
		t.Fatal("dispatch accepted a model devin cloud cannot honor")
	} else if !strings.Contains(err.Error(), "cannot honor selected model") {
		t.Fatalf("dispatch error = %v, want a model-selection failure", err)
	}

	api.mu.Lock()
	creates := len(api.createRequests)
	api.mu.Unlock()
	if creates != 0 || pushed {
		t.Fatalf("dispatch side effects ran before model validation: creates=%d pushed=%v", creates, pushed)
	}
}

func waitForDevinCloudTestCondition(t *testing.T, description string, condition func() bool) {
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
