package githubrepo

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/lockfile"
)

type fakeCommandRunner struct {
	output []byte
	args   []string
	err    error
}

func (f *fakeCommandRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	f.args = append([]string(nil), args...)
	return f.output, f.err
}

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
		if err := MarkIssueCompleted(context.Background(), path, first); err != nil {
			t.Fatalf("MarkIssueCompleted(first): %v", err)
		}
	}
	if err := MarkIssueCompleted(context.Background(), path, second); err != nil {
		t.Fatalf("MarkIssueCompleted(second): %v", err)
	}
	cleared, err := ResetCompletedIssuesForRepository(context.Background(), path, "OWNER/ONE")
	if err != nil {
		t.Fatalf("ResetCompletedIssuesForRepository: %v", err)
	}
	if cleared != 1 {
		t.Fatalf("cleared markers = %d, want 1", cleared)
	}

	state, err := ReadIssueState(path)
	if err != nil {
		t.Fatalf("ReadIssueState: %v", err)
	}
	if !reflect.DeepEqual(state.CompletedIssueIDs, []string{second}) {
		t.Fatalf("completed IDs = %#v, want only %q", state.CompletedIssueIDs, second)
	}
}

func TestIssueStateMutationWaitsForExclusiveWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "github-repository-issues.json")
	id, err := IssueID("owner/repo", 1)
	if err != nil {
		t.Fatalf("IssueID: %v", err)
	}
	lock, err := lockfile.TryLock(path + ".lock")
	if err != nil {
		t.Fatalf("hold issue state lock: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Millisecond)
	defer cancel()
	if err := MarkIssueCompleted(ctx, path, id); err == nil {
		t.Fatal("MarkIssueCompleted succeeded while another writer held the lock")
	}
	if err := lock.Close(); err != nil {
		t.Fatalf("release issue state lock: %v", err)
	}
	if err := MarkIssueCompleted(context.Background(), path, id); err != nil {
		t.Fatalf("MarkIssueCompleted after lock release: %v", err)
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

func TestGHVerifierRequiresWriteAccess(t *testing.T) {
	for _, permission := range []string{"READ", "TRIAGE"} {
		runner := &fakeCommandRunner{
			output: []byte(`{"nameWithOwner":"owner/repo","viewerPermission":"` + permission + `"}`),
		}
		if _, err := (GHVerifier{Runner: runner}).VerifyWriteAccess(context.Background(), "owner/repo"); err == nil {
			t.Errorf("VerifyWriteAccess with %s permission succeeded, want error", permission)
		}
	}

	for _, permission := range []string{"WRITE", "MAINTAIN", "ADMIN"} {
		runner := &fakeCommandRunner{
			output: []byte(`{"nameWithOwner":"owner/repo","viewerPermission":"` + permission + `"}`),
		}
		if _, err := (GHVerifier{Runner: runner}).VerifyWriteAccess(context.Background(), "owner/repo"); err != nil {
			t.Errorf("VerifyWriteAccess with %s permission: %v", permission, err)
		}
	}
}

func TestGHVerifierValidatesInputBeforeCallingCLI(t *testing.T) {
	runner := &fakeCommandRunner{}
	if _, err := (GHVerifier{Runner: runner}).VerifyWriteAccess(context.Background(), "owner/repo;echo unsafe"); err == nil {
		t.Fatal("VerifyWriteAccess accepted malformed repository name")
	}
	if len(runner.args) != 0 {
		t.Fatalf("CLI called for invalid repository: %#v", runner.args)
	}
}

func TestGHVerifierUsesCanonicalRepositoryReturnedByGitHub(t *testing.T) {
	runner := &fakeCommandRunner{
		output: []byte(`{"nameWithOwner":"NewOwner/Repo","viewerPermission":"WRITE"}`),
	}
	got, err := (GHVerifier{Runner: runner}).VerifyWriteAccess(context.Background(), "oldowner/repo")
	if err != nil {
		t.Fatalf("VerifyWriteAccess: %v", err)
	}
	if got.Name != "newowner/repo" || got.Permission != "WRITE" {
		t.Fatalf("verified repository = %#v, want newowner/repo with WRITE", got)
	}
	if !reflect.DeepEqual(runner.args, []string{"repo", "view", "oldowner/repo", "--json", "nameWithOwner,viewerPermission"}) {
		t.Fatalf("gh arguments = %#v", runner.args)
	}
}
