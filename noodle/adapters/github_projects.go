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
)

const (
	defaultGitHubProjectOwner        = "markbentzjr"
	defaultGitHubProjectNumber       = "2"
	githubCommandTimeout             = 45 * time.Second
	defaultGitHubProjectSyncCacheTTL = 5 * time.Minute
)

type githubProjectSyncCache struct {
	Path string
	TTL  time.Duration
}

type githubProjectSyncCacheFile struct {
	FetchedAt time.Time `json:"fetched_at"`
	Output    string    `json:"output"`
}

var errGitHubProjectItemNotFound = errors.New("github project item not found")

type githubCLI interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

type githubCLIExec struct{}

func (githubCLIExec) Run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(output))
		if text == "" {
			text = "no output"
		}
		return nil, fmt.Errorf("gh %s: %s: %w", strings.Join(args, " "), text, err)
	}
	return output, nil
}

type githubProjectConfig struct {
	Owner  string
	Number string
}

type githubProjectItemsResponse struct {
	Items []githubProjectItem `json:"items"`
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
	return syncGitHubProjectBacklog(ctx, os.Stdout, githubCLIExec{}, githubProjectConfigFromEnv(), defaultGitHubProjectSyncCache())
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
	err := completeGitHubProjectBacklogItem(ctx, id, githubCLIExec{}, githubProjectConfigFromEnv())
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

func syncGitHubProjectBacklog(ctx context.Context, out io.Writer, cli githubCLI, cfg githubProjectConfig, cache githubProjectSyncCache) error {
	if cached, ok := readGitHubProjectSyncCache(cache); ok && time.Since(cached.FetchedAt) < cache.TTL {
		_, err := io.WriteString(out, cached.Output)
		return err
	}

	items, err := listGitHubProjectItems(ctx, cli, cfg)
	if err != nil {
		if cached, ok := readGitHubProjectSyncCache(cache); ok {
			_, writeErr := io.WriteString(out, cached.Output)
			return writeErr
		}
		return err
	}

	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	for _, item := range items {
		if err := encoder.Encode(githubProjectBacklogItem(item)); err != nil {
			return err
		}
	}
	writeGitHubProjectSyncCache(cache, encoded.String())
	_, err = out.Write(encoded.Bytes())
	return err
}

func defaultGitHubProjectSyncCache() githubProjectSyncCache {
	return githubProjectSyncCache{
		Path: envOrDefault("NOODLE_GITHUB_PROJECTS_CACHE_PATH", filepath.Join(".noodle", "cache", "github-projects-sync.json")),
		TTL:  githubProjectSyncCacheTTLFromEnv(),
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
	if cached.FetchedAt.IsZero() || cached.Output == "" {
		return githubProjectSyncCacheFile{}, false
	}
	return cached, true
}

func writeGitHubProjectSyncCache(cache githubProjectSyncCache, output string) {
	if strings.TrimSpace(cache.Path) == "" || cache.TTL <= 0 || output == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(cache.Path), 0o755); err != nil {
		return
	}
	payload, err := json.Marshal(githubProjectSyncCacheFile{
		FetchedAt: time.Now().UTC(),
		Output:    output,
	})
	if err != nil {
		return
	}
	_ = os.WriteFile(cache.Path, payload, 0o644)
}

func invalidateGitHubProjectSyncCache(cache githubProjectSyncCache) {
	if strings.TrimSpace(cache.Path) != "" {
		_ = os.Remove(cache.Path)
	}
}

func listGitHubProjectItems(ctx context.Context, cli githubCLI, cfg githubProjectConfig) ([]githubProjectItem, error) {
	output, err := cli.Run(ctx,
		"project", "item-list", cfg.Number,
		"--owner", cfg.Owner,
		"--format", "json",
		"--limit", "100",
	)
	if err != nil {
		return nil, err
	}
	var response githubProjectItemsResponse
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, fmt.Errorf("parse github project items: %w", err)
	}
	return response.Items, nil
}

func githubProjectBacklogItem(item githubProjectItem) map[string]any {
	title := firstNonEmpty(item.Title, item.Content.Title)
	stage := strings.TrimSpace(item.FactoryStage)
	repository := repositoryName(item)
	itemID := githubProjectBacklogID(item)

	out := map[string]any{
		"id":              itemID,
		"title":           title,
		"status":          githubProjectBacklogStatus(stage, item.Status),
		"factory_stage":   stage,
		"project_item_id": item.ID,
	}
	if stage != "" {
		out["section"] = stage
	}
	if len(item.Labels) > 0 {
		out["tags"] = item.Labels
	}
	if repository != "" {
		out["repository"] = repository
	}
	if repositoryURL := firstNonEmpty(item.Repository, repositoryURL(repository)); repositoryURL != "" {
		out["repository_url"] = repositoryURL
	}
	if item.Content.Number > 0 {
		out["issue_number"] = item.Content.Number
	}
	if item.Content.URL != "" {
		out["issue_url"] = item.Content.URL
		out["url"] = item.Content.URL
	}
	if item.Content.Type != "" {
		out["content_type"] = item.Content.Type
	}
	if item.Content.Body != "" {
		out["body"] = item.Content.Body
	}
	if item.Priority != "" {
		out["priority"] = item.Priority
	}
	return out
}

func githubProjectBacklogStatus(stage, projectStatus string) string {
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "inbox", "ready", "rework":
		return "open"
	case "building", "verifying":
		return "in_progress"
	case "done":
		return "done"
	case "explore", "needs you", "parked":
		return "blocked"
	}

	switch strings.ToLower(strings.TrimSpace(projectStatus)) {
	case "done":
		return "done"
	case "in progress":
		return "in_progress"
	default:
		return "open"
	}
}

func githubProjectBacklogID(item githubProjectItem) string {
	if item.Content.Number > 0 {
		if repository := repositoryName(item); repository != "" {
			owner, repo := splitRepositoryName(repository)
			if owner != "" && repo != "" {
				return fmt.Sprintf("gh-%s-%s-%d", sanitizeGitHubToken(owner), sanitizeGitHubToken(repo), item.Content.Number)
			}
		}
	}
	return "gh-item-" + sanitizeGitHubToken(item.ID)
}

func repositoryName(item githubProjectItem) string {
	if repository := strings.TrimSpace(item.Content.Repository); repository != "" {
		return repository
	}
	owner, repo := splitRepositoryName(item.Repository)
	if owner == "" || repo == "" {
		return ""
	}
	return owner + "/" + repo
}

func repositoryURL(repository string) string {
	owner, repo := splitRepositoryName(repository)
	if owner == "" || repo == "" {
		return ""
	}
	return "https://github.com/" + owner + "/" + repo
}

func splitRepositoryName(value string) (string, string) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "https://github.com/")
	value = strings.TrimPrefix(value, "http://github.com/")
	value = strings.TrimPrefix(value, "git@github.com:")
	value = strings.TrimSuffix(value, ".git")
	value = strings.Trim(value, "/")
	parts := strings.Split(value, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", ""
	}
	return parts[0], parts[1]
}

func sanitizeGitHubToken(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		valid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if valid {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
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
	_, _ = fmt.Fprintln(out, "gh-item-"+sanitizeGitHubToken(created.ID))
	return nil
}

func completeGitHubProjectBacklogItem(ctx context.Context, backlogID string, cli githubCLI, cfg githubProjectConfig) error {
	backlogID = strings.TrimSpace(backlogID)
	if backlogID == "" {
		return fmt.Errorf("id required")
	}
	item, err := findGitHubProjectItem(ctx, cli, cfg, backlogID)
	if err != nil {
		if errors.Is(err, errGitHubProjectItemNotFound) {
			return nil
		}
		return err
	}
	if err := setGitHubProjectSingleSelectByName(ctx, cli, cfg, item.ID, "Factory Stage", "Done"); err != nil {
		return fmt.Errorf("set Factory Stage Done: %w", err)
	}
	if err := setGitHubProjectSingleSelectByName(ctx, cli, cfg, item.ID, "Status", "Done"); err != nil {
		return fmt.Errorf("set Status Done: %w", err)
	}
	return nil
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
