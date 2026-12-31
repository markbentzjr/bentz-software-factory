package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/poteto/noodle/internal/githubrepo"
)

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
