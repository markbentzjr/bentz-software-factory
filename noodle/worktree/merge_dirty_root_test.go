package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An untracked file in the root checkout must block a local merge before any
// rebase or merge runs, and the worktree/branch must be left untouched.
func TestMergeBlockedByUntrackedRootFile(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	if err := app.Create("feat-blocked"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "feat-blocked")
	writeFile(t, filepath.Join(wtPath, "feat.txt"), "feature work")
	runGitIn(t, wtPath, "add", "feat.txt")
	runGitIn(t, wtPath, "commit", "-m", "add feat")

	headBefore := gitOutputIn(t, dir, "rev-parse", "HEAD")

	writeFile(t, filepath.Join(dir, "scratch.txt"), "uncommitted user work")
	err := app.Merge("feat-blocked")
	var dirtyErr *RootDirtyError
	if !errors.As(err, &dirtyErr) {
		t.Fatalf("Merge error = %v, want *RootDirtyError", err)
	}
	if !strings.Contains(dirtyErr.Status, "scratch.txt") {
		t.Fatalf("RootDirtyError status = %q, want scratch.txt listed", dirtyErr.Status)
	}

	if got := gitOutputIn(t, dir, "rev-parse", "HEAD"); got != headBefore {
		t.Fatalf("HEAD moved while merge was blocked: %s -> %s", headBefore, got)
	}
	if !fileExists(wtPath) {
		t.Fatal("blocked merge removed the completed worktree")
	}
	if !app.branchExists("feat-blocked") {
		t.Fatal("blocked merge deleted the completed branch")
	}
	if !fileExists(filepath.Join(dir, "scratch.txt")) {
		t.Fatal("blocked merge touched the untracked root file")
	}

	// Once the root is clean the same merge succeeds without respawning work.
	if err := os.Remove(filepath.Join(dir, "scratch.txt")); err != nil {
		t.Fatalf("remove scratch file: %v", err)
	}
	if err := app.Merge("feat-blocked"); err != nil {
		t.Fatalf("Merge after cleaning root failed: %v", err)
	}
	if !fileExists(filepath.Join(dir, "feat.txt")) {
		t.Error("merged file not found on main after retry")
	}
}

// An untracked file in the root checkout must block a remote-branch merge
// before the fetch runs.
func TestMergeRemoteBranchBlockedByUntrackedRootFile(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	headBefore := gitOutputIn(t, dir, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(dir, "scratch.txt"), "uncommitted user work")

	err := app.MergeRemoteBranch("noodle/remote-feat")
	var dirtyErr *RootDirtyError
	if !errors.As(err, &dirtyErr) {
		t.Fatalf("MergeRemoteBranch error = %v, want *RootDirtyError (guard ran before fetch)", err)
	}
	if got := gitOutputIn(t, dir, "rev-parse", "HEAD"); got != headBefore {
		t.Fatalf("HEAD moved while merge was blocked: %s -> %s", headBefore, got)
	}
	if !fileExists(filepath.Join(dir, "scratch.txt")) {
		t.Fatal("blocked merge touched the untracked root file")
	}
}

// Staged and unstaged tracked changes still block merges under the
// porcelain-based guard.
func TestMergeBlockedByTrackedChanges(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	if err := app.Create("feat-dirty"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "feat-dirty")
	writeFile(t, filepath.Join(wtPath, "feat.txt"), "feature work")
	runGitIn(t, wtPath, "add", "feat.txt")
	runGitIn(t, wtPath, "commit", "-m", "add feat")

	writeFile(t, filepath.Join(dir, "tracked.txt"), "staged")
	runGitIn(t, dir, "add", "tracked.txt")

	err := app.Merge("feat-dirty")
	var dirtyErr *RootDirtyError
	if !errors.As(err, &dirtyErr) {
		t.Fatalf("Merge error = %v, want *RootDirtyError for staged change", err)
	}
	if !fileExists(wtPath) {
		t.Fatal("blocked merge removed the completed worktree")
	}
}

// Noodle-managed directories must not self-block merges: a repo that does not
// gitignore .worktrees/ would otherwise report the managed worktree as an
// untracked root change.
func TestMergeIgnoresManagedDirectories(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	if err := app.Create("feat-managed-dirs"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "feat-managed-dirs")
	writeFile(t, filepath.Join(wtPath, "feat.txt"), "feature work")
	runGitIn(t, wtPath, "add", "feat.txt")
	runGitIn(t, wtPath, "commit", "-m", "add feat")

	if err := os.MkdirAll(filepath.Join(dir, ".noodle", "cache"), 0o755); err != nil {
		t.Fatalf("mkdir .noodle: %v", err)
	}
	writeFile(t, filepath.Join(dir, ".noodle", "cache", "state.json"), "{}")

	if err := app.Merge("feat-managed-dirs"); err != nil {
		t.Fatalf("Merge blocked by Noodle-managed directories: %v", err)
	}
}
