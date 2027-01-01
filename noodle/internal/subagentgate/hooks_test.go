package subagentgate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestCommandUsesShellNeutralTokensAndRoundTripsDangerousStatePath(t *testing.T) {
	statePath := `C:\tmp\Bentz Software Factory\$($(whoami))%\session "quoted"\subagent-count.json`
	command := Command(statePath, 7)
	fields := strings.Fields(command)
	if len(fields) != 6 {
		t.Fatalf("command field count = %d, want 6: %q", len(fields), command)
	}
	if fields[0] != "noodle" || fields[1] != "subagent-gate" || fields[2] != "--state64" || fields[4] != "--max" || fields[5] != "7" {
		t.Fatalf("command shape changed: %q", command)
	}
	for _, metachar := range []string{`$`, "`", "%", `"`, `\`, "(", ")"} {
		if strings.Contains(fields[3], metachar) {
			t.Fatalf("encoded state contains shell metacharacter %q: %q", metachar, fields[3])
		}
	}
	hookState, maxSubagents, managed := parseManagedCommand(hookEntry{Type: "command", Command: command, FailClosed: true, Shell: "bash"})
	if !managed || hookState != statePath || maxSubagents != 7 {
		t.Fatalf("round trip = state %q max %d managed %v; want %q, 7, true", hookState, maxSubagents, managed, statePath)
	}
	if isManagedHook(hookEntry{Type: "command", Command: command}) {
		t.Fatal("gate command without fail_closed was classified as managed")
	}
	if isManagedHook(hookEntry{Type: "command", Command: command, FailClosed: true}) {
		t.Fatal("gate command without shell bash was classified as managed")
	}
}

func TestLegacyGeneratedCommandIsManagedForUpgradeCleanup(t *testing.T) {
	statePath := StatePath(t.TempDir())
	legacyCommand := strconv.Quote(`C:\tools\noodle.exe`) + " subagent-gate --state " +
		strconv.Quote(statePath) + " --max 2"
	hookState, maxSubagents, managed := parseManagedCommand(hookEntry{Type: "command", Command: legacyCommand})
	if !managed || hookState != statePath || maxSubagents != 2 {
		t.Fatalf("legacy round trip = state %q max %d managed %v; want %q, 2, true", hookState, maxSubagents, managed, statePath)
	}
}

func TestRemoveDeletesPureManagedHookAndEmptyDevinDir(t *testing.T) {
	project := t.TempDir()
	statePath := StatePath(t.TempDir())
	command := Command(statePath, 2)
	if err := Install(project, command, statePath); err != nil {
		t.Fatalf("Install: %v", err)
	}

	if err := Remove(project, statePath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if err := Remove(project, statePath); err != nil {
		t.Fatalf("repeated Remove: %v", err)
	}
	if _, err := os.Stat(HookPath(project)); !os.IsNotExist(err) {
		t.Fatalf("hooks file still exists after removal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".devin")); !os.IsNotExist(err) {
		t.Fatalf("empty .devin directory still exists after removal: %v", err)
	}
}

func TestRemovePreservesForeignHooksAndOtherSessionGates(t *testing.T) {
	project := t.TempDir()
	devinDir := filepath.Join(project, ".devin")
	if err := os.MkdirAll(devinDir, 0o755); err != nil {
		t.Fatalf("mkdir .devin: %v", err)
	}
	stateOne := StatePath(filepath.Join(t.TempDir(), "one"))
	stateTwo := StatePath(filepath.Join(t.TempDir(), "two"))
	gateOne := Command(stateOne, 1)
	gateTwo := Command(stateTwo, 3)

	hooks := map[string]any{
		"PreToolUse": []hookMatcherGroup{
			{
				Matcher: HookMatcher,
				Hooks: []hookEntry{
					{Type: "command", Command: gateOne, FailClosed: true, Shell: "bash"},
					{Type: "command", Command: gateTwo, FailClosed: true, Shell: "bash"},
					{Type: "command", Command: "./user-before.sh"},
				},
			},
		},
		"PostToolUse": []hookMatcherGroup{
			{Matcher: "exec", Hooks: []hookEntry{{Type: "command", Command: "./user-after.sh"}}},
		},
	}
	writeHooksJSON(t, HookPath(project), hooks)

	if err := Remove(project, stateOne); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	data, err := os.ReadFile(HookPath(project))
	if err != nil {
		t.Fatalf("hooks file with foreign content was deleted: %v", err)
	}
	var parsed struct {
		PreToolUse  []hookMatcherGroup `json:"PreToolUse"`
		PostToolUse []hookMatcherGroup `json:"PostToolUse"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse removed hooks: %v", err)
	}
	commands := make([]string, 0, 4)
	for _, group := range append(parsed.PreToolUse, parsed.PostToolUse...) {
		for _, hook := range group.Hooks {
			commands = append(commands, hook.Command)
		}
	}
	if hookCommandPresent(commands, gateOne) {
		t.Fatalf("state-one gate survived removal: %s", data)
	}
	if !hookCommandPresent(commands, gateTwo) {
		t.Fatalf("state-two gate was removed with state-one gate: %s", data)
	}
	if !hookCommandPresent(commands, "./user-before.sh") || !hookCommandPresent(commands, "./user-after.sh") {
		t.Fatalf("foreign hooks were not preserved: %s", data)
	}
}

func TestInstallAndRemovePreserveUnknownHookFields(t *testing.T) {
	project := t.TempDir()
	devinDir := filepath.Join(project, ".devin")
	if err := os.MkdirAll(devinDir, 0o755); err != nil {
		t.Fatalf("mkdir .devin: %v", err)
	}
	original := []byte(`{"PreToolUse":[{"matcher":"^run_subagent$","timeout":30,"hooks":[{"type":"command","command":"./user.sh","timeout":5}]}],"custom":{"enabled":true}}`)
	if err := os.WriteFile(HookPath(project), original, 0o644); err != nil {
		t.Fatalf("write original hooks: %v", err)
	}

	statePath := StatePath(t.TempDir())
	if err := Install(project, Command(statePath, 2), statePath); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := Remove(project, statePath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	after, err := os.ReadFile(HookPath(project))
	if err != nil {
		t.Fatalf("read hooks after removal: %v", err)
	}
	var want, got map[string]any
	if err := json.Unmarshal(original, &want); err != nil {
		t.Fatalf("parse original: %v", err)
	}
	if err := json.Unmarshal(after, &got); err != nil {
		t.Fatalf("parse after removal: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown fields changed after install/remove:\nwant: %s\ngot:  %s", original, after)
	}
}

func TestFileManagedOnlyRejectsForeignContent(t *testing.T) {
	project := t.TempDir()
	statePath := StatePath(t.TempDir())
	if err := Install(project, Command(statePath, 2), statePath); err != nil {
		t.Fatalf("Install: %v", err)
	}
	data, err := os.ReadFile(HookPath(project))
	if err != nil {
		t.Fatalf("read installed hooks: %v", err)
	}
	managed, err := FileManagedOnly(data)
	if err != nil || !managed {
		t.Fatalf("FileManagedOnly(installed) = %v, %v; want true, nil", managed, err)
	}

	foreign := map[string]any{
		"PreToolUse": []hookMatcherGroup{{
			Matcher: HookMatcher,
			Hooks: []hookEntry{
				{Type: "command", Command: Command(statePath, 2), FailClosed: true, Shell: "bash"},
				{Type: "command", Command: "./user-hook.sh"},
			},
		}},
	}
	encoded, err := json.Marshal(foreign)
	if err != nil {
		t.Fatalf("marshal foreign hooks: %v", err)
	}
	managed, err = FileManagedOnly(encoded)
	if err != nil {
		t.Fatalf("FileManagedOnly(foreign): %v", err)
	}
	if managed {
		t.Fatal("foreign hook incorrectly classified as managed-only")
	}
}

func TestInstallTreatsNullHooksFileAsEmptyConfig(t *testing.T) {
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(HookPath(project)), 0o755); err != nil {
		t.Fatalf("mkdir .devin: %v", err)
	}
	if err := os.WriteFile(HookPath(project), []byte(`null`), 0o644); err != nil {
		t.Fatalf("write null hooks: %v", err)
	}
	statePath := StatePath(t.TempDir())
	command := Command(statePath, 1)
	if err := Install(project, command, statePath); err != nil {
		t.Fatalf("Install over null hooks: %v", err)
	}
	if !hookCommandPresent(installedHookCommands(t, project), command) {
		t.Fatal("managed hook missing after install over null hooks")
	}
}

func TestInstallAndRemoveRejectSymlinkHooksFile(t *testing.T) {
	project := t.TempDir()
	devinDir := filepath.Dir(HookPath(project))
	if err := os.MkdirAll(devinDir, 0o755); err != nil {
		t.Fatalf("mkdir .devin: %v", err)
	}
	target := filepath.Join(devinDir, "user-hooks.json")
	original := []byte(`{"PreToolUse":[]}`)
	if err := os.WriteFile(target, original, 0o644); err != nil {
		t.Fatalf("write symlink target: %v", err)
	}
	if err := os.Symlink(target, HookPath(project)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	statePath := StatePath(t.TempDir())
	if err := Install(project, Command(statePath, 1), statePath); err == nil {
		t.Fatal("Install over a symlink hooks file succeeded")
	}
	if err := Remove(project, statePath); err == nil {
		t.Fatal("Remove over a symlink hooks file succeeded")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read symlink target: %v", err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("symlink target changed: got %q, want %q", got, original)
	}
}

func TestInstallRejectsSymlinkDevinDirectory(t *testing.T) {
	project := t.TempDir()
	targetDir := t.TempDir()
	if err := os.Symlink(targetDir, filepath.Join(project, ".devin")); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	statePath := StatePath(t.TempDir())
	if err := Install(project, Command(statePath, 1), statePath); err == nil {
		t.Fatal("Install through a symlink .devin directory succeeded")
	}
	if _, err := os.Stat(HookPath(project)); !os.IsNotExist(err) {
		t.Fatalf("managed hook was written through the symlink: %v", err)
	}
}

func TestInstallPreservesOtherSessionGateEntries(t *testing.T) {
	project := t.TempDir()
	stateOne := StatePath(filepath.Join(t.TempDir(), "one"))
	stateTwo := StatePath(filepath.Join(t.TempDir(), "two"))
	commandOne := Command(stateOne, 1)
	commandTwo := Command(stateTwo, 2)

	if err := Install(project, commandOne, stateOne); err != nil {
		t.Fatalf("install one: %v", err)
	}
	if err := Install(project, commandTwo, stateTwo); err != nil {
		t.Fatalf("install two: %v", err)
	}
	commands := installedHookCommands(t, project)
	if !hookCommandPresent(commands, commandOne) || !hookCommandPresent(commands, commandTwo) {
		t.Fatalf("installs did not preserve both session gates: %v", commands)
	}

	if err := Install(project, Command(stateOne, 3), stateOne); err != nil {
		t.Fatalf("reinstall one: %v", err)
	}
	commands = installedHookCommands(t, project)
	if hookCommandPresent(commands, commandOne) {
		t.Fatalf("stale state-one command survived reinstall: %v", commands)
	}
	if !hookCommandPresent(commands, Command(stateOne, 3)) || !hookCommandPresent(commands, commandTwo) {
		t.Fatalf("reinstall did not replace only state one: %v", commands)
	}
}

func TestInstallReplacesDeadSessionGateButPreservesLiveSessionGate(t *testing.T) {
	project := t.TempDir()
	deadSessionDir := t.TempDir()
	deadState := StatePath(deadSessionDir)
	if err := os.WriteFile(filepath.Join(deadSessionDir, "process.json"), []byte(`{"pid":999999}`), 0o644); err != nil {
		t.Fatalf("write dead process metadata: %v", err)
	}
	liveSessionDir := t.TempDir()
	liveState := StatePath(liveSessionDir)
	liveProcess := []byte(`{"pid":` + strconv.Itoa(os.Getpid()) + `}`)
	if err := os.WriteFile(filepath.Join(liveSessionDir, "process.json"), liveProcess, 0o644); err != nil {
		t.Fatalf("write live process metadata: %v", err)
	}

	deadCommand := Command(deadState, 1)
	liveCommand := Command(liveState, 1)
	if err := Install(project, deadCommand, deadState); err != nil {
		t.Fatalf("install dead-session gate: %v", err)
	}
	if err := Install(project, liveCommand, liveState); err != nil {
		t.Fatalf("install live-session gate: %v", err)
	}
	commands := installedHookCommands(t, project)
	if hookCommandPresent(commands, deadCommand) {
		t.Fatalf("dead-session gate survived install: %v", commands)
	}
	if !hookCommandPresent(commands, liveCommand) {
		t.Fatalf("live-session gate missing after install: %v", commands)
	}
}

func TestConcurrentInstallsSerialize(t *testing.T) {
	project := t.TempDir()
	const sessions = 6
	commands := make([]string, 0, sessions)
	statePaths := make([]string, 0, sessions)
	for i := 0; i < sessions; i++ {
		statePath := StatePath(filepath.Join(t.TempDir(), "session"))
		statePaths = append(statePaths, statePath)
		commands = append(commands, Command(statePath, i+1))
	}

	var wg sync.WaitGroup
	errs := make(chan error, sessions)
	for i := 0; i < sessions; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs <- Install(project, commands[index], statePaths[index])
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent install: %v", err)
		}
	}
	installed := installedHookCommands(t, project)
	for _, command := range commands {
		if !hookCommandPresent(installed, command) {
			t.Fatalf("concurrent install lost %q; got %v", command, installed)
		}
	}
}

func TestGateTokensInsideForeignCommandAreNotManaged(t *testing.T) {
	statePath := StatePath(t.TempDir())
	foreignCommand := `echo "` + Command(statePath, 1) + `"`
	hooks := map[string]any{
		"PreToolUse": []hookMatcherGroup{{
			Matcher: HookMatcher,
			Hooks: []hookEntry{
				{Type: "command", Command: foreignCommand},
				{Type: "command", Command: Command(statePath, 1), FailClosed: true, Shell: "bash"},
			},
		}},
	}
	encoded, err := json.Marshal(hooks)
	if err != nil {
		t.Fatalf("marshal hooks: %v", err)
	}
	managed, err := FileManagedOnly(encoded)
	if err != nil {
		t.Fatalf("FileManagedOnly: %v", err)
	}
	if managed {
		t.Fatal("foreign command containing gate tokens was classified as managed")
	}
}

func TestHookFileMatchesBaseAfterRemovingManaged(t *testing.T) {
	statePath := StatePath(t.TempDir())
	base := []byte(`{"PostToolUse":[{"matcher":"exec","hooks":[{"type":"command","command":"./audit.sh"}]}]}`)
	working := map[string]any{
		"PreToolUse": []hookMatcherGroup{{
			Matcher: HookMatcher,
			Hooks:   []hookEntry{{Type: "command", Command: Command(statePath, 2), FailClosed: true, Shell: "bash"}},
		}},
		"PostToolUse": []hookMatcherGroup{{
			Matcher: "exec",
			Hooks:   []hookEntry{{Type: "command", Command: "./audit.sh"}},
		}},
	}
	workingJSON, err := json.Marshal(working)
	if err != nil {
		t.Fatalf("marshal working hooks: %v", err)
	}
	matches, err := HookFileMatchesBaseAfterRemovingManaged(workingJSON, base)
	if err != nil || !matches {
		t.Fatalf("managed-only addition = %v, %v; want true, nil", matches, err)
	}

	baseEmpty := []byte(`{}`)
	pureManaged := map[string]any{
		"PreToolUse": []hookMatcherGroup{{
			Matcher: HookMatcher,
			Hooks:   []hookEntry{{Type: "command", Command: Command(statePath, 2), FailClosed: true, Shell: "bash"}},
		}},
	}
	pureManagedJSON, err := json.Marshal(pureManaged)
	if err != nil {
		t.Fatalf("marshal pure managed hooks: %v", err)
	}
	matches, err = HookFileMatchesBaseAfterRemovingManaged(pureManagedJSON, baseEmpty)
	if err != nil || !matches {
		t.Fatalf("managed addition over empty base = %v, %v; want true, nil", matches, err)
	}
}

func TestHookFileRejectsForeignDifferenceAndMalformedJSON(t *testing.T) {
	statePath := StatePath(t.TempDir())
	base := []byte(`{"PostToolUse":[{"matcher":"exec","hooks":[{"type":"command","command":"./audit.sh"}]}]}`)
	working := map[string]any{
		"PreToolUse": []hookMatcherGroup{{
			Matcher: HookMatcher,
			Hooks:   []hookEntry{{Type: "command", Command: Command(statePath, 2), FailClosed: true, Shell: "bash"}},
		}},
		"PostToolUse": []hookMatcherGroup{{
			Matcher: "exec",
			Hooks:   []hookEntry{{Type: "command", Command: "./changed.sh"}},
		}},
	}
	workingJSON, err := json.Marshal(working)
	if err != nil {
		t.Fatalf("marshal working hooks: %v", err)
	}
	matches, err := HookFileMatchesBaseAfterRemovingManaged(workingJSON, base)
	if err != nil {
		t.Fatalf("foreign difference returned error: %v", err)
	}
	if matches {
		t.Fatal("foreign hook change incorrectly ignored")
	}

	if matches, err := HookFileMatchesBaseAfterRemovingManaged([]byte(`{"PreToolUse":`), base); err == nil || matches {
		t.Fatalf("malformed JSON = %v, %v; want false with error", matches, err)
	}
}

func TestDirContainsOnlyManagedHookRejectsExtraFiles(t *testing.T) {
	project := t.TempDir()
	statePath := StatePath(t.TempDir())
	command := Command(statePath, 2)
	if err := Install(project, command, statePath); err != nil {
		t.Fatalf("Install: %v", err)
	}
	devinDir := filepath.Join(project, ".devin")
	managed, err := DirContainsOnlyManagedHook(devinDir)
	if err != nil || !managed {
		t.Fatalf("DirContainsOnlyManagedHook(installed) = %v, %v; want true, nil", managed, err)
	}
	if err := os.WriteFile(filepath.Join(devinDir, "hooks.v1.json.tmp.123"), []byte(`partial`), 0o644); err != nil {
		t.Fatalf("write interrupted temp file: %v", err)
	}
	managed, err = DirContainsOnlyManagedHook(devinDir)
	if err != nil || managed {
		t.Fatalf("DirContainsOnlyManagedHook(foreign temp residue) = %v, %v; want false, nil", managed, err)
	}
	if err := Install(project, command, statePath); err != nil {
		t.Fatalf("install with foreign temp file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(devinDir, "hooks.v1.json.tmp.123")); err != nil {
		t.Fatalf("install removed foreign temp file: %v", err)
	}
	if err := os.Remove(filepath.Join(devinDir, "hooks.v1.json.tmp.123")); err != nil {
		t.Fatalf("remove foreign temp fixture: %v", err)
	}
	data, err := os.ReadFile(HookPath(project))
	if err != nil {
		t.Fatalf("read managed hooks: %v", err)
	}
	if err := os.WriteFile(filepath.Join(devinDir, "hooks.v1.json.tmp.generated"), data, 0o644); err != nil {
		t.Fatalf("write generated temp file: %v", err)
	}
	managed, err = DirContainsOnlyManagedHook(devinDir)
	if err != nil || !managed {
		t.Fatalf("DirContainsOnlyManagedHook(managed temp residue) = %v, %v; want true, nil", managed, err)
	}
	if err := Remove(project, statePath); err != nil {
		t.Fatalf("remove gate and generated temp residue: %v", err)
	}
	if _, err := os.Stat(filepath.Join(devinDir, "hooks.v1.json.tmp.generated")); !os.IsNotExist(err) {
		t.Fatalf("generated temp residue remains after removal: %v", err)
	}
	if err := os.MkdirAll(devinDir, 0o755); err != nil {
		t.Fatalf("recreate .devin for foreign config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(devinDir, "config.local.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatalf("write extra config: %v", err)
	}
	managed, err = DirContainsOnlyManagedHook(devinDir)
	if err != nil {
		t.Fatalf("DirContainsOnlyManagedHook(extra): %v", err)
	}
	if managed {
		t.Fatal(".devin with user config incorrectly classified as managed-only")
	}
}

func writeHooksJSON(t *testing.T, path string, value map[string]any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal hooks: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write hooks: %v", err)
	}
}

func installedHookCommands(t *testing.T, project string) []string {
	t.Helper()
	data, err := os.ReadFile(HookPath(project))
	if err != nil {
		t.Fatalf("read installed hooks: %v", err)
	}
	var parsed struct {
		PreToolUse []hookMatcherGroup `json:"PreToolUse"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse installed hooks: %v", err)
	}
	commands := make([]string, 0, len(parsed.PreToolUse))
	for _, group := range parsed.PreToolUse {
		for _, hook := range group.Hooks {
			commands = append(commands, hook.Command)
		}
	}
	return commands
}

func hookCommandPresent(commands []string, want string) bool {
	for _, command := range commands {
		if command == want {
			return true
		}
	}
	return false
}
