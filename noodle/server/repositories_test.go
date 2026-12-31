package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/poteto/noodle/internal/githubrepo"
)

type fakeRepositoryVerifier struct {
	repository githubrepo.Repository
	err        error
	calls      []string
}

func (f *fakeRepositoryVerifier) VerifyWriteAccess(_ context.Context, repository string) (githubrepo.Repository, error) {
	f.calls = append(f.calls, repository)
	return f.repository, f.err
}

func TestUpdateRepositoryUnlinkClearsOnlyThatRepositoriesCompletionMarkers(t *testing.T) {
	runtimeDir := t.TempDir()
	settings := githubrepo.Settings{
		IssueSources: []githubrepo.Repository{
			{Name: "owner/one", Permission: "WRITE"},
			{Name: "owner/two", Permission: "ADMIN"},
		},
	}
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), settings); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	first, err := githubrepo.IssueID("owner/one", 1)
	if err != nil {
		t.Fatalf("first issue ID: %v", err)
	}
	second, err := githubrepo.IssueID("owner/two", 2)
	if err != nil {
		t.Fatalf("second issue ID: %v", err)
	}
	for _, id := range []string{first, second} {
		if err := githubrepo.MarkIssueCompleted(context.Background(), githubrepo.IssueStatePath(runtimeDir), id); err != nil {
			t.Fatalf("mark issue %s: %v", id, err)
		}
	}

	s := New(Options{RuntimeDir: runtimeDir})
	req := httptest.NewRequest("PUT", "/api/repositories", strings.NewReader(
		`{"repository":"owner/one","source":"issues","enabled":false}`,
	))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	updatedSettings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(runtimeDir))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if len(updatedSettings.IssueSources) != 1 || updatedSettings.IssueSources[0].Name != "owner/two" {
		t.Fatalf("issue sources after unlink = %#v, want owner/two", updatedSettings.IssueSources)
	}
	state, err := githubrepo.ReadIssueState(githubrepo.IssueStatePath(runtimeDir))
	if err != nil {
		t.Fatalf("read issue state: %v", err)
	}
	if len(state.CompletedIssueIDs) != 1 || state.CompletedIssueIDs[0] != second {
		t.Fatalf("completion markers = %#v, want only %q", state.CompletedIssueIDs, second)
	}
}

func TestUpdateRepositoryRestoresLinkWhenCompletionMarkersCannotBeCleared(t *testing.T) {
	runtimeDir := t.TempDir()
	settings := githubrepo.Settings{
		IssueSources: []githubrepo.Repository{{Name: "owner/one", Permission: "WRITE"}},
	}
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), settings); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	if err := os.WriteFile(githubrepo.IssueStatePath(runtimeDir), []byte("{"), 0o644); err != nil {
		t.Fatalf("write malformed issue state: %v", err)
	}

	s := New(Options{RuntimeDir: runtimeDir})
	req := httptest.NewRequest("PUT", "/api/repositories", strings.NewReader(
		`{"repository":"owner/one","source":"issues","enabled":false}`,
	))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503: %s", rec.Code, rec.Body.String())
	}

	updatedSettings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(runtimeDir))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if len(updatedSettings.IssueSources) != 1 || updatedSettings.IssueSources[0].Name != "owner/one" {
		t.Fatalf("issue source after failed unlink = %#v, want owner/one restored", updatedSettings.IssueSources)
	}
}

func TestGetRepositoriesReturnsSettingsAndLatestProjectTargets(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), githubrepo.Settings{
		IssueSources:                []githubrepo.Repository{{Name: "contributor/repo", Permission: "WRITE"}},
		ExcludedProjectRepositories: []string{"blocked/repo"},
	}); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	miseData := `{"backlog":[
		{"id":"1","title":"first","repository":"owner/alpha"},
		{"id":"2","title":"second","repository_url":"https://github.com/Owner/Beta/issues/2"},
		{"id":"3","title":"duplicate","repository":"owner/alpha"},
		{"id":"4","title":"linked issue","source":"github-repository","repository":"owner/direct"}
	]}`
	if err := os.WriteFile(filepath.Join(runtimeDir, "mise.json"), []byte(miseData), 0o644); err != nil {
		t.Fatalf("write mise: %v", err)
	}
	s := New(Options{RuntimeDir: runtimeDir})

	req := httptest.NewRequest("GET", "/api/repositories", nil)
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var response struct {
		IssueSources                []githubrepo.Repository `json:"issue_sources"`
		ExcludedProjectRepositories []string                `json:"excluded_project_repositories"`
		ProjectRepositories         []string                `json:"project_repositories"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.IssueSources) != 1 || response.IssueSources[0].Name != "contributor/repo" {
		t.Fatalf("issue sources = %#v", response.IssueSources)
	}
	if len(response.ExcludedProjectRepositories) != 1 || response.ExcludedProjectRepositories[0] != "blocked/repo" {
		t.Fatalf("excluded repositories = %#v", response.ExcludedProjectRepositories)
	}
	if got := strings.Join(response.ProjectRepositories, ","); got != "owner/alpha,owner/beta" {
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
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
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
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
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
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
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

func TestRescanRepositoryIssuesClearsOnlyLinkedRepositoryMarkers(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(runtimeDir), githubrepo.Settings{
		IssueSources: []githubrepo.Repository{{Name: "owner/one", Permission: "WRITE"}},
	}); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	first, err := githubrepo.IssueID("owner/one", 1)
	if err != nil {
		t.Fatalf("first issue ID: %v", err)
	}
	second, err := githubrepo.IssueID("owner/two", 2)
	if err != nil {
		t.Fatalf("second issue ID: %v", err)
	}
	for _, id := range []string{first, second} {
		if err := githubrepo.MarkIssueCompleted(context.Background(), githubrepo.IssueStatePath(runtimeDir), id); err != nil {
			t.Fatalf("mark issue %s: %v", id, err)
		}
	}
	s := New(Options{RuntimeDir: runtimeDir})

	req := httptest.NewRequest("POST", "/api/repositories/rescan", strings.NewReader(
		`{"repository":"OWNER/ONE"}`,
	))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Repository              string `json:"repository"`
		CompletedMarkersCleared int    `json:"completed_markers_cleared"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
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
