package dispatcher

import (
	"os"
	"path/filepath"
	"runtime"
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
	env := buildDispatchEnv(req)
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

func TestExecutableInDirFindsWindowsCommandShim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows command shim resolution")
	}
	dir := t.TempDir()
	shim := filepath.Join(dir, "devin.cmd")
	if err := os.WriteFile(shim, []byte("@echo off"), 0o644); err != nil {
		t.Fatalf("write shim: %v", err)
	}
	if got := executableInDir(dir, "devin"); got != shim {
		t.Fatalf("executableInDir = %q, want %q", got, shim)
	}
}

func TestBuildCmdRejectsCustomRuntimeTemplateForDevin(t *testing.T) {
	d := &ProcessDispatcher{runtimeDefault: "echo {prompt}"}
	_, err := d.buildCmd(DispatchRequest{Provider: "devin", Name: "session-1"}, "")
	if err == nil {
		t.Fatal("expected custom runtime template rejection for devin")
	}
	if !strings.Contains(err.Error(), "incompatible") {
		t.Fatalf("error = %v", err)
	}
}
