package dispatcher

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/markbentzjr/noodle/event"
	"github.com/markbentzjr/noodle/internal/filex"
	"github.com/markbentzjr/noodle/internal/stringx"
	"github.com/markbentzjr/noodle/skill"
	wt "github.com/markbentzjr/noodle/worktree"
)

// ProcessDispatcherConfig configures a process dispatcher.
type ProcessDispatcherConfig struct {
	ProjectDir      string
	RuntimeDir      string
	NoodleBin       string
	SkillResolver   skill.Resolver
	ProviderConfigs ProviderConfigs
	RuntimeDefault  string // command template from config, empty = built-in
	RuntimeKind     string // runtime kind this dispatcher instance services
	Sink            SessionEventSink
}

// ProcessDispatcher dispatches provider sessions as direct child processes
// with bidirectional pipes. Replaces the tmux-based dispatcher.
type ProcessDispatcher struct {
	projectDir      string
	runtimeDir      string
	noodleBin       string
	skillResolver   skill.Resolver
	providerConfigs ProviderConfigs
	runtimeDefault  string
	runtimeKind     string
	sink            SessionEventSink
}

func NewProcessDispatcher(config ProcessDispatcherConfig) *ProcessDispatcher {
	return &ProcessDispatcher{
		projectDir:      strings.TrimSpace(config.ProjectDir),
		runtimeDir:      strings.TrimSpace(config.RuntimeDir),
		noodleBin:       strings.TrimSpace(config.NoodleBin),
		skillResolver:   config.SkillResolver,
		providerConfigs: config.ProviderConfigs,
		runtimeDefault:  strings.TrimSpace(config.RuntimeDefault),
		runtimeKind:     NormalizeRuntime(config.RuntimeKind),
		sink:            config.Sink,
	}
}

func (d *ProcessDispatcher) Dispatch(ctx context.Context, req DispatchRequest) (Session, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	reqRuntime := strings.TrimSpace(req.Runtime)
	if reqRuntime == "" {
		reqRuntime = d.runtimeKind
	} else {
		reqRuntime = NormalizeRuntime(reqRuntime)
	}
	if reqRuntime != d.runtimeKind {
		return nil, fmt.Errorf("runtime %q not configured", reqRuntime)
	}
	req.Runtime = reqRuntime

	worktree, err := d.resolveWorktreeForDispatch(req)
	if err != nil {
		return nil, err
	}
	req.WorktreePath = worktree

	if d.runtimeDir == "" {
		return nil, fmt.Errorf("runtime directory not set")
	}

	sessionID, err := generateSessionID(req.Name)
	if err != nil {
		return nil, fmt.Errorf("generate session ID: %w", err)
	}

	sessionDir, promptPath, stampedPath, canonicalPath, stderrPath := sessionPaths(d.runtimeDir, sessionID)
	eventWriter, skillBundle, systemPrompt, composedPrompt, err := d.prepareSessionDir(sessionID, sessionDir, promptPath, req)
	if err != nil {
		return nil, err
	}

	if stringx.Normalize(req.Provider) == "devin" {
		startup, err := d.startDevinSession(ctx, req, composedPrompt, sessionID, sessionDir, stderrPath)
		if err != nil {
			return nil, err
		}
		session := newDevinSession(devinSessionConfig{
			id:            sessionID,
			process:       startup.process,
			conn:          startup.conn,
			controller:    startup.controller,
			stream:        startup.stream,
			eventWriter:   eventWriter,
			canonicalPath: canonicalPath,
			stampedPath:   stampedPath,
			prompt:        req.Prompt,
			warnings:      append(skillBundle.Warnings, startup.warnings...),
			terminal:      startup.terminal,
			sink:          d.sink,
		})
		startup.auditor.attach(session)
		session.start(ctx)
		return session, nil
	}

	controller, process, err := d.startSessionProcess(ctx, req, systemPrompt, composedPrompt, sessionID, sessionDir, stderrPath)
	if err != nil {
		return nil, err
	}

	session := newProcessSession(processSessionConfig{
		id:            sessionID,
		process:       process,
		eventWriter:   eventWriter,
		canonicalPath: canonicalPath,
		stampedPath:   stampedPath,
		prompt:        req.Prompt,
		warnings:      skillBundle.Warnings,
		controller:    controller,
		sink:          d.sink,
	})
	session.start(ctx)
	return session, nil
}

// resolveWorktreeForDispatch validates or resolves the worktree path for a
// dispatch request. Primary checkout is allowed when explicitly opted in;
// otherwise we require a linked worktree.
func (d *ProcessDispatcher) resolveWorktreeForDispatch(req DispatchRequest) (string, error) {
	if req.AllowPrimaryCheckout {
		path := strings.TrimSpace(req.WorktreePath)
		if path == "" {
			path = d.projectDir
		}
		if strings.TrimSpace(path) == "" {
			return "", fmt.Errorf("project directory not set")
		}
		return path, nil
	}
	validWorktree, err := wt.ValidateLinkedCheckout(req.WorktreePath)
	if err != nil {
		return "", fmt.Errorf("worktree enforcement: %w", err)
	}
	return validWorktree, nil
}

// prepareSessionDir creates the session directory, resolves skills, composes
// prompts, and writes prompt files. Returns all artifacts needed for process
// startup.
func (d *ProcessDispatcher) prepareSessionDir(
	sessionID, sessionDir, promptPath string, req DispatchRequest,
) (*event.EventWriter, loadedSkill, string, string, error) {
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		return nil, loadedSkill{}, "", "", fmt.Errorf("create session directory: %w", err)
	}
	eventWriter, err := event.NewEventWriter(d.runtimeDir, sessionID)
	if err != nil {
		return nil, loadedSkill{}, "", "", fmt.Errorf("create event writer: %w", err)
	}

	skillBundle, err := resolveSkillBundle(d.skillResolver, req)
	if err != nil {
		return nil, loadedSkill{}, "", "", err
	}

	preamble := buildSessionPreamble()
	systemPrompt, composedPrompt := composePrompts(req.Provider, req.Prompt, preamble, skillBundle.SystemPrompt)

	if _, err := writePromptFiles(sessionDir, promptPath, req.Prompt, composedPrompt); err != nil {
		return nil, loadedSkill{}, "", "", err
	}
	return eventWriter, skillBundle, systemPrompt, composedPrompt, nil
}

// startSessionProcess builds the command, starts the child process, configures
// the controller for stdin steering, drains stderr, and writes metadata.
func (d *ProcessDispatcher) startSessionProcess(
	ctx context.Context, req DispatchRequest,
	systemPrompt, composedPrompt, sessionID, sessionDir, stderrPath string,
) (*claudeController, *ProcessHandle, error) {
	cmd, err := d.buildCmd(req, systemPrompt)
	if err != nil {
		return nil, nil, fmt.Errorf("build command: %w", err)
	}
	cmd.Dir = req.WorktreePath
	cmd.Env = append(buildDispatchEnv(req), "NOODLE_SESSION_ID="+sessionID)

	process, err := StartProcess(cmd)
	if err != nil {
		return nil, nil, fmt.Errorf("start process: %w", err)
	}

	controller, err := d.configureStdin(ctx, process, req.Provider, composedPrompt)
	if err != nil {
		_ = process.ForceKill()
		return nil, nil, err
	}

	go drainToFile(process.Stderr(), stderrPath)

	if err := WriteProcessMetadata(sessionDir, sessionID, process.PID(), nowUTC()); err != nil {
		_ = process.ForceKill()
		return nil, nil, fmt.Errorf("write process metadata: %w", err)
	}
	if err := writeDispatchMetadata(d.runtimeDir, sessionID, req, nowUTC()); err != nil {
		_ = process.ForceKill()
		return nil, nil, fmt.Errorf("write spawn metadata: %w", err)
	}
	return controller, process, nil
}

// configureStdin sets up stdin handling for the started process. For Claude,
// creates a controller that owns stdin for live steering and sends the prompt
// as the first stream-json user message. For other providers (codex), writes
// the prompt to stdin and closes it.
func (d *ProcessDispatcher) configureStdin(
	ctx context.Context, process *ProcessHandle, provider, composedPrompt string,
) (*claudeController, error) {
	if stringx.Normalize(provider) == "codex" {
		go func() {
			_, _ = io.WriteString(process.Stdin(), composedPrompt)
			_ = process.Stdin().Close()
		}()
		return nil, nil
	}
	controller := newClaudeController(process.Stdin())
	if err := controller.SendMessage(ctx, composedPrompt); err != nil {
		return nil, fmt.Errorf("send initial prompt: %w", err)
	}
	return controller, nil
}

// buildCmd constructs an exec.Cmd for the provider. The stamp processor runs
// in-process via processSession.processStream, so no shell pipeline is needed.
func (d *ProcessDispatcher) buildCmd(req DispatchRequest, systemPrompt string) (*exec.Cmd, error) {
	provider := stringx.Normalize(req.Provider)
	runtimeCmd := strings.TrimSpace(d.runtimeDefault)
	if runtimeCmd != "" {
		if provider == "devin" {
			return nil, fmt.Errorf("custom runtime command templates are incompatible with the devin ACP provider")
		}
		return d.buildCustomRuntimeCmd(req, runtimeCmd)
	}

	binary := d.resolveAgentBinary(provider)
	extraArgs := d.resolveExtraArgs(provider)

	switch provider {
	case "codex":
		args := codexBaseArgs(req)
		args = append(args, extraArgs...)
		return exec.Command(binary, args...), nil

	case "devin":
		args := devinBaseArgs(req, false)
		args = append(args, extraArgs...)
		return exec.Command(binary, args...), nil

	default: // claude
		args := claudeBaseArgs(req, systemPrompt)
		// Replace -p (pipe mode) with --input-format stream-json for
		// bidirectional streaming. The prompt is sent as a user message
		// through the claudeController rather than piped to stdin.
		args = replaceFlag(args, "-p", "--input-format", "stream-json")
		args = append(args, extraArgs...)
		return exec.Command(binary, args...), nil
	}
}

// buildCustomRuntimeCmd handles user-provided runtime command templates.
func (d *ProcessDispatcher) buildCustomRuntimeCmd(req DispatchRequest, runtimeCmd string) (*exec.Cmd, error) {
	vars := map[string]string{
		"repo":   req.WorktreePath,
		"prompt": filepath.Join(d.runtimeDir, "sessions", req.Name, "input.txt"),
		"skill":  req.Skill,
		"brief":  filepath.Join(d.runtimeDir, "mise.json"),
	}
	resolved := resolveTemplateVars(runtimeCmd, vars)
	return exec.Command("sh", "-c", resolved), nil
}

func (d *ProcessDispatcher) resolveAgentBinary(provider string) string {
	switch stringx.Normalize(provider) {
	case "codex":
		if path := strings.TrimSpace(d.providerConfigs.Codex.Path); path != "" {
			if candidate := executableInDir(filex.ExpandHome(path), "codex"); candidate != "" {
				return candidate
			}
		}
		return "codex"
	case "devin":
		if path := strings.TrimSpace(d.providerConfigs.Devin.Path); path != "" {
			if candidate := executableInDir(filex.ExpandHome(path), "devin"); candidate != "" {
				return candidate
			}
		}
		return "devin"
	default:
		if path := strings.TrimSpace(d.providerConfigs.Claude.Path); path != "" {
			if candidate := executableInDir(filex.ExpandHome(path), "claude"); candidate != "" {
				return candidate
			}
		}
		return "claude"
	}
}

func executableInDir(dir, name string) string {
	candidates := []string{
		filepath.Join(dir, name),
		filepath.Join(dir, name+".exe"),
	}
	if runtime.GOOS == "windows" {
		candidates = append(candidates,
			filepath.Join(dir, name+".cmd"),
			filepath.Join(dir, name+".bat"),
		)
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func (d *ProcessDispatcher) resolveExtraArgs(provider string) []string {
	switch stringx.Normalize(provider) {
	case "codex":
		return d.providerConfigs.Codex.Args
	case "devin":
		return d.providerConfigs.Devin.Args
	default:
		return d.providerConfigs.Claude.Args
	}
}

// drainToFile reads from r and writes to the named file.
func drainToFile(r io.ReadCloser, path string) {
	if r == nil || strings.TrimSpace(path) == "" {
		return
	}
	defer r.Close()
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = io.Copy(f, r)
}

// replaceFlag removes old from args and appends the replacement key-value pair.
func replaceFlag(args []string, old string, newKey, newVal string) []string {
	out := make([]string, 0, len(args)+1)
	for _, a := range args {
		if a != old {
			out = append(out, a)
		}
	}
	return append(out, newKey, newVal)
}

var _ Dispatcher = (*ProcessDispatcher)(nil)
