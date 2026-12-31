package githubrepo

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNormalizeRepositoryName(t *testing.T) {
	got, err := NormalizeRepositoryName("  MarkBentzJr/Project-Dashboard ")
	if err != nil {
		t.Fatalf("NormalizeRepositoryName: %v", err)
	}
	if got != "markbentzjr/project-dashboard" {
		t.Fatalf("normalized name = %q, want markbentzjr/project-dashboard", got)
	}

	for _, invalid := range []string{
		"",
		"owner",
		"owner/repo/extra",
		"owner/repo;echo unsafe",
		"https://github.com/owner/repo",
		"owner/repo?tab=issues",
	} {
		if _, err := NormalizeRepositoryName(invalid); err == nil {
			t.Errorf("NormalizeRepositoryName(%q) succeeded, want error", invalid)
		}
	}
}

func TestReadSettingsMissingFileReturnsEmptyLists(t *testing.T) {
	got, err := ReadSettings(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("ReadSettings: %v", err)
	}
	if got.IssueSources == nil || got.ExcludedProjectRepositories == nil {
		t.Fatalf("settings slices should be empty, got %#v", got)
	}
}

func TestWriteSettingsCanonicalizesAndDeduplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".noodle", "github-repositories.json")
	settings := Settings{
		IssueSources: []Repository{
			{Name: "Owner/Repo", Permission: "write"},
			{Name: "owner/repo", Permission: "WRITE"},
		},
		ExcludedProjectRepositories: []string{"Other/Repo", "other/repo"},
	}

	if err := WriteSettings(path, settings); err != nil {
		t.Fatalf("WriteSettings: %v", err)
	}
	got, err := ReadSettings(path)
	if err != nil {
		t.Fatalf("ReadSettings: %v", err)
	}
	want := Settings{
		IssueSources:                []Repository{{Name: "owner/repo", Permission: "WRITE"}},
		ExcludedProjectRepositories: []string{"other/repo"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("settings = %#v, want %#v", got, want)
	}
}

func TestIssueIDRoundTripsRepositoryAndNumber(t *testing.T) {
	id, err := IssueID("Owner/Repo.Name", 83)
	if err != nil {
		t.Fatalf("IssueID: %v", err)
	}
	repo, number, ok := ParseIssueID(id)
	if !ok {
		t.Fatalf("ParseIssueID(%q) failed", id)
	}
	if repo != "owner/repo.name" || number != 83 {
		t.Fatalf("parsed issue = %s#%d, want owner/repo.name#83", repo, number)
	}
	if _, err := IssueID("owner/repo", 0); err == nil {
		t.Fatal("IssueID accepted a non-positive issue number")
	}
}

func TestCompletedIssueStateIsIdempotentAndRepositoryScoped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "github-repository-issues.json")
	first, _ := IssueID("owner/one", 1)
	second, _ := IssueID("owner/two", 2)

	for range 2 {
		if err := MarkIssueCompleted(path, first); err != nil {
			t.Fatalf("MarkIssueCompleted(first): %v", err)
		}
	}
	if err := MarkIssueCompleted(path, second); err != nil {
		t.Fatalf("MarkIssueCompleted(second): %v", err)
	}
	if err := ResetCompletedIssuesForRepository(path, "OWNER/ONE"); err != nil {
		t.Fatalf("ResetCompletedIssuesForRepository: %v", err)
	}

	state, err := ReadIssueState(path)
	if err != nil {
		t.Fatalf("ReadIssueState: %v", err)
	}
	if !reflect.DeepEqual(state.CompletedIssueIDs, []string{second}) {
		t.Fatalf("completed IDs = %#v, want only %q", state.CompletedIssueIDs, second)
	}
}

func TestReadSettingsRejectsMalformedJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "github-repositories.json")
	if err := os.WriteFile(path, []byte(`{"issue_sources":`), 0o644); err != nil {
		t.Fatalf("write malformed settings: %v", err)
	}
	if _, err := ReadSettings(path); err == nil {
		t.Fatal("ReadSettings accepted malformed JSON")
	}
}
