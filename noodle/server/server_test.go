package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/internal/githubrepo"
	"github.com/poteto/noodle/internal/snapshot"
	"github.com/poteto/noodle/loop"
	"github.com/poteto/noodle/mise"
)

type staticProvider struct {
	state loop.LoopState
}

func (p *staticProvider) State() loop.LoopState { return p.state }

type fakeRepositoryVerifier struct {
	repository githubrepo.Repository
	err        error
	calls      []string
}

func (f *fakeRepositoryVerifier) VerifyWriteAccess(_ context.Context, repository string) (githubrepo.Repository, error) {
	f.calls = append(f.calls, repository)
	return f.repository, f.err
}

func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()

	broker := NewSessionEventBroker()
	fixed := time.Date(2026, 2, 25, 12, 0, 0, 0, time.UTC)
	s := New(Options{
		RuntimeDir:        dir,
		Addr:              "127.0.0.1:0",
		Now:               func() time.Time { return fixed },
		LoopStateProvider: &staticProvider{state: loop.LoopState{Status: "running"}},
		Broker:            broker,
	})
	return s, dir
}

func TestGetSnapshot(t *testing.T) {
	s, _ := testServer(t)

	req := httptest.NewRequest("GET", "/api/snapshot", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q, want application/json", ct)
	}

	var snap snapshot.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.UpdatedAt.IsZero() {
		t.Fatal("expected non-zero updated_at")
	}
}

func TestSetModelAssignmentPersistsAndQueuesControl(t *testing.T) {
	runtimeDir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Routing.Defaults.Provider = "devin"
	cfg.Routing.Defaults.Model = "swe-2-1-medium"
	cfg.Routing.Defaults.FallbackModels = []string{"swe-2-medium", "gpt-6-luna-medium"}
	s := New(Options{
		RuntimeDir: runtimeDir,
		Addr:       "127.0.0.1:0",
		Config:     &cfg,
	})

	req := httptest.NewRequest("PUT", "/api/config/models/ai-3", strings.NewReader(`{"model":"gpt-6-luna-medium"}`))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}

	var response []modelAssignmentStatus
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response) != 5 || response[3].Role != config.ModelRoleAI3 ||
		response[3].Model != "gpt-6-luna-medium" {
		t.Fatalf("model assignments = %+v, want AI 3 on GPT-6", response)
	}
	if got, want := strings.Join(response[3].FallbackModels, ","), "swe-2-1-medium,swe-2-medium"; got != want {
		t.Fatalf("AI 3 fallbacks = %q, want %q", got, want)
	}

	persisted, err := config.LoadModelAssignments(runtimeDir, cfg.Routing.Defaults)
	if err != nil {
		t.Fatalf("load persisted assignments: %v", err)
	}
	if persisted.Agents[2].Model != "gpt-6-luna-medium" {
		t.Fatalf("persisted AI 3 model = %q", persisted.Agents[2].Model)
	}
	controlData, err := os.ReadFile(filepath.Join(runtimeDir, "control.ndjson"))
	if err != nil {
		t.Fatalf("read control queue: %v", err)
	}
	var cmd loop.ControlCommand
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(controlData))), &cmd); err != nil {
		t.Fatalf("decode control command: %v", err)
	}
	if cmd.Action != "reload-model-assignments" {
		t.Fatalf("control command action = %q, want reload-model-assignments", cmd.Action)
	}
}

func TestSetModelAssignmentPersistsExplicitEmptyFallbacks(t *testing.T) {
	runtimeDir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Routing.Defaults.Provider = "devin"
	cfg.Routing.Defaults.Model = "swe-2-1-medium"
	cfg.Routing.Defaults.FallbackModels = []string{"swe-2-medium", "gpt-6-luna-medium"}
	s := New(Options{
		RuntimeDir: runtimeDir,
		Addr:       "127.0.0.1:0",
		Config:     &cfg,
	})

	req := httptest.NewRequest("PUT", "/api/config/models/ai-1", strings.NewReader(`{"model":"swe-2-1-medium","fallbacks":[]}`))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}

	var response []modelAssignmentStatus
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response) < 2 || response[1].Role != config.ModelRoleAI1 {
		t.Fatalf("model assignments = %+v, want AI 1 after scheduler", response)
	}
	if response[1].FallbackModels == nil || len(response[1].FallbackModels) != 0 {
		t.Fatalf("AI 1 fallbacks = %#v, want explicit empty chain", response[1].FallbackModels)
	}

	persisted, err := config.LoadModelAssignments(runtimeDir, cfg.Routing.Defaults)
	if err != nil {
		t.Fatalf("load persisted assignments: %v", err)
	}
	if persisted.Agents[0].FallbackModels == nil || len(persisted.Agents[0].FallbackModels) != 0 {
		t.Fatalf("persisted AI 1 fallbacks = %#v, want explicit empty chain", persisted.Agents[0].FallbackModels)
	}
}

func TestSetModelAssignmentRejectsUnsupportedModels(t *testing.T) {
	runtimeDir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Routing.Defaults.Provider = "devin"
	cfg.Routing.Defaults.Model = "swe-2-1-medium"
	s := New(Options{RuntimeDir: runtimeDir, Config: &cfg})
	req := httptest.NewRequest("PUT", "/api/config/models/ai-1", strings.NewReader(`{"model":"swe-2-1-max"}`))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(runtimeDir, "control.ndjson")); !os.IsNotExist(err) {
		t.Fatalf("control queue exists after invalid model, err=%v", err)
	}
}

func TestGetConfigReturnsModelSelectionOptionsAndAgentAssignments(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Skills.Paths = []string{t.TempDir()}
	cfg.Routing.Defaults.Provider = "devin"
	cfg.Routing.Defaults.Model = "swe-2-1-medium"
	cfg.Routing.Defaults.FallbackModels = []string{"swe-2-medium", "gpt-6-luna-medium"}
	modelPools := []mise.ModelPoolStatus{
		{
			Key:           "swe",
			Label:         "SWE",
			Models:        []string{"swe-2-1-medium", "swe-2-medium"},
			MaxConcurrent: 2,
			Active:        1,
		},
	}
	s := New(Options{
		Config:            &cfg,
		LoopStateProvider: &staticProvider{state: loop.LoopState{ActiveSummary: mise.ActiveSummary{ModelPools: modelPools}}},
	})

	req := httptest.NewRequest("GET", "/api/config", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}

	var response struct {
		Provider         string                  `json:"provider"`
		Model            string                  `json:"model"`
		Fallbacks        []string                `json:"fallbacks"`
		ModelOptions     []config.ModelOption    `json:"model_options"`
		ModelPools       []mise.ModelPoolStatus  `json:"model_pools"`
		ModelAssignments []modelAssignmentStatus `json:"model_assignments"`
	}
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Provider != "devin" || response.Model != "swe-2-1-medium" {
		t.Fatalf("routing = %s/%s, want devin/swe-2-1-medium", response.Provider, response.Model)
	}
	if got, want := strings.Join(response.Fallbacks, ","), "swe-2-medium,gpt-6-luna-medium"; got != want {
		t.Fatalf("fallbacks = %q, want %q", got, want)
	}
	if len(response.ModelOptions) != 3 || len(response.ModelAssignments) != 5 {
		t.Fatalf("model options/assignments = %d/%d, want 3/5", len(response.ModelOptions), len(response.ModelAssignments))
	}
	if response.ModelAssignments[0].Role != config.ModelRoleScheduler ||
		response.ModelAssignments[4].Role != config.ModelRoleAI4 {
		t.Fatalf("model assignment roles = %+v", response.ModelAssignments)
	}
	if len(response.ModelPools) != 1 || response.ModelPools[0].Key != "swe" || response.ModelPools[0].Active != 1 {
		t.Fatalf("model pools = %#v, want live SWE pool status", response.ModelPools)
	}
}

func TestGetRepositoriesReturnsProjectCatalogAndKeepsIssueSettings(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), githubrepo.Settings{
		IssueSources:                []githubrepo.Repository{{Name: "contributor/repo", Permission: "WRITE"}},
		ExcludedProjectRepositories: []string{"blocked/repo"},
	}); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	if err := githubrepo.WriteProjectRepositoryCatalog(
		githubrepo.ProjectRepositoryCatalogPath(runtimeDir),
		[]string{"markbentzjr/project-dashboard", "markbentzjr/kyron"},
	); err != nil {
		t.Fatalf("write project repository catalog: %v", err)
	}
	miseData := `{"backlog":[{"id":"1","title":"only active item","repository":"markbentzjr/kyron"}]}`
	if err := os.WriteFile(filepath.Join(runtimeDir, "mise.json"), []byte(miseData), 0o644); err != nil {
		t.Fatalf("write mise: %v", err)
	}
	s := New(Options{RuntimeDir: runtimeDir})

	req := httptest.NewRequest("GET", "/api/repositories", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}

	var response struct {
		IssueSources                []githubrepo.Repository `json:"issue_sources"`
		ExcludedProjectRepositories []string                `json:"excluded_project_repositories"`
		ProjectRepositories         []string                `json:"project_repositories"`
	}
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.IssueSources) != 1 || response.IssueSources[0].Name != "contributor/repo" {
		t.Fatalf("issue sources = %#v", response.IssueSources)
	}
	if len(response.ExcludedProjectRepositories) != 1 || response.ExcludedProjectRepositories[0] != "blocked/repo" {
		t.Fatalf("excluded repositories = %#v", response.ExcludedProjectRepositories)
	}
	if got := strings.Join(response.ProjectRepositories, ","); got != "markbentzjr/kyron,markbentzjr/project-dashboard" {
		t.Fatalf("Project repositories = %q", got)
	}
}

func TestUpdateRepositoryLinksVerifiedSourceWithoutChangingProjectExclusion(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), githubrepo.Settings{
		ExcludedProjectRepositories: []string{"contributor/repo"},
	}); err != nil {
		t.Fatalf("write initial settings: %v", err)
	}
	verifier := &fakeRepositoryVerifier{
		repository: githubrepo.Repository{Name: "Contributor/Repo", Permission: "WRITE"},
	}
	s := New(Options{RuntimeDir: runtimeDir, RepositoryVerifier: verifier})

	req := httptest.NewRequest("PUT", "/api/repositories", strings.NewReader(
		`{"repository":"CONTRIBUTOR/REPO","source":"issues","enabled":true}`,
	))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if strings.Join(verifier.calls, ",") != "contributor/repo" {
		t.Fatalf("verified repositories = %#v", verifier.calls)
	}

	settings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(runtimeDir))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if len(settings.IssueSources) != 1 || settings.IssueSources[0] != (githubrepo.Repository{Name: "contributor/repo", Permission: "WRITE"}) {
		t.Fatalf("issue sources = %#v", settings.IssueSources)
	}
	if len(settings.ExcludedProjectRepositories) != 1 || settings.ExcludedProjectRepositories[0] != "contributor/repo" {
		t.Fatalf("project exclusions = %#v, want the existing exclusion preserved", settings.ExcludedProjectRepositories)
	}
}

func TestUpdateRepositoryRejectsInsufficientWriteAccess(t *testing.T) {
	runtimeDir := t.TempDir()
	verifier := &fakeRepositoryVerifier{
		repository: githubrepo.Repository{Name: "owner/repo", Permission: "READ"},
	}
	s := New(Options{RuntimeDir: runtimeDir, RepositoryVerifier: verifier})

	req := httptest.NewRequest("PUT", "/api/repositories", strings.NewReader(
		`{"repository":"owner/repo","source":"issues","enabled":true}`,
	))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(githubrepo.SettingsPath(runtimeDir)); !os.IsNotExist(err) {
		t.Fatalf("settings written despite read-only access, stat error = %v", err)
	}
}

func TestUpdateRepositoryExcludesProjectTargetWithoutUnlinkingDirectSource(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), githubrepo.Settings{
		IssueSources: []githubrepo.Repository{{Name: "owner/repo", Permission: "WRITE"}},
	}); err != nil {
		t.Fatalf("write initial settings: %v", err)
	}
	s := New(Options{RuntimeDir: runtimeDir})

	req := httptest.NewRequest("PUT", "/api/repositories", strings.NewReader(
		`{"repository":"owner/repo","source":"project","enabled":false}`,
	))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	settings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(runtimeDir))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if len(settings.ExcludedProjectRepositories) != 1 || settings.ExcludedProjectRepositories[0] != "owner/repo" {
		t.Fatalf("excluded repositories = %#v", settings.ExcludedProjectRepositories)
	}
	if len(settings.IssueSources) != 1 || settings.IssueSources[0].Name != "owner/repo" {
		t.Fatalf("issue sources = %#v, want direct issue source preserved", settings.IssueSources)
	}
}

func TestUpdateRepositoryCanReincludeProjectTarget(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), githubrepo.Settings{
		ExcludedProjectRepositories: []string{"owner/repo"},
	}); err != nil {
		t.Fatalf("write initial settings: %v", err)
	}
	s := New(Options{RuntimeDir: runtimeDir})

	req := httptest.NewRequest("PUT", "/api/repositories", strings.NewReader(
		`{"repository":"owner/repo","source":"project","enabled":true}`,
	))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	settings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(runtimeDir))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if len(settings.ExcludedProjectRepositories) != 0 {
		t.Fatalf("excluded repositories = %#v, want empty", settings.ExcludedProjectRepositories)
	}
}

func TestUpdateRepositoryRejectsMalformedNameBeforeAccessCheck(t *testing.T) {
	verifier := &fakeRepositoryVerifier{}
	s := New(Options{RepositoryVerifier: verifier})

	req := httptest.NewRequest("PUT", "/api/repositories", strings.NewReader(
		`{"repository":"owner/repo;echo unsafe","source":"issues","enabled":true}`,
	))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
	if len(verifier.calls) != 0 {
		t.Fatalf("access verifier called for malformed name: %#v", verifier.calls)
	}
}

func TestRescanRepositoryIssuesClearsOnlyLinkedRepositoryMarkers(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), githubrepo.Settings{
		IssueSources: []githubrepo.Repository{{Name: "owner/one", Permission: "WRITE"}},
	}); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	first, _ := githubrepo.IssueID("owner/one", 1)
	second, _ := githubrepo.IssueID("owner/two", 2)
	if err := githubrepo.MarkIssueCompleted(context.Background(), githubrepo.IssueStatePath(runtimeDir), first); err != nil {
		t.Fatalf("mark first issue: %v", err)
	}
	if err := githubrepo.MarkIssueCompleted(context.Background(), githubrepo.IssueStatePath(runtimeDir), second); err != nil {
		t.Fatalf("mark second issue: %v", err)
	}
	s := New(Options{RuntimeDir: runtimeDir})

	req := httptest.NewRequest("POST", "/api/repositories/rescan", strings.NewReader(
		`{"repository":"OWNER/ONE"}`,
	))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var response struct {
		Repository              string `json:"repository"`
		CompletedMarkersCleared int    `json:"completed_markers_cleared"`
	}
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Repository != "owner/one" || response.CompletedMarkersCleared != 1 {
		t.Fatalf("rescan response = %#v", response)
	}
	state, err := githubrepo.ReadIssueState(githubrepo.IssueStatePath(runtimeDir))
	if err != nil {
		t.Fatalf("read issue state: %v", err)
	}
	if len(state.CompletedIssueIDs) != 1 || state.CompletedIssueIDs[0] != second {
		t.Fatalf("completed issues = %#v, want only %q", state.CompletedIssueIDs, second)
	}
}

func TestRescanRepositoryIssuesRequiresLinkedSource(t *testing.T) {
	s := New(Options{RuntimeDir: t.TempDir()})
	req := httptest.NewRequest("POST", "/api/repositories/rescan", strings.NewReader(
		`{"repository":"owner/repo"}`,
	))
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", w.Code, w.Body.String())
	}
}

func TestGetSessionEvents(t *testing.T) {
	s, _ := testServer(t)

	req := httptest.NewRequest("GET", "/api/sessions/nonexistent/events", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var events []snapshot.EventLine
	if err := json.NewDecoder(resp.Body).Decode(&events); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("event count = %d, want 0", len(events))
	}
}

func TestGetSessionEventsMissingSessionID(t *testing.T) {
	s, _ := testServer(t)

	req := httptest.NewRequest("GET", "/api/sessions/missing/events", nil)
	req.SetPathValue("id", " ")
	w := httptest.NewRecorder()
	s.handleSessionEvents(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	message := strings.TrimSpace(string(body))
	if message != "session ID missing" {
		t.Fatalf("message = %q, want %q", message, "session ID missing")
	}
	assertFailureStateMessage(t, message)
}

func TestPostControl(t *testing.T) {
	s, dir := testServer(t)

	body := strings.NewReader(`{"action":"pause"}`)
	req := httptest.NewRequest("POST", "/api/control", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var ack loop.ControlAck
	if err := json.NewDecoder(resp.Body).Decode(&ack); err != nil {
		t.Fatalf("decode ack: %v", err)
	}
	if ack.Action != "pause" {
		t.Fatalf("action = %q, want pause", ack.Action)
	}
	if ack.Status != "ok" {
		t.Fatalf("status = %q, want ok", ack.Status)
	}
	if ack.ID == "" {
		t.Fatal("expected non-empty id")
	}
	if ack.Failure != nil {
		t.Fatalf("ack failure = %#v, want nil", ack.Failure)
	}

	// Verify the command was written.
	data, err := os.ReadFile(filepath.Join(dir, "control.ndjson"))
	if err != nil {
		t.Fatalf("read control.ndjson: %v", err)
	}
	var cmd loop.ControlCommand
	if err := json.Unmarshal(data[:len(data)-1], &cmd); err != nil {
		t.Fatalf("parse command: %v", err)
	}
	if cmd.Action != "pause" {
		t.Fatalf("action = %q, want pause", cmd.Action)
	}
}

func TestPostControlPreservesProvidedID(t *testing.T) {
	s, dir := testServer(t)

	body := strings.NewReader(`{"id":"ui-cmd-1","action":"pause"}`)
	req := httptest.NewRequest("POST", "/api/control", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var ack loop.ControlAck
	if err := json.NewDecoder(resp.Body).Decode(&ack); err != nil {
		t.Fatalf("decode ack: %v", err)
	}
	if ack.ID != "ui-cmd-1" {
		t.Fatalf("ack id = %q, want ui-cmd-1", ack.ID)
	}

	data, err := os.ReadFile(filepath.Join(dir, "control.ndjson"))
	if err != nil {
		t.Fatalf("read control.ndjson: %v", err)
	}
	var cmd loop.ControlCommand
	if err := json.Unmarshal(data[:len(data)-1], &cmd); err != nil {
		t.Fatalf("parse command: %v", err)
	}
	if cmd.ID != "ui-cmd-1" {
		t.Fatalf("command id = %q, want ui-cmd-1", cmd.ID)
	}
}

func TestPostControlMissingAction(t *testing.T) {
	s, _ := testServer(t)

	body := strings.NewReader(`{"order_id":"123"}`)
	req := httptest.NewRequest("POST", "/api/control", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	message := strings.TrimSpace(string(rawBody))
	if message != "control action missing" {
		t.Fatalf("message = %q, want %q", message, "control action missing")
	}
	assertFailureStateMessage(t, message)
}

func TestPostControlInvalidJSON(t *testing.T) {
	s, _ := testServer(t)

	body := strings.NewReader(`not json`)
	req := httptest.NewRequest("POST", "/api/control", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	if w.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Result().StatusCode)
	}
}

func TestCORSHeaders(t *testing.T) {
	s, _ := testServer(t)

	req := httptest.NewRequest("GET", "/api/snapshot", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("CORS origin = %q, want http://localhost:5173", got)
	}
}

func TestCORSPreflight(t *testing.T) {
	s, _ := testServer(t)

	req := httptest.NewRequest("OPTIONS", "/api/control", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "POST") {
		t.Fatalf("allowed methods = %q, want POST in it", got)
	}
}

func TestCORSBlocksNonLocalhost(t *testing.T) {
	s, _ := testServer(t)

	req := httptest.NewRequest("GET", "/api/snapshot", nil)
	req.Header.Set("Origin", "https://evil.com")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected no CORS header for non-localhost, got %q", got)
	}
}

func TestWSConnection(t *testing.T) {
	s, _ := testServer(t)

	ts := httptest.NewServer(s.httpServer.Handler)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WS dial: %v", err)
	}
	defer conn.Close()

	// Read the initial snapshot.
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read initial message: %v", err)
	}

	var envelope struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(msg, &envelope); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if envelope.Type != "snapshot" {
		t.Fatalf("type = %q, want snapshot", envelope.Type)
	}

	var snap snapshot.Snapshot
	if err := json.Unmarshal(envelope.Data, &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.UpdatedAt.IsZero() {
		t.Fatal("expected non-zero updated_at in WS snapshot")
	}
}

func TestWSHubDiffGating(t *testing.T) {
	broker := NewSessionEventBroker()
	hub := newWSHub(broker)
	dir := t.TempDir()

	fixed := time.Date(2026, 2, 25, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return fixed }

	provider := &staticProvider{state: loop.LoopState{Status: "running"}}

	sub := &mockSubscriber{}
	// Wrap mock as a wsClient-like subscriber via the hub's broadcast path.
	// Instead, test directly via loadAndBroadcast by adding a real wsClient.
	// Use a channel-based approach: add a fake wsClient with a buffered send channel.
	fakeSend := make(chan []byte, 16)
	fakeClient := &wsClient{
		send: fakeSend,
		hub:  hub,
	}
	hub.addClient(fakeClient)
	_ = sub // not used in this approach

	// First load should broadcast.
	hub.loadAndBroadcast(dir, now, provider, nil)
	select {
	case msg := <-fakeSend:
		if !strings.Contains(string(msg), `"type":"snapshot"`) {
			t.Fatalf("expected snapshot envelope, got %s", msg)
		}
	default:
		t.Fatal("expected broadcast on first load")
	}

	// Second load with same data should NOT broadcast (diff gating).
	hub.loadAndBroadcast(dir, now, provider, nil)
	select {
	case msg := <-fakeSend:
		t.Fatalf("expected no broadcast on unchanged data, got %s", msg)
	default:
		// Good, no message.
	}

	hub.removeClient(fakeClient)
}

func TestWSHubDiffGatingIgnoresActiveSessionClockDrift(t *testing.T) {
	broker := NewSessionEventBroker()
	hub := newWSHub(broker)
	dir := t.TempDir()

	nowAt := time.Date(2026, 2, 25, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return nowAt }

	provider := &staticProvider{
		state: loop.LoopState{
			Status: "running",
			ActiveCooks: []loop.CookSummary{
				{
					SessionID:   "s-1",
					OrderID:     "o-1",
					TaskKey:     "execute",
					DisplayName: "Cook 1",
					Status:      "running",
					StartedAt:   nowAt.Add(-10 * time.Second),
				},
			},
		},
	}

	fakeSend := make(chan []byte, 16)
	fakeClient := &wsClient{
		send: fakeSend,
		hub:  hub,
	}
	hub.addClient(fakeClient)

	// First load should broadcast.
	hub.loadAndBroadcast(dir, now, provider, nil)
	select {
	case <-fakeSend:
	default:
		t.Fatal("expected broadcast on first load")
	}

	// Advance time only. Without hash normalization this would rebroadcast
	// because active session duration/last_activity changed.
	nowAt = nowAt.Add(2 * time.Second)
	hub.loadAndBroadcast(dir, now, provider, nil)
	select {
	case msg := <-fakeSend:
		t.Fatalf("expected no broadcast on clock-only active session drift, got %s", msg)
	default:
	}

	hub.removeClient(fakeClient)
}

func TestWSHubBroadcastPreservesActiveSessionDuration(t *testing.T) {
	broker := NewSessionEventBroker()
	hub := newWSHub(broker)
	nowAt := time.Date(2026, 2, 25, 12, 0, 0, 0, time.UTC)
	provider := &staticProvider{
		state: loop.LoopState{
			Status: "running",
			ActiveCooks: []loop.CookSummary{
				{
					SessionID: "s-1",
					OrderID:   "o-1",
					TaskKey:   "execute",
					Status:    "running",
					StartedAt: nowAt.Add(-10 * time.Second),
				},
			},
		},
	}

	fakeSend := make(chan []byte, 1)
	fakeClient := &wsClient{send: fakeSend, hub: hub}
	hub.addClient(fakeClient)
	t.Cleanup(func() { hub.removeClient(fakeClient) })

	hub.loadAndBroadcast(t.TempDir(), func() time.Time { return nowAt }, provider, nil)

	var msg []byte
	select {
	case msg = <-fakeSend:
	default:
		t.Fatal("expected initial snapshot broadcast")
	}

	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(msg, &envelope); err != nil {
		t.Fatalf("decode snapshot envelope: %v", err)
	}
	var got snapshot.Snapshot
	if err := json.Unmarshal(envelope.Data, &got); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(got.Active) != 1 {
		t.Fatalf("active count = %d, want 1", len(got.Active))
	}
	if len(got.Sessions) != 1 {
		t.Fatalf("session count = %d, want 1", len(got.Sessions))
	}
	if got.Active[0].DurationSeconds != 10 {
		t.Errorf("active duration_seconds = %d, want 10", got.Active[0].DurationSeconds)
	}
	if got.Sessions[0].DurationSeconds != 10 {
		t.Errorf("session duration_seconds = %d, want 10", got.Sessions[0].DurationSeconds)
	}

}

func TestWSClientCloseUnsubscribesAllSessions(t *testing.T) {
	broker := NewSessionEventBroker()
	hub := newWSHub(broker)
	client := &wsClient{
		send: make(chan []byte, 1),
		hub:  hub,
	}
	hub.addClient(client)
	broker.Subscribe("s1", client)
	broker.Subscribe("s2", client)

	client.Close()

	if len(broker.subscribers) != 0 {
		t.Fatalf("subscribers should be empty after close, got %d", len(broker.subscribers))
	}
}

func TestWSHubBroadcastDisconnectsSlowClients(t *testing.T) {
	broker := NewSessionEventBroker()
	hub := newWSHub(broker)
	client := &wsClient{
		send: make(chan []byte, 1),
		hub:  hub,
	}
	// Fill channel so Send returns false and triggers disconnect.
	client.send <- []byte(`{"type":"snapshot"}`)

	hub.addClient(client)
	broker.Subscribe("s1", client)
	hub.broadcastSnapshot([]byte(`{"type":"snapshot"}`))

	hub.mu.RLock()
	_, exists := hub.clients[client]
	hub.mu.RUnlock()
	if exists {
		t.Fatal("slow client should be removed from hub after failed send")
	}
	if len(broker.subscribers) != 0 {
		t.Fatalf("slow client should be unsubscribed from broker, got %d subscriptions", len(broker.subscribers))
	}
}

func TestWSSubscribeSessionEvents(t *testing.T) {
	s, dir := testServer(t)

	// Write some events to disk for backfill.
	sessionID := "test-session-1"
	sessionDir := filepath.Join(dir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	ev := event.Event{
		Type:      event.EventAction,
		Payload:   json.RawMessage(`{"tool":"read","message":"reading file"}`),
		Timestamp: time.Now(),
		SessionID: sessionID,
	}
	evData, _ := json.Marshal(ev)
	if err := os.WriteFile(filepath.Join(sessionDir, "events.ndjson"), append(evData, '\n'), 0o644); err != nil {
		t.Fatalf("write events: %v", err)
	}

	ts := httptest.NewServer(s.httpServer.Handler)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WS dial: %v", err)
	}
	defer conn.Close()

	// Read and discard the initial snapshot.
	conn.ReadMessage()

	// Send subscribe.
	subMsg, _ := json.Marshal(map[string]string{
		"type":       "subscribe",
		"session_id": sessionID,
	})
	if err := conn.WriteMessage(websocket.TextMessage, subMsg); err != nil {
		t.Fatalf("write subscribe: %v", err)
	}

	// Read backfill.
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read backfill: %v", err)
	}
	var backfill struct {
		Type      string `json:"type"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &backfill); err != nil {
		t.Fatalf("unmarshal backfill: %v", err)
	}
	if backfill.Type != "backfill" {
		t.Fatalf("type = %q, want backfill", backfill.Type)
	}
	if backfill.SessionID != sessionID {
		t.Fatalf("session_id = %q, want %q", backfill.SessionID, sessionID)
	}

	// Read subscribed ack.
	_, raw, err = conn.ReadMessage()
	if err != nil {
		t.Fatalf("read subscribed: %v", err)
	}
	var ack struct {
		Type      string `json:"type"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &ack); err != nil {
		t.Fatalf("unmarshal ack: %v", err)
	}
	if ack.Type != "subscribed" {
		t.Fatalf("type = %q, want subscribed", ack.Type)
	}
}

func TestWSControl(t *testing.T) {
	s, dir := testServer(t)

	ts := httptest.NewServer(s.httpServer.Handler)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WS dial: %v", err)
	}
	defer conn.Close()

	// Read and discard the initial snapshot.
	conn.ReadMessage()

	// Send control command via WS.
	ctrlMsg, _ := json.Marshal(map[string]any{
		"type": "control",
		"data": map[string]string{
			"id":     "ui-ws-1",
			"action": "pause",
		},
	})
	if err := conn.WriteMessage(websocket.TextMessage, ctrlMsg); err != nil {
		t.Fatalf("write control: %v", err)
	}

	// Read control ack.
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read control ack: %v", err)
	}
	var ackEnv struct {
		Type string          `json:"type"`
		Data loop.ControlAck `json:"data"`
	}
	if err := json.Unmarshal(raw, &ackEnv); err != nil {
		t.Fatalf("unmarshal ack: %v", err)
	}
	if ackEnv.Type != "control_ack" {
		t.Fatalf("type = %q, want control_ack", ackEnv.Type)
	}
	if ackEnv.Data.Action != "pause" {
		t.Fatalf("action = %v, want pause", ackEnv.Data.Action)
	}
	if ackEnv.Data.ID != "ui-ws-1" {
		t.Fatalf("id = %q, want ui-ws-1", ackEnv.Data.ID)
	}
	if ackEnv.Data.Failure != nil {
		t.Fatalf("ack failure = %#v, want nil", ackEnv.Data.Failure)
	}

	// Verify the command was written to disk.
	data, err := os.ReadFile(filepath.Join(dir, "control.ndjson"))
	if err != nil {
		t.Fatalf("read control.ndjson: %v", err)
	}
	var cmd loop.ControlCommand
	if err := json.Unmarshal(data[:len(data)-1], &cmd); err != nil {
		t.Fatalf("parse command: %v", err)
	}
	if cmd.Action != "pause" {
		t.Fatalf("action = %q, want pause", cmd.Action)
	}
	if cmd.ID != "ui-ws-1" {
		t.Fatalf("command id = %q, want ui-ws-1", cmd.ID)
	}
}

func TestIsLocalhostOrigin(t *testing.T) {
	cases := []struct {
		origin string
		want   bool
	}{
		{"http://localhost:5173", true},
		{"http://127.0.0.1:5173", true},
		{"http://[::1]:5173", true},
		{"https://evil.com", false},
		{"http://localhost.evil.com:5173", false},
		{"", false},
	}
	for _, tc := range cases {
		got := isLocalhostOrigin(tc.origin)
		if got != tc.want {
			t.Errorf("isLocalhostOrigin(%q) = %v, want %v", tc.origin, got, tc.want)
		}
	}
}

func TestPostControlEnqueue(t *testing.T) {
	s, dir := testServer(t)

	body := strings.NewReader(`{"action":"enqueue","order_id":"task-99","prompt":"Fix the bug","task_key":"execute","provider":"claude","model":"claude-opus-4-6"}`)
	req := httptest.NewRequest("POST", "/api/control", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}

	data, err := os.ReadFile(filepath.Join(dir, "control.ndjson"))
	if err != nil {
		t.Fatalf("read control: %v", err)
	}
	var cmd loop.ControlCommand
	if err := json.Unmarshal(data[:len(data)-1], &cmd); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cmd.Action != "enqueue" {
		t.Fatalf("action = %q", cmd.Action)
	}
	if cmd.Prompt != "Fix the bug" {
		t.Fatalf("prompt = %q", cmd.Prompt)
	}
	if cmd.TaskKey != "execute" {
		t.Fatalf("task_key = %q", cmd.TaskKey)
	}
}

func TestGetIndex(t *testing.T) {
	s, _ := testServer(t)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type = %q, want text/html", ct)
	}
}

func TestFindPort(t *testing.T) {
	addr, err := FindPort("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("FindPort(127.0.0.1, 0): %v", err)
	}
	if addr == "" {
		t.Fatal("expected non-empty addr")
	}
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("addr = %q, want 127.0.0.1:*", addr)
	}
}

func TestFindPortBindsConfiguredHost(t *testing.T) {
	addr, err := FindPort("0.0.0.0", 0)
	if err != nil {
		t.Fatalf("FindPort(0.0.0.0, 0): %v", err)
	}
	if !strings.HasPrefix(addr, "0.0.0.0:") {
		t.Fatalf("addr = %q, want 0.0.0.0:*", addr)
	}
}

func TestFindPortSkipsBusy(t *testing.T) {
	// Occupy a port, then verify FindPort skips it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	addr, err := FindPort("127.0.0.1", port)
	if err != nil {
		t.Fatalf("FindPort(127.0.0.1, %d): %v", port, err)
	}
	// Should have found port+1 or later.
	if addr == fmt.Sprintf("127.0.0.1:%d", port) {
		t.Fatalf("FindPort returned the busy port %d", port)
	}
}

func TestSnapshotIncludesWarnings(t *testing.T) {
	dir := t.TempDir()
	fixed := time.Date(2026, 2, 25, 12, 0, 0, 0, time.UTC)

	s := New(Options{
		RuntimeDir:        dir,
		Addr:              "127.0.0.1:0",
		Now:               func() time.Time { return fixed },
		LoopStateProvider: &staticProvider{state: loop.LoopState{Status: "running"}},
		Warnings:          []string{"unknown runtime \"tmux\" (valid: process, sprites, cursor)"},
	})

	req := httptest.NewRequest("GET", "/api/snapshot", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var snap snapshot.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(snap.Warnings) != 1 {
		t.Fatalf("warnings count = %d, want 1", len(snap.Warnings))
	}
	if snap.Warnings[0] != "unknown runtime \"tmux\" (valid: process, sprites, cursor)" {
		t.Fatalf("warning = %q", snap.Warnings[0])
	}
}

func TestSessionEventsAfterFilter(t *testing.T) {
	s, _ := testServer(t)

	// No sessions exist, so events for any session should be empty.
	req := httptest.NewRequest("GET", "/api/sessions/cook-a/events?after=2026-02-25T00:00:00Z", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var events []snapshot.EventLine
	if err := json.NewDecoder(resp.Body).Decode(&events); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("event count = %d, want 0", len(events))
	}
}

func assertFailureStateMessage(t *testing.T, message string) {
	t.Helper()
	isWordBoundary := func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	}
	words := strings.FieldsFunc(strings.ToLower(message), isWordBoundary)
	for _, term := range []string{"must", "required", "requires", "expected"} {
		for _, word := range words {
			if word == term {
				t.Fatalf("message %q contains expectation-style term %q", message, term)
			}
		}
	}
}
