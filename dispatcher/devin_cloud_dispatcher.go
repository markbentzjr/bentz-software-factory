package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/markbentzjr/noodle/devinapi"
	"github.com/markbentzjr/noodle/event"
	"github.com/markbentzjr/noodle/internal/stringx"
	"github.com/markbentzjr/noodle/skill"
	wt "github.com/markbentzjr/noodle/worktree"
)

const defaultDevinCloudPollInterval = 5 * time.Second

// devinCloudAPI is the subset of the Devin Cloud REST API used by the cloud
// dispatcher and its sessions.
type devinCloudAPI interface {
	CreateSession(ctx context.Context, request devinapi.CreateSessionRequest) (*devinapi.Session, error)
	GetSession(ctx context.Context, sessionID string) (*devinapi.Session, error)
	ListMessages(ctx context.Context, sessionID string, params devinapi.ListMessagesParams) (*devinapi.MessagePage, error)
	SendMessage(ctx context.Context, sessionID string, request devinapi.SendMessageRequest) (*devinapi.Session, error)
	TerminateSession(ctx context.Context, sessionID string, archive bool) (*devinapi.Session, error)
}

// DevinCloudDispatcherConfig configures the REST-backed Devin Cloud dispatcher.
type DevinCloudDispatcherConfig struct {
	ProjectDir    string
	RuntimeDir    string
	SkillResolver skill.Resolver
	API           devinCloudAPI
	OrgID         string
	Repository    string
	Platform      string
	DevinVersion  string
	MaxACULimit   int
	PollInterval  time.Duration
	Sink          SessionEventSink
}

// DevinCloudDispatcher dispatches sessions to Devin Cloud through the v3 REST
// API. It intentionally does not use the local worktree as the execution
// environment; the worktree supplies the base branch that is pushed for the
// cloud agent.
type DevinCloudDispatcher struct {
	projectDir    string
	runtimeDir    string
	skillResolver skill.Resolver
	api           devinCloudAPI
	orgID         string
	repository    string
	platform      string
	devinVersion  string
	maxACULimit   int
	pollInterval  time.Duration
	sink          SessionEventSink

	pushBranch         func(context.Context, string, string) error
	deleteBranch       func(context.Context, string, string) error
	remoteBranchExists func(context.Context, string, string) (bool, error)
}

// NewDevinCloudDispatcher constructs a Devin Cloud dispatcher.
func NewDevinCloudDispatcher(config DevinCloudDispatcherConfig) *DevinCloudDispatcher {
	pollInterval := config.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultDevinCloudPollInterval
	}
	return &DevinCloudDispatcher{
		projectDir:         strings.TrimSpace(config.ProjectDir),
		runtimeDir:         strings.TrimSpace(config.RuntimeDir),
		skillResolver:      config.SkillResolver,
		api:                config.API,
		orgID:              strings.TrimSpace(config.OrgID),
		repository:         normalizeDevinCloudRepository(config.Repository),
		platform:           strings.TrimSpace(config.Platform),
		devinVersion:       strings.TrimSpace(config.DevinVersion),
		maxACULimit:        config.MaxACULimit,
		pollInterval:       pollInterval,
		sink:               config.Sink,
		pushBranch:         pushDevinCloudBaseBranch,
		deleteBranch:       deleteDevinCloudRemoteBranch,
		remoteBranchExists: devinCloudRemoteBranchExists,
	}
}

// Dispatch creates a Devin Cloud session and starts its local polling session.
func (d *DevinCloudDispatcher) Dispatch(ctx context.Context, req DispatchRequest) (Session, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	runtime := NormalizeRuntime(req.Runtime)
	if runtime != "devin" {
		return nil, fmt.Errorf("runtime %q not supported by devin dispatcher", runtime)
	}
	req.Runtime = runtime
	if stringx.Normalize(req.Provider) != "devin" {
		return nil, fmt.Errorf("provider %q not supported by devin runtime", req.Provider)
	}
	if d.api == nil {
		return nil, fmt.Errorf("devin api client not configured")
	}
	if d.runtimeDir == "" {
		return nil, fmt.Errorf("runtime directory not set")
	}
	if d.repository == "" {
		return nil, fmt.Errorf("devin repository not set")
	}

	worktreePath, err := d.resolveWorktree(req.WorktreePath)
	if err != nil {
		return nil, err
	}
	req.WorktreePath = worktreePath
	dirty, err := devinCloudWorktreeDirty(worktreePath)
	if err != nil {
		return nil, fmt.Errorf("inspect worktree changes: %w", err)
	}
	if dirty {
		return nil, fmt.Errorf("worktree %s has uncommitted tracked changes not visible to devin cloud", worktreePath)
	}
	sessionID, err := generateSessionID(req.Name)
	if err != nil {
		return nil, fmt.Errorf("generate session ID: %w", err)
	}
	baseBranch := "noodle/base/" + sessionID
	if err := d.pushBranch(ctx, worktreePath, baseBranch); err != nil {
		return nil, fmt.Errorf("push worktree branch: %w", err)
	}

	sessionDir, promptPath, stampedPath, canonicalPath, _ := sessionPaths(d.runtimeDir, sessionID)
	eventWriter, skillBundle, composedPrompt, err := d.prepareCloudSessionDir(sessionID, sessionDir, promptPath, req)
	if err != nil {
		return nil, d.failAfterBasePush(worktreePath, baseBranch, err)
	}

	syncBranch := "noodle/" + sessionID
	cloudPrompt := buildDevinCloudPrompt(composedPrompt, d.repository, baseBranch, syncBranch)
	if err := os.WriteFile(inputPath(sessionDir), []byte(cloudPrompt), 0o644); err != nil {
		return nil, d.failAfterBasePush(worktreePath, baseBranch, fmt.Errorf("write cloud input file: %w", err))
	}

	createReq := d.createSessionRequest(req, sessionID, cloudPrompt)
	remote, err := d.api.CreateSession(ctx, createReq)
	if err != nil {
		return nil, d.failAfterBasePush(worktreePath, baseBranch, fmt.Errorf("create devin cloud session: %w", err))
	}
	remoteID := strings.TrimSpace(remote.SessionID)
	if remoteID == "" {
		return nil, d.failAfterBasePush(worktreePath, baseBranch, fmt.Errorf("devin cloud session id missing"))
	}

	if err := writeDispatchMetadata(d.runtimeDir, sessionID, req, nowUTC()); err != nil {
		d.terminateRemoteBestEffort(remoteID)
		return nil, d.failAfterBasePush(worktreePath, baseBranch, fmt.Errorf("write spawn metadata: %w", err))
	}
	metadata := devinMetadata{
		RemoteSessionID: remoteID,
		Cloud:           true,
		OrgID:           d.orgID,
		URL:             strings.TrimSpace(remote.URL),
		Repository:      d.repository,
		BaseBranch:      baseBranch,
		SyncBranch:      syncBranch,
	}
	if err := writeDevinMetadata(sessionDir, metadata); err != nil {
		d.terminateRemoteBestEffort(remoteID)
		return nil, d.failAfterBasePush(worktreePath, baseBranch, fmt.Errorf("write devin metadata: %w", err))
	}

	warnings := append([]string(nil), skillBundle.Warnings...)
	if d.devinVersion != "" {
		warnings = append(warnings, "devin_version is not supported by the Devin Cloud REST API and was not applied")
	}
	if req.Model != "" {
		warnings = append(warnings, "model selection is not supported by the Devin Cloud REST API and was not applied")
	}
	if req.ReasoningLevel != "" {
		warnings = append(warnings, "reasoning level is not supported by the Devin Cloud REST API and was not applied")
	}
	if req.MaxTurns > 0 {
		warnings = append(warnings, "max turns is not supported by the Devin Cloud REST API and was not applied")
	}
	if req.BudgetCap > 0 {
		warnings = append(warnings, "budget cap is not supported by the Devin Cloud REST API; use runtime.devin.max_acu_limit instead")
	}
	if len(req.EnvVars) > 0 {
		warnings = append(warnings, "environment variables are not supported by the Devin Cloud REST API and were not applied")
	}

	session := newDevinCloudSession(devinCloudSessionConfig{
		id:                 sessionID,
		remoteID:           remoteID,
		api:                d.api,
		eventWriter:        eventWriter,
		stampedPath:        stampedPath,
		canonicalPath:      canonicalPath,
		prompt:             req.Prompt,
		cloudPrompt:        cloudPrompt,
		warnings:           warnings,
		sink:               d.sink,
		pollInterval:       d.pollInterval,
		runtimeDir:         d.runtimeDir,
		worktreePath:       worktreePath,
		baseBranch:         baseBranch,
		syncBranch:         syncBranch,
		remoteBranchExists: d.remoteBranchExists,
		deleteRemoteBranch: d.deleteBranch,
	})
	session.start(ctx)
	return session, nil
}

// RemoteState returns the normalized cloud lifecycle state for a remote session.
func (d *DevinCloudDispatcher) RemoteState(ctx context.Context, remoteID string) (devinapi.State, error) {
	if d.api == nil {
		return devinapi.StateUnknown, fmt.Errorf("devin api client not configured")
	}
	remote, err := d.api.GetSession(ctx, strings.TrimSpace(remoteID))
	if err != nil {
		return devinapi.StateUnknown, err
	}
	return remote.State(), nil
}

// Resume reattaches the local polling representative for a cloud session
// discovered after a Noodle restart.
func (d *DevinCloudDispatcher) Resume(ctx context.Context, sessionID string) (Session, error) {
	if d.api == nil {
		return nil, fmt.Errorf("devin api client not configured")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, fmt.Errorf("session ID is required")
	}
	sessionDir, promptPath, stampedPath, canonicalPath, _ := sessionPaths(d.runtimeDir, sessionID)

	metadataPayload, err := os.ReadFile(filepath.Join(sessionDir, "devin.json"))
	if err != nil {
		return nil, fmt.Errorf("read devin metadata: %w", err)
	}
	var metadata devinMetadata
	if err := json.Unmarshal(metadataPayload, &metadata); err != nil {
		return nil, fmt.Errorf("parse devin metadata: %w", err)
	}
	if !metadata.Cloud || strings.TrimSpace(metadata.RemoteSessionID) == "" {
		return nil, fmt.Errorf("devin cloud session metadata missing")
	}

	spawnPayload, err := os.ReadFile(filepath.Join(sessionDir, "spawn.json"))
	if err != nil {
		return nil, fmt.Errorf("read spawn metadata: %w", err)
	}
	var spawn dispatchMetadata
	if err := json.Unmarshal(spawnPayload, &spawn); err != nil {
		return nil, fmt.Errorf("parse spawn metadata: %w", err)
	}
	persistedSyncBranch := ""
	if spawn.Sync != nil && stringx.Normalize(spawn.Sync.Type) == SyncResultTypeBranch {
		persistedSyncBranch = strings.TrimSpace(spawn.Sync.Branch)
	}

	promptBytes, _ := os.ReadFile(promptPath)
	prompt := strings.TrimSpace(string(promptBytes))
	cloudPromptBytes, _ := os.ReadFile(inputPath(sessionDir))
	cloudPrompt := strings.TrimSpace(string(cloudPromptBytes))
	if cloudPrompt == "" {
		cloudPrompt = prompt
	}
	eventWriter, err := event.NewEventWriter(d.runtimeDir, sessionID)
	if err != nil {
		return nil, fmt.Errorf("create event writer: %w", err)
	}

	session := newDevinCloudSession(devinCloudSessionConfig{
		id:                  sessionID,
		remoteID:            metadata.RemoteSessionID,
		api:                 d.api,
		eventWriter:         eventWriter,
		stampedPath:         stampedPath,
		canonicalPath:       canonicalPath,
		prompt:              prompt,
		cloudPrompt:         cloudPrompt,
		sink:                d.sink,
		pollInterval:        d.pollInterval,
		runtimeDir:          d.runtimeDir,
		worktreePath:        strings.TrimSpace(spawn.WorktreePath),
		baseBranch:          strings.TrimSpace(metadata.BaseBranch),
		syncBranch:          metadata.SyncBranch,
		persistedSyncBranch: persistedSyncBranch,
		remoteBranchExists:  d.remoteBranchExists,
		deleteRemoteBranch:  d.deleteBranch,
	})
	session.start(ctx)
	return session, nil
}

func (d *DevinCloudDispatcher) resolveWorktree(path string) (string, error) {
	validWorktree, err := wt.ValidateLinkedCheckout(path)
	if err != nil {
		return "", fmt.Errorf("worktree enforcement: %w", err)
	}
	return validWorktree, nil
}

func (d *DevinCloudDispatcher) prepareCloudSessionDir(
	sessionID, sessionDir, promptPath string, req DispatchRequest,
) (*event.EventWriter, loadedSkill, string, error) {
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		return nil, loadedSkill{}, "", fmt.Errorf("create session directory: %w", err)
	}
	eventWriter, err := event.NewEventWriter(d.runtimeDir, sessionID)
	if err != nil {
		return nil, loadedSkill{}, "", fmt.Errorf("create event writer: %w", err)
	}
	skillBundle, err := resolveSkillBundle(d.skillResolver, req)
	if err != nil {
		return nil, loadedSkill{}, "", err
	}
	preamble := buildSessionPreamble()
	_, composedPrompt := composePrompts(req.Provider, req.Prompt, preamble, skillBundle.SystemPrompt)
	if _, err := writePromptFiles(sessionDir, promptPath, req.Prompt, composedPrompt); err != nil {
		return nil, loadedSkill{}, "", err
	}
	return eventWriter, skillBundle, composedPrompt, nil
}

func (d *DevinCloudDispatcher) createSessionRequest(req DispatchRequest, sessionID, prompt string) devinapi.CreateSessionRequest {
	trueValue := true
	title := stringx.FirstNonEmpty(req.Title, req.DisplayName, req.Name)
	createReq := devinapi.CreateSessionRequest{
		Prompt:         prompt,
		Title:          title,
		Repos:          []string{d.repository},
		Tags:           []string{"noodle", sessionID},
		Platform:       d.platform,
		BypassApproval: &trueValue,
		Resumable:      &trueValue,
	}
	if d.maxACULimit > 0 {
		limit := d.maxACULimit
		createReq.MaxACULimit = &limit
	}
	return createReq
}

func (d *DevinCloudDispatcher) terminateRemoteBestEffort(remoteID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = d.api.TerminateSession(ctx, remoteID, false)
}

func (d *DevinCloudDispatcher) failAfterBasePush(worktreePath, baseBranch string, err error) error {
	if cleanupErr := d.deleteBaseBranchBestEffort(worktreePath, baseBranch); cleanupErr != nil {
		return fmt.Errorf("%w (warning: cleanup devin cloud base branch: %v)", err, cleanupErr)
	}
	return err
}

func (d *DevinCloudDispatcher) deleteBaseBranchBestEffort(worktreePath, baseBranch string) error {
	if d.deleteBranch == nil || strings.TrimSpace(worktreePath) == "" || strings.TrimSpace(baseBranch) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := d.deleteBranch(ctx, worktreePath, baseBranch); err != nil {
		return fmt.Errorf("delete base branch %s: %w", baseBranch, err)
	}
	return nil
}

func buildDevinCloudPrompt(prompt, repository, baseBranch, syncBranch string) string {
	workflow := fmt.Sprintf(`You are running in Devin Cloud for a Noodle work order.

Repository: %s
Base branch: %s
Delivery branch: %s

Required git workflow:
1. Fetch the latest origin refs before editing.
2. Create and check out the delivery branch %s from origin/%s.
3. Make all intended changes on the delivery branch.
4. Commit all intended changes before finishing.
5. Push the delivery branch to origin as %s before finishing.
6. Do not open a pull request unless the original task explicitly asks for one.
7. If no changes are needed, say so clearly and finish without pushing an empty branch.

Original task follows.`, repository, baseBranch, syncBranch, syncBranch, baseBranch, syncBranch)
	return strings.TrimSpace(workflow + "\n\n---\n\n" + prompt)
}

func pushDevinCloudBaseBranch(ctx context.Context, worktreePath, branch string) error {
	cmd := exec.CommandContext(ctx, "git", "-C", worktreePath, "push", "origin", "HEAD:refs/heads/"+branch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func deleteDevinCloudRemoteBranch(ctx context.Context, worktreePath, branch string) error {
	cmd := exec.CommandContext(ctx, "git", "-C", worktreePath, "push", "origin", "--delete", branch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func devinCloudWorktreeDirty(worktreePath string) (bool, error) {
	cmd := exec.Command("git", "-C", worktreePath, "status", "--porcelain=v1", "--untracked-files=no")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return strings.TrimSpace(string(out)) != "", nil
}

func normalizeDevinCloudRepository(repository string) string {
	repository = strings.TrimSpace(repository)
	repository = strings.TrimSuffix(repository, "/")
	repository = strings.TrimSuffix(repository, ".git")
	for _, prefix := range []string{"https://github.com/", "http://github.com/", "ssh://git@github.com/", "git@github.com:"} {
		if strings.HasPrefix(repository, prefix) {
			repository = strings.TrimPrefix(repository, prefix)
			break
		}
	}
	return strings.Trim(repository, "/")
}
