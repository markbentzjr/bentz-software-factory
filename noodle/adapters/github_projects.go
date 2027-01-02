package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/poteto/noodle/internal/filex"
	"github.com/poteto/noodle/internal/githubrepo"
)

const (
	defaultGitHubProjectOwner        = "markbentzjr"
	defaultGitHubProjectNumber       = "2"
	githubCommandTimeout             = 45 * time.Second
	defaultGitHubProjectSyncCacheTTL = 5 * time.Minute
	maxGitHubProjectCacheFallbackAge = 5 * time.Minute
	githubProjectInventoryLimit      = 1000
)

type githubProjectSyncCache struct {
	Path                    string
	ProjectRepositoriesPath string
	TTL                     time.Duration
	Fingerprint             string
}

type githubProjectSyncCacheFile struct {
	FetchedAt           time.Time `json:"fetched_at"`
	Fingerprint         string    `json:"fingerprint"`
	Output              string    `json:"output"`
	HasOutput           bool      `json:"has_output"`
	ProjectRepositories []string  `json:"project_repositories"`
}

var errGitHubProjectItemNotFound = errors.New("github project item not found")

type githubProjectInventoryTruncatedError struct {
	limit int
}

func (err githubProjectInventoryTruncatedError) Error() string {
	return fmt.Sprintf("github project inventory reached bounded fetch limit %d and may be truncated", err.limit)
}

type githubCLI interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

type githubCLIExec struct{}

func (githubCLIExec) Run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		text := strings.TrimSpace(stderr.String())
		if text == "" {
			text = strings.TrimSpace(stdout.String())
		}
		if text == "" {
			text = "no output"
		}
		return stdout.Bytes(), fmt.Errorf("gh %s: %s: %w", strings.Join(args, " "), text, err)
	}
	return stdout.Bytes(), nil
}

type githubProjectConfig struct {
	Owner  string
	Number string
}

type githubProjectItem struct {
	ID           string               `json:"id"`
	Title        string               `json:"title"`
	Status       string               `json:"status"`
	FactoryStage string               `json:"factory Stage"`
	Priority     string               `json:"priority"`
	Repository   string               `json:"repository"`
	Labels       []string             `json:"labels"`
	Content      githubProjectContent `json:"content"`
}

type githubProjectContent struct {
	ID         string `json:"id"`
	Body       string `json:"body"`
	Number     int    `json:"number"`
	Repository string `json:"repository"`
	Title      string `json:"title"`
	Type       string `json:"type"`
	URL        string `json:"url"`
	State      string `json:"state"`
}

type githubProjectView struct {
	ID string `json:"id"`
}

type githubProjectFieldsResponse struct {
	Fields []githubProjectField `json:"fields"`
}

type githubProjectField struct {
	ID      string                   `json:"id"`
	Name    string                   `json:"name"`
	Type    string                   `json:"type"`
	Options []githubProjectFieldOpts `json:"options"`
}

type githubProjectFieldOpts struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func githubProjectConfigFromEnv() githubProjectConfig {
	return githubProjectConfig{
		Owner:  envOrDefault("NOODLE_GITHUB_PROJECT_OWNER", defaultGitHubProjectOwner),
		Number: envOrDefault("NOODLE_GITHUB_PROJECT_NUMBER", defaultGitHubProjectNumber),
	}
}

func githubProjectsSync() error {
	ctx, cancel := context.WithTimeout(context.Background(), githubCommandTimeout)
	defer cancel()
	settings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(".noodle"))
	if err != nil {
		return err
	}
	state, err := githubrepo.ReadIssueState(githubrepo.IssueStatePath(".noodle"))
	if err != nil {
		return err
	}
	return syncGitHubProjectBacklogWithSettings(
		ctx,
		os.Stdout,
		githubCLIExec{},
		githubProjectConfigFromEnv(),
		defaultGitHubProjectSyncCache(),
		settings,
		state,
	)
}

func reportGitHubSyncWarnings(warnings []error) {
	for _, warning := range warnings {
		_, _ = fmt.Fprintf(os.Stderr, "warning: %v\n", warning)
	}
}

func githubProjectsAdd() error {
	ctx, cancel := context.WithTimeout(context.Background(), githubCommandTimeout)
	defer cancel()
	err := addGitHubProjectBacklogItem(ctx, os.Stdin, os.Stdout, githubCLIExec{}, githubProjectConfigFromEnv())
	if err == nil {
		invalidateGitHubProjectSyncCache(defaultGitHubProjectSyncCache())
	}
	return err
}

func githubProjectsDone(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), githubCommandTimeout)
	defer cancel()
	err := completeGitHubBacklogItem(
		ctx,
		id,
		githubCLIExec{},
		githubProjectConfigFromEnv(),
		githubrepo.IssueStatePath(".noodle"),
	)
	if err == nil {
		invalidateGitHubProjectSyncCache(defaultGitHubProjectSyncCache())
	}
	return err
}

func githubProjectsEdit(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), githubCommandTimeout)
	defer cancel()
	err := editGitHubProjectBacklogItem(ctx, id, os.Stdin, githubCLIExec{}, githubProjectConfigFromEnv())
	if err == nil {
		invalidateGitHubProjectSyncCache(defaultGitHubProjectSyncCache())
	}
	return err
}

func defaultGitHubProjectSyncCache() githubProjectSyncCache {
	return githubProjectSyncCache{
		Path: envOrDefault("NOODLE_GITHUB_PROJECTS_CACHE_PATH", filepath.Join(".noodle", "cache", "github-projects-sync.json")),
		ProjectRepositoriesPath: envOrDefault(
			"NOODLE_GITHUB_PROJECT_REPOSITORIES_PATH",
			githubrepo.ProjectRepositoryCatalogPath(".noodle"),
		),
		TTL: githubProjectSyncCacheTTLFromEnv(),
	}
}

func githubProjectSyncCacheTTLFromEnv() time.Duration {
	value := strings.TrimSpace(os.Getenv("NOODLE_GITHUB_PROJECTS_CACHE_TTL_SECONDS"))
	if value == "" {
		return defaultGitHubProjectSyncCacheTTL
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func readGitHubProjectSyncCache(cache githubProjectSyncCache) (githubProjectSyncCacheFile, bool) {
	if strings.TrimSpace(cache.Path) == "" || cache.TTL <= 0 {
		return githubProjectSyncCacheFile{}, false
	}
	content, err := os.ReadFile(cache.Path)
	if err != nil {
		return githubProjectSyncCacheFile{}, false
	}
	var cached githubProjectSyncCacheFile
	if err := json.Unmarshal(content, &cached); err != nil {
		return githubProjectSyncCacheFile{}, false
	}
	if cached.FetchedAt.IsZero() || !cached.HasOutput {
		return githubProjectSyncCacheFile{}, false
	}
	if cached.Fingerprint != githubProjectSyncCacheFingerprint(cache.Fingerprint, cached.Output) {
		return githubProjectSyncCacheFile{}, false
	}
	return cached, true
}

func withinGitHubProjectCacheFallbackAge(cache githubProjectSyncCache, cached githubProjectSyncCacheFile) bool {
	age := time.Since(cached.FetchedAt)
	maxAge := min(cache.TTL, maxGitHubProjectCacheFallbackAge)
	return age >= 0 && age <= maxAge
}

func writeGitHubProjectSyncCache(cache githubProjectSyncCache, output string, repositories ...[]string) {
	if strings.TrimSpace(cache.Path) == "" || cache.TTL <= 0 {
		return
	}
	var projectRepositories []string
	if len(repositories) > 0 {
		projectRepositories = repositories[0]
	}
	payload, err := json.Marshal(githubProjectSyncCacheFile{
		FetchedAt:           time.Now().UTC(),
		Fingerprint:         githubProjectSyncCacheFingerprint(cache.Fingerprint, output),
		Output:              output,
		HasOutput:           true,
		ProjectRepositories: projectRepositories,
	})
	if err != nil {
		return
	}
	_ = filex.WriteFileAtomic(cache.Path, payload)
}

func invalidateGitHubProjectSyncCache(cache githubProjectSyncCache) {
	if strings.TrimSpace(cache.Path) != "" {
		_ = os.Remove(cache.Path)
	}
}

// listGitHubProjectItems reads every item on the Project board.
// `gh project item-list` cannot page past 100 items, so this delegates to the
// GraphQL-paginated reader that follows the items connection end to end.
func listGitHubProjectItems(ctx context.Context, cli githubCLI, cfg githubProjectConfig) ([]githubProjectItem, error) {
	return listGitHubProjectItemsAll(ctx, cli, cfg)
}

func addGitHubProjectBacklogItem(ctx context.Context, in io.Reader, out io.Writer, cli githubCLI, cfg githubProjectConfig) error {
	payload, err := readBacklogPayload(in)
	if err != nil {
		return err
	}
	title := strings.TrimSpace(payload.Title)
	if title == "" {
		return fmt.Errorf("title required")
	}

	output, err := cli.Run(ctx,
		"project", "item-create", cfg.Number,
		"--owner", cfg.Owner,
		"--title", title,
		"--format", "json",
	)
	if err != nil {
		return err
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(output, &created); err != nil {
		return fmt.Errorf("parse created project item: %w", err)
	}
	if strings.TrimSpace(created.ID) == "" {
		return fmt.Errorf("created project item id missing")
	}
	if section := strings.TrimSpace(payload.Section); section != "" {
		if err := setGitHubProjectSingleSelectByName(ctx, cli, cfg, created.ID, "Factory Stage", section); err != nil {
			return fmt.Errorf("set Factory Stage: %w", err)
		}
	}
	_, _ = fmt.Fprintln(out, githubProjectItemBacklogID(created.ID))
	return nil
}

func completeGitHubProjectBacklogItem(ctx context.Context, backlogID string, cli githubCLI, cfg githubProjectConfig) error {
	backlogID = strings.TrimSpace(backlogID)
	if backlogID == "" {
		return fmt.Errorf("id required")
	}
	item, err := findGitHubProjectItem(ctx, cli, cfg, backlogID)
	if err != nil {
		// An item absent from item-list is already archived or never
		// existed — completion stays a no-op so retries are safe.
		if errors.Is(err, errGitHubProjectItemNotFound) {
			return nil
		}
		return err
	}
	return finishGitHubProjectItem(ctx, cli, cfg, item)
}

// finishGitHubProjectItem closes the item's linked issue, marks both Done
// fields, and archives the item. Every step is idempotent so a failed run
// converges when it is retried.
func finishGitHubProjectItem(ctx context.Context, cli githubCLI, cfg githubProjectConfig, item githubProjectItem) error {
	if err := closeGitHubLinkedIssue(ctx, cli, item); err != nil {
		return err
	}
	if err := setGitHubProjectSingleSelectByName(ctx, cli, cfg, item.ID, "Factory Stage", "Done"); err != nil {
		return fmt.Errorf("set Factory Stage Done: %w", err)
	}
	if err := setGitHubProjectSingleSelectByName(ctx, cli, cfg, item.ID, "Status", "Done"); err != nil {
		return fmt.Errorf("set Status Done: %w", err)
	}
	return archiveGitHubProjectItem(ctx, cli, cfg, item.ID)
}

// closeGitHubLinkedIssue closes the item's linked GitHub issue when it is
// still open. Items without issue metadata (draft items, missing URL) are
// left alone; a URL is never invented from other fields.
func closeGitHubLinkedIssue(ctx context.Context, cli githubCLI, item githubProjectItem) error {
	issueURL := strings.TrimSpace(item.Content.URL)
	if issueURL == "" || !strings.EqualFold(strings.TrimSpace(item.Content.Type), "Issue") {
		return nil
	}
	output, err := cli.Run(ctx, "issue", "view", issueURL, "--json", "state")
	if err != nil {
		return fmt.Errorf("read linked issue state: %w", err)
	}
	var state struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(output, &state); err != nil {
		return fmt.Errorf("parse linked issue state: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(state.State), "OPEN") {
		return nil
	}
	if _, err := cli.Run(ctx, "issue", "close", issueURL); err != nil {
		return fmt.Errorf("close linked issue: %w", err)
	}
	return nil
}

func archiveGitHubProjectItem(ctx context.Context, cli githubCLI, cfg githubProjectConfig, itemID string) error {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return fmt.Errorf("project item id required for archive")
	}
	if _, err := cli.Run(ctx,
		"project", "item-archive", cfg.Number,
		"--owner", cfg.Owner,
		"--id", itemID,
	); err != nil {
		return fmt.Errorf("archive project item: %w", err)
	}
	return nil
}

func completeGitHubBacklogItem(ctx context.Context, backlogID string, cli githubCLI, cfg githubProjectConfig, issueStatePath string) error {
	if _, _, ok := githubrepo.ParseIssueID(backlogID); ok {
		return completeGitHubLinkedBacklogIssue(ctx, backlogID, cli, cfg, issueStatePath)
	}
	return completeGitHubProjectBacklogItem(ctx, backlogID, cli, cfg)
}

// completeGitHubLinkedBacklogIssue completes a direct issue-source backlog
// item: it closes the GitHub issue, finishes its Project board item when one
// exists, and only then records local completion. Local state is written
// last so the pending backlog-done retry converges after transient failures.
func completeGitHubLinkedBacklogIssue(ctx context.Context, backlogID string, cli githubCLI, cfg githubProjectConfig, issueStatePath string) error {
	repository, number, ok := githubrepo.ParseIssueID(strings.TrimSpace(backlogID))
	if !ok {
		return fmt.Errorf("invalid linked repository issue ID %q", backlogID)
	}
	if err := closeGitHubIssue(ctx, cli, repository, number); err != nil {
		return err
	}
	item, found, err := findGitHubProjectItemByIssue(ctx, cli, cfg, repository, number)
	if err != nil {
		return err
	}
	if found {
		if err := finishGitHubProjectItem(ctx, cli, cfg, item); err != nil {
			return err
		}
	}
	return githubrepo.MarkIssueCompleted(ctx, issueStatePath, backlogID)
}

// closeGitHubIssue closes the repository issue when it is still open. An
// already-closed issue counts as success so retries stay idempotent.
func closeGitHubIssue(ctx context.Context, cli githubCLI, repository string, number int) error {
	output, err := cli.Run(ctx,
		"issue", "view", strconv.Itoa(number),
		"--repo", repository,
		"--json", "state",
	)
	if err != nil {
		return fmt.Errorf("read issue state: %w", err)
	}
	var state struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(output, &state); err != nil {
		return fmt.Errorf("parse issue state: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(state.State), "OPEN") {
		return nil
	}
	if _, err := cli.Run(ctx, "issue", "close", strconv.Itoa(number), "--repo", repository); err != nil {
		return fmt.Errorf("close issue: %w", err)
	}
	return nil
}

// findGitHubProjectItemByIssue locates the active Project item for a
// repository issue. Absence is not an error: a linked issue is not required
// to sit on the board.
func findGitHubProjectItemByIssue(ctx context.Context, cli githubCLI, cfg githubProjectConfig, repository string, number int) (githubProjectItem, bool, error) {
	items, err := listGitHubProjectItems(ctx, cli, cfg)
	if err != nil {
		return githubProjectItem{}, false, err
	}
	for _, item := range items {
		if item.Content.Number == number && strings.EqualFold(repositoryName(item), repository) {
			return item, true, nil
		}
	}
	return githubProjectItem{}, false, nil
}

func editGitHubProjectBacklogItem(ctx context.Context, backlogID string, in io.Reader, cli githubCLI, cfg githubProjectConfig) error {
	backlogID = strings.TrimSpace(backlogID)
	if backlogID == "" {
		return fmt.Errorf("id required")
	}
	payload, err := readBacklogPayload(in)
	if err != nil {
		return err
	}
	title := strings.TrimSpace(payload.Title)
	if title == "" {
		return fmt.Errorf("title required")
	}
	item, err := findGitHubProjectItem(ctx, cli, cfg, backlogID)
	if err != nil {
		return err
	}

	if strings.EqualFold(strings.TrimSpace(item.Content.Type), "Issue") && strings.TrimSpace(item.Content.URL) != "" {
		_, err := cli.Run(ctx, "issue", "edit", item.Content.URL, "--title", title)
		return err
	}
	_, err = cli.Run(ctx, "project", "item-edit", "--id", item.ID, "--title", title)
	return err
}

func findGitHubProjectItem(ctx context.Context, cli githubCLI, cfg githubProjectConfig, backlogID string) (githubProjectItem, error) {
	items, err := listGitHubProjectItems(ctx, cli, cfg)
	if err != nil {
		return githubProjectItem{}, err
	}
	for _, item := range items {
		if item.ID == backlogID || githubProjectBacklogID(item) == backlogID {
			return item, nil
		}
	}
	return githubProjectItem{}, fmt.Errorf("%w: %s", errGitHubProjectItemNotFound, backlogID)
}

func setGitHubProjectSingleSelectByName(ctx context.Context, cli githubCLI, cfg githubProjectConfig, itemID, fieldName, optionName string) error {
	projectID, fields, err := githubProjectFieldMetadata(ctx, cli, cfg)
	if err != nil {
		return err
	}
	field, ok := findGitHubProjectField(fields, fieldName)
	if !ok {
		return fmt.Errorf("project field %s not found", fieldName)
	}
	option, ok := findGitHubProjectFieldOption(field, optionName)
	if !ok {
		return fmt.Errorf("project field %s option %s not found", fieldName, optionName)
	}
	_, err = cli.Run(ctx,
		"project", "item-edit",
		"--id", itemID,
		"--project-id", projectID,
		"--field-id", field.ID,
		"--single-select-option-id", option.ID,
	)
	return err
}

func githubProjectFieldMetadata(ctx context.Context, cli githubCLI, cfg githubProjectConfig) (string, []githubProjectField, error) {
	viewOutput, err := cli.Run(ctx, "project", "view", cfg.Number, "--owner", cfg.Owner, "--format", "json")
	if err != nil {
		return "", nil, err
	}
	var view githubProjectView
	if err := json.Unmarshal(viewOutput, &view); err != nil {
		return "", nil, fmt.Errorf("parse github project: %w", err)
	}
	if strings.TrimSpace(view.ID) == "" {
		return "", nil, fmt.Errorf("github project id missing")
	}

	fieldsOutput, err := cli.Run(ctx, "project", "field-list", cfg.Number, "--owner", cfg.Owner, "--format", "json")
	if err != nil {
		return "", nil, err
	}
	var fields githubProjectFieldsResponse
	if err := json.Unmarshal(fieldsOutput, &fields); err != nil {
		return "", nil, fmt.Errorf("parse github project fields: %w", err)
	}
	return view.ID, fields.Fields, nil
}

func findGitHubProjectField(fields []githubProjectField, name string) (githubProjectField, bool) {
	for _, field := range fields {
		if strings.EqualFold(strings.TrimSpace(field.Name), strings.TrimSpace(name)) {
			return field, true
		}
	}
	return githubProjectField{}, false
}

func findGitHubProjectFieldOption(field githubProjectField, name string) (githubProjectFieldOpts, bool) {
	for _, option := range field.Options {
		if strings.EqualFold(strings.TrimSpace(option.Name), strings.TrimSpace(name)) {
			return option, true
		}
	}
	return githubProjectFieldOpts{}, false
}
