package dispatcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposePromptsDevinInlinesSystemPrompt(t *testing.T) {
	systemPrompt, finalPrompt := composePrompts("devin", "do the task", "session preamble", "skill instructions")
	if systemPrompt != "" {
		t.Fatalf("systemPrompt = %q, want empty", systemPrompt)
	}
	for _, part := range []string{"do the task", "session preamble", "skill instructions"} {
		if !strings.Contains(finalPrompt, part) {
			t.Fatalf("finalPrompt missing %q: %q", part, finalPrompt)
		}
	}
}

func TestComposePromptsDevinWithoutSkillInstructionsKeepsPrompt(t *testing.T) {
	_, finalPrompt := composePrompts("devin", "do the task", "", "")
	if finalPrompt != "do the task" {
		t.Fatalf("finalPrompt = %q, want original prompt", finalPrompt)
	}
}

func TestBuildDispatchEnvScrubsACPBackend(t *testing.T) {
	t.Setenv("ACP_BACKEND", "windsurf")
	t.Setenv("NOODLE_TEST_KEEP", "yes")
	req := DispatchRequest{WorktreePath: t.TempDir(), Provider: "devin", Model: "swe-2-1"}
	env := buildDispatchEnv(req, "")
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "ACP_BACKEND=") {
		t.Fatal("buildDispatchEnv leaked ACP_BACKEND")
	}
	if !strings.Contains(joined, "NOODLE_TEST_KEEP=yes") {
		t.Fatal("buildDispatchEnv dropped unrelated environment")
	}
}

func TestDevinBaseArgsLocalACP(t *testing.T) {
	args := devinBaseArgs(DispatchRequest{Model: "swe-2-1"}, false)
	want := []string{"acp", "--process-model", "in-process", "--model", "swe-2-1"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
}

func TestDevinBaseArgsCloudOmitsLocalOnlyFlags(t *testing.T) {
	args := devinBaseArgs(DispatchRequest{Model: "swe-2-1"}, true)
	want := []string{"acp", "--cloud"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
}

func TestBuildDispatchEnvPrependsNoodleBinDirectory(t *testing.T) {
	binDir := t.TempDir()
	noodleBin := filepath.Join(binDir, "noodle")
	t.Setenv("PATH", "existing-bin")
	req := DispatchRequest{WorktreePath: t.TempDir(), Provider: "devin", Model: "swe-2-1"}

	env := buildDispatchEnv(req, noodleBin)
	var pathValue string
	pathEntries := 0
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(key, "PATH") {
			pathEntries++
			pathValue = value
		}
	}
	if pathEntries != 1 {
		t.Fatalf("PATH entries = %d, want 1", pathEntries)
	}
	parts := strings.Split(pathValue, string(os.PathListSeparator))
	if len(parts) == 0 || parts[0] != binDir {
		t.Fatalf("PATH first entry = %q, want %q (PATH=%q)", parts[0], binDir, pathValue)
	}
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "NOODLE_BIN="+noodleBin) {
		t.Fatal("buildDispatchEnv did not expose NOODLE_BIN")
	}
}
