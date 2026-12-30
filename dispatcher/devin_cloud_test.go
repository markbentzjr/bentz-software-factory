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
	"sync/atomic"
	"testing"
	"time"

	"github.com/markbentzjr/noodle/devinapi"
	"github.com/markbentzjr/noodle/parse"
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

type failingDevinCloudWriter struct{}

func (failingDevinCloudWriter) Write(p []byte) (int, error) {
	return 0, fmt.Errorf("stream write failed")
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
	dispatcher.deleteBranch = func(context.Context, string, string) error { return nil }
	dispatcher.remoteBranchExists = func(context.Context, string, string) (bool, error) { return true, nil }
	return dispatcher
}

func devinCloudDispatchRequest(worktreePath string) DispatchRequest {
	return DispatchRequest{
		Name:         "cloud-test",
		Prompt:       "Implement the cloud change.",
		Provider:     "devin",
		Model:        "swe-2-1-medium",
		WorktreePath: worktreePath,
		Title:        "Cloud test",
		Runtime:      "devin",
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
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)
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
	if syncResult := readDevinCloudSpawnSyncResult(t, runtimeDir, session.ID()); syncResult.Type != SyncResultTypeNone || syncResult.Branch != "" {
		t.Fatalf("sync result = %#v, want explicit none for cancelled session", syncResult)
	}
	canonicalEvents := readDevinCloudCanonicalEvents(t, runtimeDir, session.ID())
	foundCancellation := false
	for _, canonical := range canonicalEvents {
		if canonical.Type == parse.EventCancelled {
			foundCancellation = true
		}
		if canonical.Type == parse.EventError && canonical.Terminal && strings.Contains(canonical.Message, "terminated by user") {
			t.Fatalf("user cancellation was emitted as terminal error: %#v", canonicalEvents)
		}
	}
	if !foundCancellation {
		t.Fatalf("canonical events missing cancellation: %#v", canonicalEvents)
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

func TestDevinCloudResumeUsesPersistedBranchSyncResult(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	sessionID := "cloud-resume-persisted-branch"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	req := devinCloudDispatchRequest(worktreePath)
	req.Name = "cloud-resume-persisted"
	if err := writeDispatchMetadata(runtimeDir, sessionID, req, time.Now().UTC()); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}
	branch := "noodle/" + sessionID
	if err := writeSyncResult(runtimeDir, sessionID, SyncResult{Type: SyncResultTypeBranch, Branch: branch}); err != nil {
		t.Fatalf("write branch sync result: %v", err)
	}
	if err := writeDevinMetadata(sessionDir, devinMetadata{
		Cloud:           true,
		RemoteSessionID: "devin-remote",
		OrgID:           "org-test",
		Repository:      "example/project",
		BaseBranch:      "noodle/base/" + sessionID,
		SyncBranch:      branch,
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

	api := &fakeDevinCloudAPI{getErr: fmt.Errorf("remote session gone")}
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)
	var branchChecks atomic.Int32
	dispatcher.remoteBranchExists = func(context.Context, string, string) (bool, error) {
		branchChecks.Add(1)
		return false, nil
	}
	session, err := dispatcher.Resume(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed from persisted branch result", outcome)
	}
	if syncResult := readDevinCloudSpawnSyncResult(t, runtimeDir, sessionID); syncResult.Type != SyncResultTypeBranch || syncResult.Branch != branch {
		t.Fatalf("sync result = %#v, want persisted branch %q", syncResult, branch)
	}
	if got := branchChecks.Load(); got != 0 {
		t.Fatalf("remote branch checks = %d, want 0 for persisted terminal result", got)
	}
}

func TestDevinCloudSuspendedTerminalDetailsFinishPolling(t *testing.T) {
	tests := []struct {
		name   string
		detail devinapi.SessionStatusDetail
		want   SessionStatus
	}{
		{name: "finished", detail: devinapi.SessionStatusDetailFinished, want: StatusCompleted},
		{name: "user request", detail: devinapi.SessionStatusDetailUserRequest, want: StatusCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remote := devinCloudTestSession("devin-remote", devinapi.SessionStatusSuspended, tt.detail)
			api := &fakeDevinCloudAPI{
				createSession: remote,
				sessionScript: []devinapi.Session{remote},
			}
			session, _ := newDevinCloudPollingTestSession(t, api, "cloud-suspended-"+string(tt.detail))
			session.start(context.Background())
			waitForDevinCloudDone(t, session)
			if outcome := session.Outcome(); outcome.Status != tt.want {
				t.Fatalf("outcome = %#v, want %s", outcome, tt.want)
			}
		})
	}
}

func TestDevinCloudTerminalWithoutTranscriptEmitsCanonicalOutcome(t *testing.T) {
	tests := []struct {
		name       string
		detail     devinapi.SessionStatusDetail
		wantStatus SessionStatus
		wantEvent  parse.EventType
	}{
		{name: "completed", detail: devinapi.SessionStatusDetailFinished, wantStatus: StatusCompleted, wantEvent: parse.EventResult},
		{name: "cancelled", detail: devinapi.SessionStatusDetailUserRequest, wantStatus: StatusCancelled, wantEvent: parse.EventCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remote := devinCloudTestSession("devin-remote", devinapi.SessionStatusSuspended, tt.detail)
			api := &fakeDevinCloudAPI{
				createSession: remote,
				sessionScript: []devinapi.Session{remote},
			}
			session, sessionDir := newDevinCloudPollingTestSession(t, api, "cloud-no-transcript-"+tt.name)
			session.start(context.Background())
			waitForDevinCloudDone(t, session)
			if outcome := session.Outcome(); outcome.Status != tt.wantStatus {
				t.Fatalf("outcome = %#v, want %s", outcome, tt.wantStatus)
			}
			runtimeDir := filepath.Dir(filepath.Dir(sessionDir))
			canonicalEvents := readDevinCloudCanonicalEvents(t, runtimeDir, session.ID())
			found := false
			for _, canonical := range canonicalEvents {
				if canonical.Type == tt.wantEvent {
					found = true
				}
			}
			if !found {
				t.Fatalf("canonical events missing %s: %#v", tt.wantEvent, canonicalEvents)
			}
		})
	}
}

func TestDevinCloudCompletedStateSurvivesTranscriptPollError(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
		messageErr: fmt.Errorf("transcript unavailable"),
	}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed despite transcript failure", outcome)
	}
	if syncResult := readDevinCloudSpawnSyncResult(t, runtimeDir, session.ID()); syncResult.Type != SyncResultTypeBranch {
		t.Fatalf("sync result = %#v, want branch delivery despite transcript failure", syncResult)
	}
}

func TestDevinCloudTerminalDrainsTranscriptPages(t *testing.T) {
	const pageCount = devinCloudPollPagesPerTick + 2
	cursors := make([]string, pageCount-1)
	for i := range cursors {
		cursors[i] = fmt.Sprintf("cursor-%d", i+1)
	}
	pages := map[string]devinapi.MessagePage{}
	for i := 0; i < pageCount; i++ {
		after := ""
		if i > 0 {
			after = cursors[i-1]
		}
		page := devinapi.MessagePage{
			Items: []devinapi.SessionMessage{{
				CreatedAt: int64(i + 1),
				EventID:   fmt.Sprintf("message-%d", i+1),
				Message:   fmt.Sprintf("cloud message %d", i+1),
				Source:    devinapi.MessageSourceDevin,
			}},
			HasNextPage: i < pageCount-1,
		}
		if page.HasNextPage {
			page.EndCursor = &cursors[i]
		}
		pages[after] = page
	}
	remote := devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished)
	api := &fakeDevinCloudAPI{
		createSession: remote,
		sessionScript: []devinapi.Session{remote},
		messagePages:  pages,
	}
	session, sessionDir := newDevinCloudPollingTestSession(t, api, "cloud-terminal-transcript-drain")
	session.start(context.Background())
	waitForDevinCloudDone(t, session)

	api.mu.Lock()
	afterCalls := append([]string(nil), api.listAfter...)
	api.mu.Unlock()
	if len(afterCalls) != pageCount {
		t.Fatalf("transcript page calls = %d, want %d: %#v", len(afterCalls), pageCount, afterCalls)
	}
	canonicalPayload, err := os.ReadFile(filepath.Join(sessionDir, "canonical.ndjson"))
	if err != nil {
		t.Fatalf("read canonical events: %v", err)
	}
	canonical := string(canonicalPayload)
	for i := 1; i <= pageCount; i++ {
		message := fmt.Sprintf("cloud message %d", i)
		if !strings.Contains(canonical, message) {
			t.Fatalf("canonical events missing %q:\n%s", message, canonical)
		}
	}
}

func TestDevinCloudTranscriptWriteErrorDoesNotMarkMessageSeen(t *testing.T) {
	api := &fakeDevinCloudAPI{messagePage: devinapi.MessagePage{Items: []devinapi.SessionMessage{{
		CreatedAt: 1,
		EventID:   "message-1",
		Message:   "cloud message",
		Source:    devinapi.MessageSourceDevin,
	}}}}
	state := &devinCloudTranscriptState{Seen: map[string]bool{}}
	session := &devinCloudSession{api: api, remoteID: "devin-remote"}
	stream := &devinCloudEventStream{writer: failingDevinCloudWriter{}, sessionID: "devin-remote"}

	changed, err := session.pollMessages(context.Background(), stream, state, false)
	if err == nil {
		t.Fatal("pollMessages should return the stream write error")
	}
	if changed {
		t.Fatal("pollMessages should not report a consumed message after the write error")
	}
	if state.Seen["message-1"] {
		t.Fatal("message was marked seen before a successful stream write")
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

func TestDevinCloudDispatchAllowsUntrackedFiles(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	if err := os.WriteFile(filepath.Join(worktreePath, "untracked.txt"), []byte("not part of HEAD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
	}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch with untracked files: %v", err)
	}
	waitForDevinCloudDone(t, session)
}

func TestDevinCloudDispatchRejectsTrackedChanges(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	if err := os.WriteFile(filepath.Join(worktreePath, "README.md"), []byte("modified but uncommitted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := &fakeDevinCloudAPI{createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, "")}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))
	pushCalled := false
	dispatcher.pushBranch = func(context.Context, string, string) error {
		pushCalled = true
		return nil
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err == nil {
		t.Fatal("Dispatch with tracked changes should fail")
	}
	if !strings.Contains(err.Error(), "uncommitted tracked changes") {
		t.Fatalf("Dispatch error = %v, want tracked-change explanation", err)
	}
	if session != nil {
		t.Fatalf("session = %#v, want nil", session)
	}
	if pushCalled {
		t.Fatal("base branch push happened despite tracked-worktree preflight failure")
	}
}

func TestDevinCloudDispatchAllowsDetachedHead(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	runGitForDevinCloudTest(t, worktreePath, "checkout", "--detach", "HEAD")
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
	}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch with detached HEAD: %v", err)
	}
	waitForDevinCloudDone(t, session)
}

func TestDevinCloudTranscriptPaginationMissingEndCursorFailsExplicitly(t *testing.T) {
	emptyCursor := ""
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking),
		},
		messagePages: map[string]devinapi.MessagePage{
			"": {
				Items:       []devinapi.SessionMessage{{CreatedAt: 1, EventID: "message-1", Message: "first cloud message", Source: devinapi.MessageSourceDevin}},
				HasNextPage: true,
				EndCursor:   &emptyCursor,
			},
		},
	}
	session, sessionDir := newDevinCloudPollingTestSession(t, api, "cloud-pagination-error")
	session.start(context.Background())
	waitForDevinCloudDone(t, session)

	if outcome := session.Outcome(); outcome.Status != StatusFailed {
		t.Fatalf("outcome = %#v, want failed", outcome)
	}
	api.mu.Lock()
	afterCalls := append([]string(nil), api.listAfter...)
	api.mu.Unlock()
	if len(afterCalls) != 1 || afterCalls[0] != "" {
		t.Fatalf("message pagination calls = %#v, want one initial page only", afterCalls)
	}
	runtimeDir := filepath.Dir(filepath.Dir(sessionDir))
	canonicalEvents := readDevinCloudCanonicalEvents(t, runtimeDir, "cloud-pagination-error")
	foundTerminalError := false
	for _, canonical := range canonicalEvents {
		if canonical.Type == parse.EventError && canonical.Terminal && strings.Contains(canonical.Message, "missing end cursor") {
			foundTerminalError = true
		}
	}
	if !foundTerminalError {
		t.Fatalf("canonical events missing terminal pagination error: %#v", canonicalEvents)
	}
}

func TestDevinCloudTerminalDeletesBaseBranch(t *testing.T) {
	tests := []struct {
		name      string
		remote    devinapi.Session
		terminate bool
	}{
		{
			name:   "completed",
			remote: devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
		{
			name:   "failed",
			remote: devinCloudTestSession("devin-remote", devinapi.SessionStatusError, devinapi.SessionStatusDetailOutOfCredits),
		},
		{
			name:      "cancelled",
			remote:    devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking),
			terminate: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			worktreePath := setupLinkedDevinCloudWorktree(t)
			api := &fakeDevinCloudAPI{
				createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
				sessionScript: []devinapi.Session{tt.remote},
			}
			dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))
			var mu sync.Mutex
			var pushes []string
			var deletes []string
			dispatcher.pushBranch = func(_ context.Context, _ string, branch string) error {
				mu.Lock()
				defer mu.Unlock()
				pushes = append(pushes, branch)
				return nil
			}
			dispatcher.deleteBranch = func(_ context.Context, _ string, branch string) error {
				mu.Lock()
				defer mu.Unlock()
				deletes = append(deletes, branch)
				return nil
			}

			session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
			if err != nil {
				t.Fatalf("Dispatch: %v", err)
			}
			if tt.terminate {
				if err := session.Terminate(); err != nil {
					t.Fatalf("Terminate: %v", err)
				}
			}
			waitForDevinCloudDone(t, session)

			mu.Lock()
			defer mu.Unlock()
			if len(pushes) != 1 || !strings.HasPrefix(pushes[0], "noodle/base/") {
				t.Fatalf("base branch pushes = %#v, want one noodle/base branch", pushes)
			}
			if len(deletes) != 1 || deletes[0] != pushes[0] {
				t.Fatalf("base branch deletes = %#v, want pushed branch %#v exactly once", deletes, pushes)
			}
		})
	}
}

func TestDevinCloudBaseBranchCleanupFailureIsWarning(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
	}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))
	dispatcher.deleteBranch = func(context.Context, string, string) error {
		return fmt.Errorf("delete unavailable")
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed despite cleanup warning", outcome)
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session events closed before base branch cleanup warning")
			}
			if ev.Type == "warning" && strings.Contains(ev.Message, "base branch cleanup failed") && strings.Contains(ev.Message, "delete unavailable") {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for base branch cleanup warning")
		}
	}
}

func readDevinCloudCanonicalEvents(t *testing.T, runtimeDir, sessionID string) []parse.CanonicalEvent {
	t.Helper()
	payload, err := os.ReadFile(filepath.Join(runtimeDir, "sessions", sessionID, "canonical.ndjson"))
	if err != nil {
		t.Fatalf("read canonical events: %v", err)
	}
	var events []parse.CanonicalEvent
	for _, line := range strings.Split(string(payload), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var canonical parse.CanonicalEvent
		if err := json.Unmarshal([]byte(line), &canonical); err != nil {
			t.Fatalf("parse canonical line %q: %v", line, err)
		}
		events = append(events, canonical)
	}
	return events
}

func readDevinCloudSpawnSyncResult(t *testing.T, runtimeDir, sessionID string) SyncResult {
	t.Helper()
	payload, err := os.ReadFile(filepath.Join(runtimeDir, "sessions", sessionID, "spawn.json"))
	if err != nil {
		t.Fatalf("read spawn metadata: %v", err)
	}
	var spawn struct {
		Sync SyncResult `json:"sync"`
	}
	if err := json.Unmarshal(payload, &spawn); err != nil {
		t.Fatalf("parse spawn metadata: %v", err)
	}
	return spawn.Sync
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
