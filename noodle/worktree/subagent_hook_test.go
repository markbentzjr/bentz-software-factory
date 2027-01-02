package worktree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/poteto/noodle/internal/subagentgate"
)

func TestMergeIgnoresManagedSubagentHookInRoot(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("feat-with-root-gate"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "feat-with-root-gate")
	writeFile(t, filepath.Join(wtPath, "feat.txt"), "feature work")
	runGitIn(t, wtPath, "add", "feat.txt")
	runGitIn(t, wtPath, "commit", "-m", "add feat")

	installTestSubagentGate(t, dir)
	if err := app.Merge("feat-with-root-gate"); err != nil {
		t.Fatalf("Merge with managed root hook failed: %v", err)
	}
	if !fileExists(filepath.Join(dir, "feat.txt")) {
		t.Fatal("merged file not found on main")
	}
}

func TestMergeDropsStaleManagedHookInTrackedWorktreeFile(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, ".devin"), 0o755); err != nil {
		t.Fatalf("mkdir root .devin: %v", err)
	}
	writeFile(t, filepath.Join(dir, ".devin", "hooks.v1.json"), "{}\n")
	runGitIn(t, dir, "add", ".devin/hooks.v1.json")
	runGitIn(t, dir, "commit", "-m", "track empty hooks file")

	app := &App{Root: dir, Quiet: true}
	if err := app.Create("feat-stale-tracked-gate"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "feat-stale-tracked-gate")
	writeFile(t, filepath.Join(wtPath, "feat.txt"), "feature work")
	runGitIn(t, wtPath, "add", "feat.txt")
	runGitIn(t, wtPath, "commit", "-m", "add feat")
	statePath := installTestSubagentGate(t, wtPath)
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		t.Fatalf("mkdir stale session dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(statePath), "process.json"), []byte(`{"pid":999999}`), 0o644); err != nil {
		t.Fatalf("write stale process metadata: %v", err)
	}

	if err := app.Merge("feat-stale-tracked-gate"); err != nil {
		t.Fatalf("Merge with stale managed hook failed: %v", err)
	}
	if !fileExists(filepath.Join(dir, "feat.txt")) {
		t.Fatal("merged file not found on main")
	}
}

func TestPruneRemovesWorktreeWithOnlyManagedSubagentHook(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("hook-only"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "hook-only")
	installTestSubagentGate(t, wtPath)
	hooks, err := os.ReadFile(subagentgate.HookPath(wtPath))
	if err != nil {
		t.Fatalf("read managed hooks: %v", err)
	}
	if err := os.WriteFile(subagentgate.HookPath(wtPath)+".tmp.recovery", hooks, 0o644); err != nil {
		t.Fatalf("write generated atomic temp file: %v", err)
	}

	if err := app.Prune(); err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if fileExists(wtPath) {
		t.Fatal("worktree containing only a managed hook should be pruned")
	}
}

func TestPruneSkipsWorktreeWithForeignDevinContent(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("hook-plus-user-config"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "hook-plus-user-config")
	installTestSubagentGate(t, wtPath)
	writeFile(t, filepath.Join(wtPath, ".devin", "config.local.json"), "{}\n")

	if err := app.Prune(); err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if !fileExists(wtPath) {
		t.Fatal("worktree with user-owned .devin config was pruned")
	}
}

func TestPruneSkipsWorktreeWithUnrecognizedHooksTempFile(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("hook-plus-foreign-temp"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "hook-plus-foreign-temp")
	installTestSubagentGate(t, wtPath)
	writeFile(t, filepath.Join(wtPath, ".devin", "hooks.v1.json.tmp.user"), "user backup")

	if err := app.Prune(); err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if !fileExists(wtPath) {
		t.Fatal("worktree with user-owned hook temp file was pruned")
	}
}

func TestPruneIgnoresManagedHookInTrackedHooksFile(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir := setupTestRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, ".devin"), 0o755); err != nil {
		t.Fatalf("mkdir root .devin: %v", err)
	}
	writeFile(t, filepath.Join(dir, ".devin", "hooks.v1.json"), "{}\n")
	runGitIn(t, dir, "add", ".devin/hooks.v1.json")
	runGitIn(t, dir, "commit", "-m", "track empty hooks file")

	app := &App{Root: dir, Quiet: true}
	if err := app.Create("tracked-hook-only"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wtPath := WorktreePath(dir, "tracked-hook-only")
	installTestSubagentGate(t, wtPath)

	if err := app.Prune(); err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if fileExists(wtPath) {
		t.Fatal("worktree with only a managed tracked-file hook change should be pruned")
	}
}

func installTestSubagentGate(t *testing.T, projectPath string) string {
	t.Helper()
	statePath := subagentgate.StatePath(filepath.Join(t.TempDir(), "session"))
	command := subagentgate.Command(statePath, 1)
	if err := subagentgate.Install(projectPath, command, statePath); err != nil {
		t.Fatalf("install test subagent gate: %v", err)
	}
	return statePath
}
