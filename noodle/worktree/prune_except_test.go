package worktree

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPruneExceptProtectsNamedWorktrees(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	// Both worktrees are prune-safe: no commits ahead of the base branch.
	if err := app.Create("protected-safe"); err != nil {
		t.Fatalf("Create protected-safe: %v", err)
	}
	if err := app.Create("stale-safe"); err != nil {
		t.Fatalf("Create stale-safe: %v", err)
	}
	protectedPath := WorktreePath(dir, "protected-safe")
	stalePath := WorktreePath(dir, "stale-safe")

	if err := app.PruneExcept(map[string]bool{"protected-safe": true}); err != nil {
		t.Fatalf("PruneExcept failed: %v", err)
	}

	if !fileExists(protectedPath) {
		t.Fatal("protected worktree must survive PruneExcept")
	}
	if fileExists(stalePath) {
		t.Fatal("unprotected safe worktree should be removed")
	}
}

func TestPruneExceptSkipsNonNoodleSources(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	// A worktree outside .worktrees/ is not Noodle-managed. It has no
	// unique commits, so plain Prune would remove it; PruneExcept must not.
	external := filepath.Join(t.TempDir(), "external-wt")
	runGitIn(t, dir, "worktree", "add", "-b", "external-branch", external)

	if err := app.PruneExcept(nil); err != nil {
		t.Fatalf("PruneExcept failed: %v", err)
	}
	if !fileExists(external) {
		t.Fatal("PruneExcept must not touch worktrees outside .worktrees/")
	}

	runGitIn(t, dir, "worktree", "remove", external)
}

func TestPruneExceptKeepsUnmergedAndDirty(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	if err := app.Create("unmerged-work"); err != nil {
		t.Fatalf("Create unmerged-work: %v", err)
	}
	unmergedPath := WorktreePath(dir, "unmerged-work")
	writeFile(t, filepath.Join(unmergedPath, "work.txt"), "unique work")
	runGitIn(t, unmergedPath, "add", "work.txt")
	runGitIn(t, unmergedPath, "commit", "-m", "unmerged work")

	if err := app.Create("dirty-eq"); err != nil {
		t.Fatalf("Create dirty-eq: %v", err)
	}
	dirtyPath := WorktreePath(dir, "dirty-eq")
	writeFile(t, filepath.Join(dirtyPath, "dirty.txt"), "uncommitted")

	if err := app.PruneExcept(nil); err != nil {
		t.Fatalf("PruneExcept failed: %v", err)
	}
	if !fileExists(unmergedPath) {
		t.Fatal("worktree with unique commits must be kept")
	}
	if !fileExists(dirtyPath) {
		t.Fatal("dirty worktree must be kept")
	}
}

func TestMergeRefusesDirtyRootCheckout(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}

	if err := app.Create("guard-check"); err != nil {
		t.Fatalf("Create guard-check: %v", err)
	}
	wtPath := WorktreePath(dir, "guard-check")
	writeFile(t, filepath.Join(wtPath, "feature.txt"), "feature work")
	runGitIn(t, wtPath, "add", "feature.txt")
	runGitIn(t, wtPath, "commit", "-m", "feature work")

	// Dirty a tracked file in the root checkout. The merge guard must
	// refuse before touching the worktree or the integration branch.
	writeFile(t, filepath.Join(dir, "README.md"), "uncommitted root change")

	err := app.Merge("guard-check")
	if err == nil {
		t.Fatal("expected dirty-root merge guard to refuse the merge")
	}
	if !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("expected uncommitted-changes guard error, got: %v", err)
	}
	if !fileExists(wtPath) {
		t.Fatal("guarded merge must leave the worktree in place")
	}
	if got := gitOutputIn(t, dir, "status", "--porcelain"); got == "" {
		t.Fatal("guarded merge must not touch the dirty root checkout")
	}
	if branches := gitOutputIn(t, dir, "branch", "--list", "guard-check"); strings.TrimSpace(branches) == "" {
		t.Fatal("guarded merge must not delete the worktree branch")
	}
}
