package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/githubrepo"
)

type fakeGitHubCLI struct {
	itemList     string
	graphqlPages map[string]string // GraphQL item pages keyed by cursor ("" = first)
	issues       string
	project      string
	fields       string
	permission   string
	issueState   string
	calls        [][]string
	failOn       string
	failError    error
}

func syncGitHubProjectBacklogDefault(
	ctx context.Context,
	out *bytes.Buffer,
	cli githubCLI,
	cfg githubProjectConfig,
	cache githubProjectSyncCache,
) error {
	return syncGitHubProjectBacklogWithSettings(
		ctx,
		out,
		cli,
		cfg,
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
}

func (f *fakeGitHubCLI) Run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	joined := strings.Join(args, " ")
	isItemsQuery := len(args) >= 2 && args[0] == "api" && args[1] == "graphql"
	isIssuesQuery := len(args) >= 2 && args[0] == "api" && strings.Contains(joined, "repos/") && strings.Contains(joined, "/issues?")
	if f.failOn != "" && (strings.Contains(joined, f.failOn) ||
		(isItemsQuery && (f.failOn == "item-list" || f.failOn == "project item-list"))) {
		if f.failError != nil {
			return nil, f.failError
		}
		return nil, errFakeGitHubCommand{joined}
	}
	if isItemsQuery {
		if f.graphqlPages != nil {
			return []byte(f.graphqlPages[graphqlCursorArg(args)]), nil
		}
		return itemListAsGraphQLPage(f.itemList, false, ""), nil
	}
	if isIssuesQuery {
		return []byte(f.issues), nil
	}
	if len(args) >= 2 && args[0] == "project" && args[1] == "item-list" {
		return []byte(f.itemList), nil
	}
	if len(args) >= 2 && args[0] == "issue" && args[1] == "list" {
		return []byte(f.issues), nil
	}
	if len(args) >= 2 && args[0] == "issue" && args[1] == "view" {
		state := f.issueState
		if state == "" {
			state = "OPEN"
		}
		response, _ := json.Marshal(map[string]string{"state": state})
		return response, nil
	}
	if len(args) >= 2 && args[0] == "issue" && args[1] == "close" {
		return []byte(`{}`), nil
	}
	if len(args) >= 2 && args[0] == "project" && args[1] == "item-archive" {
		return []byte(`{}`), nil
	}
	if len(args) >= 3 && args[0] == "repo" && args[1] == "view" {
		permission := f.permission
		if permission == "" {
			permission = "WRITE"
		}
		response, _ := json.Marshal(map[string]string{
			"nameWithOwner":    args[2],
			"viewerPermission": permission,
		})
		return response, nil
	}
	if len(args) >= 2 && args[0] == "project" && args[1] == "view" {
		return []byte(f.project), nil
	}
	if len(args) >= 2 && args[0] == "project" && args[1] == "field-list" {
		return []byte(f.fields), nil
	}
	return []byte(`{}`), nil
}

type errFakeGitHubCommand struct{ command string }

func (e errFakeGitHubCommand) Error() string { return "fake gh failure: " + e.command }

// graphqlCursorArg extracts the cursor variable from `gh api graphql` args.
func graphqlCursorArg(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "cursor=") {
			return strings.TrimPrefix(arg, "cursor=")
		}
	}
	return ""
}

// itemListAsGraphQLPage converts a `gh project item-list --format json`
// payload into the GraphQL response shape the paginated reader consumes, so
// existing fixtures keep working against the new read path.
func itemListAsGraphQLPage(itemListJSON string, hasNext bool, endCursor string) []byte {
	var resp struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal([]byte(itemListJSON), &resp)
	nodes := make([]map[string]any, 0, len(resp.Items))
	for _, item := range resp.Items {
		content, _ := item["content"].(map[string]any)
		if content == nil {
			content = map[string]any{}
		}
		repository := map[string]any{"nameWithOwner": firstFixtureString(content["repository"], item["repository"])}
		var labels []map[string]any
		if raw, ok := item["labels"].([]any); ok {
			for _, l := range raw {
				if name, ok := l.(string); ok {
					labels = append(labels, map[string]any{"name": name})
				}
			}
		}
		node := map[string]any{
			"id":           item["id"],
			"status":       fixtureFieldValue(item["status"]),
			"factoryStage": fixtureFieldValue(item["factory Stage"]),
			"priority":     fixtureFieldValue(item["priority"]),
			"content": map[string]any{
				"__typename": firstFixtureString(content["type"], "DraftIssue"),
				"id":         content["id"],
				"body":       content["body"],
				"number":     content["number"],
				"title":      firstFixtureString(content["title"], item["title"]),
				"url":        content["url"],
				"state":      content["state"],
				"repository": repository,
				"labels":     map[string]any{"nodes": labels},
			},
		}
		nodes = append(nodes, node)
	}
	page := map[string]any{
		"data": map[string]any{
			"repositoryOwner": map[string]any{
				"projectV2": map[string]any{
					"items": map[string]any{
						"pageInfo": map[string]any{"hasNextPage": hasNext, "endCursor": endCursor},
						"nodes":    nodes,
					},
				},
			},
		},
	}
	out, _ := json.Marshal(page)
	return out
}

func firstFixtureString(values ...any) string {
	for _, v := range values {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func fixtureFieldValue(v any) map[string]any {
	if s, ok := v.(string); ok && s != "" {
		return map[string]any{"name": s}
	}
	return nil
}

const githubProjectItemsFixture = `{
  "items": [
    {
      "id": "PVTI_ready",
      "title": "Implement dashboard controller",
      "status": "Todo",
      "factory Stage": "Ready",
      "priority": "P1",
      "repository": "https://github.com/markbentzjr/project-dashboard",
      "labels": ["enhancement", "ready-for-agent"],
      "content": {
        "body": "## Intent\nBuild it.",
        "number": 2,
        "repository": "markbentzjr/project-dashboard",
        "title": "Implement dashboard controller",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/project-dashboard/issues/2"
      }
    }
  ]
}`

const githubProjectItemsWithRepositoriesFixture = `{
  "items": [
    {
      "id": "PVTI_contributor",
      "title": "Board copy",
      "factory Stage": "Ready",
      "repository": "contributor/repo",
      "content": {
        "body": "From the project board.",
        "number": 7,
        "repository": "contributor/repo",
        "title": "Board copy",
        "type": "Issue",
        "url": "https://github.com/contributor/repo/issues/7"
      }
    },
    {
      "id": "PVTI_excluded",
      "title": "Excluded issue",
      "factory Stage": "Ready",
      "repository": "blocked/repo",
      "content": {
        "number": 3,
        "repository": "blocked/repo",
        "title": "Excluded issue",
        "type": "Issue",
        "url": "https://github.com/blocked/repo/issues/3"
      }
    },
    {
      "id": "PVTI_other",
      "title": "Other board issue",
      "factory Stage": "Inbox",
      "repository": "markbentzjr/project-dashboard",
      "content": {
        "number": 4,
        "repository": "markbentzjr/project-dashboard",
        "title": "Other board issue",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/project-dashboard/issues/4"
      }
    }
  ]
}`

const linkedRepositoryIssuesFixture = `[
  {
    "number": 7,
    "title": "Board copy",
    "body": "Duplicate of a project item.",
    "url": "https://github.com/contributor/repo/issues/7",
    "labels": [{"name":"bug"}]
  },
  {
    "number": 8,
    "title": "Direct issue",
    "body": "A linked repository issue.",
    "url": "https://github.com/contributor/repo/issues/8",
    "labels": [{"name":"good first issue"}]
  }
]`

func TestSyncGitHubProjectBacklogMapsIssueMetadata(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("sync lines = %d, want 1: %q", len(lines), out.String())
	}
	var item map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &item); err != nil {
		t.Fatalf("parse output item: %v", err)
	}

	assertJSONValue(t, item, "id", "gh-markbentzjr-project-dashboard-2")
	assertJSONValue(t, item, "status", "open")
	assertJSONValue(t, item, "factory_stage", "Ready")
	assertJSONValue(t, item, "section", "Ready")
	assertJSONValue(t, item, "repository", "markbentzjr/project-dashboard")
	assertJSONValue(t, item, "repository_url", "https://github.com/markbentzjr/project-dashboard")
	assertJSONValue(t, item, "issue_url", "https://github.com/markbentzjr/project-dashboard/issues/2")
	assertJSONValue(t, item, "project_item_id", "PVTI_ready")
	assertJSONValue(t, item, "priority", "P1")
	assertJSONValue(t, item, "body", "## Intent\nBuild it.")
}

func TestSyncGitHubBacklogFiltersAndAddsLinkedRepositoryIssues(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues:   linkedRepositoryIssuesFixture,
	}
	catalogPath := githubrepo.ProjectRepositoryCatalogPath(t.TempDir())
	settings := githubrepo.Settings{
		IssueSources: []githubrepo.Repository{{
			Name:       "contributor/repo",
			Permission: "WRITE",
		}},
		ExcludedProjectRepositories: []string{"blocked/repo"},
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{ProjectRepositoriesPath: catalogPath},
		settings,
		githubrepo.IssueState{},
	)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	projectRepositories, err := githubrepo.ReadProjectRepositoryCatalog(catalogPath)
	if err != nil {
		t.Fatalf("read project repository catalog: %v", err)
	}
	if got := strings.Join(projectRepositories, ","); got != "blocked/repo,contributor/repo,markbentzjr/project-dashboard" {
		t.Fatalf("project repository catalog = %q", got)
	}

	items := decodeBacklogOutput(t, out.String())
	if len(items) != 3 {
		t.Fatalf("backlog items = %d, want 3: %#v", len(items), items)
	}
	ids := map[string]map[string]any{}
	for _, item := range items {
		ids[item["id"].(string)] = item
	}
	if _, exists := ids["gh-markbentzjr-project-dashboard-4"]; !exists {
		t.Fatal("unconfigured Project board repository should remain included")
	}
	if _, exists := ids["gh-contributor-repo-7"]; !exists {
		t.Fatal("Project board item for linked repo should be kept")
	}
	assertJSONValue(t, ids["gh-contributor-repo-7"], "repository_url", "https://github.com/contributor/repo")
	if _, exists := ids["gh-issue-Y29udHJpYnV0b3IvcmVwbw-8"]; !exists {
		t.Fatalf("linked issue missing from backlog: %#v", ids)
	}
	linkedIssueSevenCount := 0
	for _, item := range items {
		if item["issue_url"] == "https://github.com/blocked/repo/issues/3" {
			t.Fatal("excluded Project repository issue was returned")
		}
		if item["issue_url"] == "https://github.com/contributor/repo/issues/7" {
			linkedIssueSevenCount++
		}
	}
	if linkedIssueSevenCount != 1 {
		t.Fatalf("issue 7 copies = %d, want one Project item: %#v", linkedIssueSevenCount, items)
	}

	var linked map[string]any
	for _, item := range items {
		if item["id"] == "gh-issue-Y29udHJpYnV0b3IvcmVwbw-8" {
			linked = item
		}
	}
	if linked["status"] != "open" || linked["factory_stage"] != "Inbox" {
		t.Fatalf("linked issue status/stage = %#v/%#v, want open/Inbox", linked["status"], linked["factory_stage"])
	}
	assertJSONValue(t, linked, "repository", "contributor/repo")
	assertJSONValue(t, linked, "repository_url", "https://github.com/contributor/repo")
	if linked["issue_number"] != float64(8) {
		t.Fatalf("issue number = %#v, want 8", linked["issue_number"])
	}
	assertJSONValue(t, linked, "body", "A linked repository issue.")
}

func TestSyncGitHubBacklogSkipsCompletedLinkedIssues(t *testing.T) {
	completedID, err := githubrepo.IssueID("contributor/repo", 8)
	if err != nil {
		t.Fatalf("issue ID: %v", err)
	}
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues:   linkedRepositoryIssuesFixture,
	}
	var out bytes.Buffer
	err = syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
		githubrepo.Settings{IssueSources: []githubrepo.Repository{{
			Name:       "contributor/repo",
			Permission: "WRITE",
		}}},
		githubrepo.IssueState{CompletedIssueIDs: []string{completedID}},
	)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	for _, item := range decodeBacklogOutput(t, out.String()) {
		if item["issue_url"] == "https://github.com/contributor/repo/issues/8" {
			t.Fatal("completed linked issue was returned")
		}
	}
}

func TestSyncGitHubBacklogProjectExclusionDoesNotDisableLinkedIssueSource(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues:   linkedRepositoryIssuesFixture,
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
		githubrepo.Settings{
			IssueSources: []githubrepo.Repository{{
				Name:       "contributor/repo",
				Permission: "WRITE",
			}},
			ExcludedProjectRepositories: []string{"contributor/repo"},
		},
		githubrepo.IssueState{},
	)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	directIssueSeven := false
	for _, item := range items {
		if item["issue_url"] == "https://github.com/contributor/repo/issues/7" {
			if _, isProjectItem := item["project_item_id"]; isProjectItem {
				t.Fatalf("excluded Project-board copy was returned: %#v", item)
			}
			directIssueSeven = true
		}
	}
	if !directIssueSeven {
		t.Fatalf("explicit issue source did not return issue 7: %#v", items)
	}
	if len(items) != 4 {
		t.Fatalf("backlog items = %#v, want two board items and two explicit-source issues", items)
	}
	if len(cli.calls) != 3 {
		t.Fatalf("GitHub calls = %#v, want Project item-list, write-access check, and linked issue scan", cli.calls)
	}
}

func TestSyncContinuesWhenLinkedRepositoryIssueListFails(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues:   linkedRepositoryIssuesFixture,
		failOn:   "repos/broken/repo/issues",
	}
	settings := githubrepo.Settings{
		IssueSources: []githubrepo.Repository{
			{Name: "broken/repo", Permission: "WRITE"},
			{Name: "contributor/repo", Permission: "WRITE"},
		},
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
		settings,
		githubrepo.IssueState{},
	)
	if err != nil {
		t.Fatalf("sync should keep healthy sources after one feed fails: %v", err)
	}

	items := decodeBacklogOutput(t, out.String())
	issueURLs := make(map[string]bool, len(items))
	for _, item := range items {
		issueURLs[item["issue_url"].(string)] = true
	}
	if !issueURLs["https://github.com/markbentzjr/project-dashboard/issues/4"] {
		t.Fatal("Project board issue was lost after a linked feed failed")
	}
	if !issueURLs["https://github.com/contributor/repo/issues/8"] {
		t.Fatal("healthy linked repository issue was lost after another feed failed")
	}
}

func TestSyncContinuesWhenLinkedRepositoryAccessCheckFails(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues:   linkedRepositoryIssuesFixture,
		failOn:   "repo view blocked/repo",
	}
	settings := githubrepo.Settings{
		IssueSources: []githubrepo.Repository{
			{Name: "blocked/repo", Permission: "WRITE"},
			{Name: "contributor/repo", Permission: "WRITE"},
		},
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
		settings,
		githubrepo.IssueState{},
	)
	if err != nil {
		t.Fatalf("sync should keep healthy sources after an access check fails: %v", err)
	}

	items := decodeBacklogOutput(t, out.String())
	issueURLs := make(map[string]bool, len(items))
	for _, item := range items {
		issueURLs[item["issue_url"].(string)] = true
	}
	if !issueURLs["https://github.com/markbentzjr/project-dashboard/issues/4"] {
		t.Fatal("Project board issue was lost after an access check failed")
	}
	if !issueURLs["https://github.com/contributor/repo/issues/8"] {
		t.Fatal("healthy linked repository issue was lost after another access check failed")
	}
}

func TestSyncSkipsMalformedLinkedIssueAndKeepsValidItems(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues: `[
  {"number":0,"title":"","url":""},
  {"number":9,"title":"Valid issue","body":"Keep this issue.","url":"https://github.com/contributor/repo/issues/9"}
]`,
	}
	settings := githubrepo.Settings{
		IssueSources: []githubrepo.Repository{{
			Name:       "contributor/repo",
			Permission: "WRITE",
		}},
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
		settings,
		githubrepo.IssueState{},
	)
	if err != nil {
		t.Fatalf("sync should skip malformed issues without losing valid items: %v", err)
	}

	items := decodeBacklogOutput(t, out.String())
	issueURLs := make(map[string]bool, len(items))
	for _, item := range items {
		issueURLs[item["issue_url"].(string)] = true
	}
	if !issueURLs["https://github.com/contributor/repo/issues/9"] {
		t.Fatal("valid linked issue was lost after a malformed issue")
	}
	if issueURLs["https://github.com/contributor/repo/issues/0"] {
		t.Fatal("malformed linked issue was returned")
	}
}

func TestRepositorySettingsChangeDoesNotReuseStaleCache(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues:   linkedRepositoryIssuesFixture,
	}
	firstSettings := githubrepo.Settings{
		ExcludedProjectRepositories: []string{"blocked/repo"},
	}
	var first bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&first,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		cache,
		firstSettings,
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("first sync: %v", err)
	}

	changedSettings := githubrepo.Settings{
		ExcludedProjectRepositories: []string{"markbentzjr/project-dashboard"},
	}
	cli.failOn = "item-list"
	var second bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&second,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		cache,
		changedSettings,
		githubrepo.IssueState{},
	); err == nil {
		t.Fatal("sync used cached backlog after repository settings changed")
	}
}

func TestProjectConfigurationChangeDoesNotReuseCachedBacklog(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	var first bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&first,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("first sync: %v", err)
	}

	cli.failOn = "item-list"
	var second bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&second,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "3"},
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	); err == nil {
		t.Fatal("sync reused cached backlog after Project configuration changed")
	}
}

func TestSyncSkipsCachedLinkedIssuesAfterWriteAccessIsRevoked(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	settings := githubrepo.Settings{
		IssueSources: []githubrepo.Repository{{
			Name:       "contributor/repo",
			Permission: "WRITE",
		}},
	}
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsWithRepositoriesFixture,
		issues:   linkedRepositoryIssuesFixture,
	}
	var first bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&first,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		cache,
		settings,
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("first sync: %v", err)
	}

	cli.permission = "READ"
	cli.calls = nil
	var second bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&second,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		cache,
		settings,
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("sync should retain board items after linked access is revoked: %v", err)
	}
	items := decodeBacklogOutput(t, second.String())
	if len(items) != 3 {
		t.Fatalf("sync returned %d board items after access revocation, want 3: %#v", len(items), items)
	}
	for _, item := range items {
		if item["issue_url"] == "https://github.com/contributor/repo/issues/8" {
			t.Fatal("sync returned cached linked issues after write access was revoked")
		}
	}
	if len(cli.calls) != 2 || cli.calls[0][0] != "repo" || cli.calls[0][1] != "view" ||
		cli.calls[1][0] != "api" || cli.calls[1][1] != "graphql" {
		t.Fatalf("GitHub calls after permission revocation = %#v, want access check and Project items read", cli.calls)
	}
}

func TestCompleteLinkedRepositoryIssueClosesIssueWithoutProjectItem(t *testing.T) {
	id, err := githubrepo.IssueID("contributor/repo", 8)
	if err != nil {
		t.Fatalf("issue ID: %v", err)
	}
	path := filepath.Join(t.TempDir(), "github-repository-issues.json")
	cli := &fakeGitHubCLI{itemList: `{"items":[]}`, issueState: "OPEN"}
	if err := completeGitHubBacklogItem(
		context.Background(),
		id,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		path,
	); err != nil {
		t.Fatalf("complete linked issue: %v", err)
	}
	state, err := githubrepo.ReadIssueState(path)
	if err != nil {
		t.Fatalf("read issue state: %v", err)
	}
	if len(state.CompletedIssueIDs) != 1 || state.CompletedIssueIDs[0] != id {
		t.Fatalf("completed issues = %#v, want %q", state.CompletedIssueIDs, id)
	}
	assertGitHubCallExists(t, cli.calls, []string{
		"issue", "view", "8", "--repo", "contributor/repo", "--json", "state",
	})
	assertGitHubCallExists(t, cli.calls, []string{
		"issue", "close", "8", "--repo", "contributor/repo",
	})
	for _, call := range cli.calls {
		if len(call) >= 2 && call[0] == "project" && (call[1] == "item-edit" || call[1] == "item-archive") {
			t.Fatalf("linked issue without a board item triggered project mutation: %#v", call)
		}
	}
}

func TestCompleteLinkedRepositoryIssueClosesThenArchivesProjectItem(t *testing.T) {
	id, err := githubrepo.IssueID("markbentzjr/project-dashboard", 2)
	if err != nil {
		t.Fatalf("issue ID: %v", err)
	}
	path := filepath.Join(t.TempDir(), "github-repository-issues.json")
	cli := &fakeGitHubCLI{
		itemList:   githubProjectItemsFixture,
		project:    `{"id":"PVT_project"}`,
		fields:     `{"fields":[{"id":"FIELD_STAGE","name":"Factory Stage","options":[{"id":"OPT_DONE","name":"Done"}]},{"id":"FIELD_STATUS","name":"Status","options":[{"id":"OPT_DONE","name":"Done"}]}]}`,
		issueState: "OPEN",
	}
	if err := completeGitHubBacklogItem(
		context.Background(),
		id,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		path,
	); err != nil {
		t.Fatalf("complete linked issue: %v", err)
	}

	viewIdx := findGitHubCallIndex(cli.calls, "issue", "view", "2")
	closeIdx := findGitHubCallIndex(cli.calls, "issue", "close", "2")
	editIdx := findGitHubCallIndex(cli.calls, "project", "item-edit")
	archiveIdx := findGitHubCallIndex(cli.calls, "project", "item-archive")
	if viewIdx < 0 || closeIdx < 0 {
		t.Fatalf("expected issue view and close for open issue: %#v", cli.calls)
	}
	if archiveIdx < 0 {
		t.Fatalf("expected archive for the matching board item: %#v", cli.calls)
	}
	if !(closeIdx < editIdx && editIdx < archiveIdx) {
		t.Fatalf("completion order wrong: close=%d edit=%d archive=%d", closeIdx, editIdx, archiveIdx)
	}
	last := cli.calls[archiveIdx]
	if last[len(last)-1] != "PVTI_ready" {
		t.Fatalf("archive call targets %q, want PVTI_ready", last[len(last)-1])
	}
	state, err := githubrepo.ReadIssueState(path)
	if err != nil {
		t.Fatalf("read issue state: %v", err)
	}
	if len(state.CompletedIssueIDs) != 1 || state.CompletedIssueIDs[0] != id {
		t.Fatalf("completed issues = %#v, want %q", state.CompletedIssueIDs, id)
	}
}

func TestCompleteLinkedRepositoryIssueAlreadyClosedIsIdempotent(t *testing.T) {
	id, err := githubrepo.IssueID("contributor/repo", 8)
	if err != nil {
		t.Fatalf("issue ID: %v", err)
	}
	path := filepath.Join(t.TempDir(), "github-repository-issues.json")
	cli := &fakeGitHubCLI{itemList: `{"items":[]}`, issueState: "CLOSED"}
	for run := 0; run < 2; run++ {
		if err := completeGitHubBacklogItem(
			context.Background(),
			id,
			cli,
			githubProjectConfig{Owner: "markbentzjr", Number: "2"},
			path,
		); err != nil {
			t.Fatalf("run %d complete linked issue: %v", run, err)
		}
	}
	if idx := findGitHubCallIndex(cli.calls, "issue", "close"); idx >= 0 {
		t.Fatalf("already-closed issue must not be closed again: %#v", cli.calls[idx])
	}
	state, err := githubrepo.ReadIssueState(path)
	if err != nil {
		t.Fatalf("read issue state: %v", err)
	}
	if len(state.CompletedIssueIDs) != 1 || state.CompletedIssueIDs[0] != id {
		t.Fatalf("completed issues = %#v, want %q", state.CompletedIssueIDs, id)
	}
}

func TestCompleteLinkedRepositoryIssueDoesNotMarkLocalStateOnFailure(t *testing.T) {
	id, err := githubrepo.IssueID("contributor/repo", 8)
	if err != nil {
		t.Fatalf("issue ID: %v", err)
	}
	path := filepath.Join(t.TempDir(), "github-repository-issues.json")
	cli := &fakeGitHubCLI{issueState: "OPEN", failOn: "project item-list"}
	err = completeGitHubBacklogItem(
		context.Background(),
		id,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		path,
	)
	if err == nil {
		t.Fatal("project items read failure must propagate so the caller retries")
	}
	state, err := githubrepo.ReadIssueState(path)
	if err != nil {
		t.Fatalf("read issue state: %v", err)
	}
	if len(state.CompletedIssueIDs) != 0 {
		t.Fatalf("local completion was recorded before GitHub work finished: %#v", state.CompletedIssueIDs)
	}
}

func decodeBacklogOutput(t *testing.T, output string) []map[string]any {
	t.Helper()
	items := make([]map[string]any, 0)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var item map[string]any
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			t.Fatalf("parse backlog item: %v", err)
		}
		items = append(items, item)
	}
	return items
}

func TestSyncGitHubProjectBacklogCachesSuccessfulOutput(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	catalogPath := githubrepo.ProjectRepositoryCatalogPath(t.TempDir())
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	cfg := githubProjectConfig{Owner: "markbentzjr", Number: "2"}

	var first bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &first, cli, cfg, cache); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	var second bytes.Buffer
	cache.ProjectRepositoriesPath = catalogPath
	if err := syncGitHubProjectBacklogDefault(context.Background(), &second, cli, cfg, cache); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if len(cli.calls) != 1 {
		t.Fatalf("gh calls = %d, want 1: %#v", len(cli.calls), cli.calls)
	}
	if second.String() != first.String() {
		t.Fatalf("cached output changed\nfirst: %q\nsecond: %q", first.String(), second.String())
	}
	repositories, err := githubrepo.ReadProjectRepositoryCatalog(catalogPath)
	if err != nil {
		t.Fatalf("read repository catalog from cache: %v", err)
	}
	if got := strings.Join(repositories, ","); got != "markbentzjr/project-dashboard" {
		t.Fatalf("repository catalog = %q", got)
	}
}

func TestSyncGitHubProjectBacklogFreshCacheSkipsGitHub(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cache.Fingerprint = githubRepositorySyncFingerprint(
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	cachedOutput := "{\"id\":\"cached-item\"}\n"
	writeGitHubProjectSyncCache(cache, cachedOutput, []string{})
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture, failOn: "item-list"}

	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, cache)
	if err != nil {
		t.Fatalf("sync from fresh cache: %v", err)
	}
	if out.String() != cachedOutput {
		t.Fatalf("cached output = %q, want %q", out.String(), cachedOutput)
	}
	if len(cli.calls) != 0 {
		t.Fatalf("fresh cache called gh: %#v", cli.calls)
	}
}

func TestSyncGitHubProjectBacklogRefreshesFreshCacheWithoutRepositoryCatalog(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cache.Fingerprint = githubRepositorySyncFingerprint(
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	cache.ProjectRepositoriesPath = githubrepo.ProjectRepositoryCatalogPath(t.TempDir())
	cacheFile, err := json.Marshal(githubProjectSyncCacheFile{
		FetchedAt:   time.Now().UTC(),
		Fingerprint: cache.Fingerprint,
		Output:      "{\"id\":\"old-cache-item\"}\n",
	})
	if err != nil {
		t.Fatalf("encode old cache: %v", err)
	}
	if err := os.WriteFile(cache.Path, cacheFile, 0o644); err != nil {
		t.Fatalf("write old cache: %v", err)
	}
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}

	var out bytes.Buffer
	err = syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		cache,
	)
	if err != nil {
		t.Fatalf("sync without cached repository catalog: %v", err)
	}
	if len(cli.calls) == 0 {
		t.Fatal("sync reused a cache without repository metadata")
	}
	if strings.Contains(out.String(), "old-cache-item") {
		t.Fatalf("sync reused outdated cache output: %q", out.String())
	}

	repositories, err := githubrepo.ReadProjectRepositoryCatalog(cache.ProjectRepositoriesPath)
	if err != nil {
		t.Fatalf("read refreshed project repository catalog: %v", err)
	}
	if got := strings.Join(repositories, ","); got != "markbentzjr/project-dashboard" {
		t.Fatalf("refreshed project repository catalog = %q", got)
	}
}

func TestSyncGitHubProjectBacklogInvalidatesCacheWithoutScopeFingerprint(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	writeGitHubProjectSyncCache(cache, "{\"id\":\"pre-scope-cache\"}\n", []string{})
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}

	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		cache,
	); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if strings.Contains(out.String(), "pre-scope-cache") {
		t.Fatalf("sync reused cache without a repository-scope fingerprint: %q", out.String())
	}
	if len(cli.calls) != 1 {
		t.Fatalf("gh calls = %d, want 1", len(cli.calls))
	}
}

func TestSyncGitHubProjectBacklogFallsBackToStaleCache(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  time.Nanosecond,
	}
	cache.Fingerprint = githubRepositorySyncFingerprint(
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	cachedOutput := "{\"id\":\"cached-item\"}\n"
	writeGitHubProjectSyncCache(cache, cachedOutput, []string{})
	time.Sleep(time.Millisecond)
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture, failOn: "item-list"}

	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, cache)
	if err != nil {
		t.Fatalf("sync with stale cache fallback: %v", err)
	}
	if out.String() != cachedOutput {
		t.Fatalf("fallback output = %q, want %q", out.String(), cachedOutput)
	}
	if len(cli.calls) != 1 {
		t.Fatalf("gh calls = %d, want 1: %#v", len(cli.calls), cli.calls)
	}
}

func assertJSONValue(t *testing.T, item map[string]any, key, want string) {
	t.Helper()
	got, ok := item[key]
	if !ok {
		t.Fatalf("item missing key %s: %#v", key, item)
	}
	if got != want {
		t.Fatalf("item[%s] = %#v, want %#v", key, got, want)
	}
}

func TestGitHubProjectBacklogStatus(t *testing.T) {
	tests := []struct {
		stage  string
		status string
		want   string
	}{
		{stage: "Inbox", want: "open"},
		{stage: "Ready", want: "open"},
		{stage: "Rework", want: "open"},
		{stage: "Building", want: "in_progress"},
		{stage: "Verifying", want: "in_progress"},
		{stage: "Explore", want: "blocked"},
		{stage: "Needs You", want: "blocked"},
		{stage: "Parked", want: "blocked"},
		{stage: "Done", want: "done"},
		{status: "In Progress", want: "in_progress"},
		{status: "Done", want: "done"},
		{status: "Todo", want: "open"},
	}
	for _, tt := range tests {
		if got := githubProjectBacklogStatus(tt.stage, tt.status); got != tt.want {
			t.Errorf("status(%q, %q) = %q, want %q", tt.stage, tt.status, got, tt.want)
		}
	}
}

func TestCompleteGitHubProjectBacklogItemSetsBothDoneFields(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsFixture,
		project:  `{"id":"PVT_project"}`,
		fields: `{
		  "fields": [
		    {"id":"FIELD_STAGE","name":"Factory Stage","options":[{"id":"OPT_STAGE_DONE","name":"Done"}]},
		    {"id":"FIELD_STATUS","name":"Status","options":[{"id":"OPT_STATUS_DONE","name":"Done"}]}
		  ]
		}`,
	}

	err := completeGitHubProjectBacklogItem(context.Background(), "gh-markbentzjr-project-dashboard-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}

	assertGitHubCallExists(t, cli.calls, []string{
		"project", "item-edit",
		"--id", "PVTI_ready",
		"--project-id", "PVT_project",
		"--field-id", "FIELD_STAGE",
		"--single-select-option-id", "OPT_STAGE_DONE",
	})
	assertGitHubCallExists(t, cli.calls, []string{
		"project", "item-edit",
		"--id", "PVTI_ready",
		"--project-id", "PVT_project",
		"--field-id", "FIELD_STATUS",
		"--single-select-option-id", "OPT_STATUS_DONE",
	})
}

func TestCompleteGitHubProjectBacklogItemUnknownIDIsNoop(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	err := completeGitHubProjectBacklogItem(context.Background(), "missing", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
	if err != nil {
		t.Fatalf("complete unknown item: %v", err)
	}
	for _, call := range cli.calls {
		if len(call) >= 2 && call[0] == "project" && (call[1] == "item-edit" || call[1] == "item-archive") {
			t.Fatalf("unknown item triggered project mutation: %#v", call)
		}
		if len(call) >= 2 && call[0] == "issue" {
			t.Fatalf("unknown item triggered issue call: %#v", call)
		}
	}
}

func findGitHubCallIndex(calls [][]string, prefix ...string) int {
	for i, call := range calls {
		if len(call) < len(prefix) {
			continue
		}
		match := true
		for j := range prefix {
			if call[j] != prefix[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func TestCompleteGitHubProjectBacklogItemClosesSetsDoneThenArchives(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList:   githubProjectItemsFixture,
		project:    `{"id":"PVT_project"}`,
		fields:     `{"fields":[{"id":"FIELD_STAGE","name":"Factory Stage","options":[{"id":"OPT_STAGE_DONE","name":"Done"}]},{"id":"FIELD_STATUS","name":"Status","options":[{"id":"OPT_STATUS_DONE","name":"Done"}]}]}`,
		issueState: "OPEN",
	}
	err := completeGitHubProjectBacklogItem(context.Background(), "gh-markbentzjr-project-dashboard-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}

	viewIdx := findGitHubCallIndex(cli.calls, "issue", "view")
	closeIdx := findGitHubCallIndex(cli.calls, "issue", "close")
	stageIdx := findGitHubCallIndex(cli.calls, "project", "item-edit")
	archiveIdx := findGitHubCallIndex(cli.calls, "project", "item-archive")

	if viewIdx < 0 {
		t.Fatal("expected issue view call")
	}
	if closeIdx < 0 {
		t.Fatal("expected issue close call for open linked issue")
	}
	if archiveIdx < 0 {
		t.Fatal("expected project item-archive call")
	}
	if !(viewIdx < closeIdx && closeIdx < stageIdx && stageIdx < archiveIdx) {
		t.Fatalf("completion order wrong: view=%d close=%d edit=%d archive=%d", viewIdx, closeIdx, stageIdx, archiveIdx)
	}
	// The archive targets the resolved project item ID, never a guess.
	last := cli.calls[archiveIdx]
	if last[len(last)-1] != "PVTI_ready" {
		t.Fatalf("archive call targets %q, want PVTI_ready", last[len(last)-1])
	}
}

func TestCompleteGitHubProjectBacklogItemLeavesClosedIssueAlone(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList:   githubProjectItemsFixture,
		project:    `{"id":"PVT_project"}`,
		fields:     `{"fields":[{"id":"FIELD_STAGE","name":"Factory Stage","options":[{"id":"OPT_DONE","name":"Done"}]},{"id":"FIELD_STATUS","name":"Status","options":[{"id":"OPT_DONE","name":"Done"}]}]}`,
		issueState: "CLOSED",
	}
	err := completeGitHubProjectBacklogItem(context.Background(), "gh-markbentzjr-project-dashboard-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if idx := findGitHubCallIndex(cli.calls, "issue", "view"); idx < 0 {
		t.Fatal("expected issue state check")
	}
	if idx := findGitHubCallIndex(cli.calls, "issue", "close"); idx >= 0 {
		t.Fatal("already-closed issue must not be closed again")
	}
	if idx := findGitHubCallIndex(cli.calls, "project", "item-archive"); idx < 0 {
		t.Fatal("expected archive to still run for closed-issue item")
	}
}

func TestCompleteGitHubProjectBacklogItemSkipsMissingIssueURL(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: `{"items":[{"id":"PVTI_draft","title":"Draft item","factory Stage":"Ready","content":{"type":"DraftIssue"}}]}`,
		project:  `{"id":"PVT_project"}`,
		fields:   `{"fields":[{"id":"FIELD_STAGE","name":"Factory Stage","options":[{"id":"OPT_DONE","name":"Done"}]},{"id":"FIELD_STATUS","name":"Status","options":[{"id":"OPT_DONE","name":"Done"}]}]}`,
	}
	err := completeGitHubProjectBacklogItem(context.Background(), "PVTI_draft", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if idx := findGitHubCallIndex(cli.calls, "issue"); idx >= 0 {
		t.Fatalf("no issue calls expected when linked-issue metadata is absent, got %#v", cli.calls[idx])
	}
	if idx := findGitHubCallIndex(cli.calls, "project", "item-archive"); idx < 0 {
		t.Fatal("expected archive for draft project item")
	}
}

func TestCompleteGitHubProjectBacklogItemArchiveFailurePropagates(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList:  githubProjectItemsFixture,
		project:   `{"id":"PVT_project"}`,
		fields:    `{"fields":[{"id":"FIELD_STAGE","name":"Factory Stage","options":[{"id":"OPT_DONE","name":"Done"}]},{"id":"FIELD_STATUS","name":"Status","options":[{"id":"OPT_DONE","name":"Done"}]}]}`,
		failOn:    "item-archive",
		failError: errors.New("archive denied"),
	}
	err := completeGitHubProjectBacklogItem(context.Background(), "gh-markbentzjr-project-dashboard-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
	if err == nil {
		t.Fatal("archive failure must propagate so the caller retries")
	}
}

func TestGitHubProjectBacklogID(t *testing.T) {
	item := githubProjectItem{
		ID: "PVTI_item",
		Content: githubProjectContent{
			Number:     21,
			Repository: "markbentzjr/kyron",
		},
	}
	if got := githubProjectBacklogID(item); got != "gh-markbentzjr-kyron-21" {
		t.Fatalf("issue id = %q", got)
	}
	if got := githubProjectBacklogID(githubProjectItem{ID: "PVTI_ABC_DEF"}); got != "gh-item-pvti-abc-def" {
		t.Fatalf("draft id = %q", got)
	}
}

// graphqlItemsPageFixture builds a raw GraphQL page of Project items, one
// issue per repository name in repos, numbered from startNumber.
func graphqlItemsPageFixture(t *testing.T, repos []string, startNumber int, hasNext bool, endCursor string) string {
	t.Helper()
	nodes := make([]map[string]any, 0, len(repos))
	for i, repo := range repos {
		number := startNumber + i
		nodes = append(nodes, map[string]any{
			"id":           fmt.Sprintf("PVTI_page_%d", number),
			"status":       map[string]any{"name": "Todo"},
			"factoryStage": map[string]any{"name": "Ready"},
			"content": map[string]any{
				"__typename": "Issue",
				"id":         fmt.Sprintf("I_%d", number),
				"number":     number,
				"title":      fmt.Sprintf("Issue %d", number),
				"url":        fmt.Sprintf("https://github.com/%s/issues/%d", repo, number),
				"repository": map[string]any{"nameWithOwner": repo},
				"labels":     map[string]any{"nodes": []any{}},
			},
		})
	}
	page := map[string]any{
		"data": map[string]any{
			"repositoryOwner": map[string]any{
				"projectV2": map[string]any{
					"items": map[string]any{
						"pageInfo": map[string]any{"hasNextPage": hasNext, "endCursor": endCursor},
						"nodes":    nodes,
					},
				},
			},
		},
	}
	out, err := json.Marshal(page)
	if err != nil {
		t.Fatalf("encode graphql page: %v", err)
	}
	return string(out)
}

// A repository that appears only after the first 100 Project items must still
// land in the repository catalog; item reads must not stop at the first page.
func TestSyncGitHubBacklogCatalogsRepositoriesBeyondFirstHundredItems(t *testing.T) {
	firstPageRepos := make([]string, 0, 100)
	for i := 1; i <= 100; i++ {
		firstPageRepos = append(firstPageRepos, fmt.Sprintf("markbentzjr/repo-%d", i))
	}
	cli := &fakeGitHubCLI{
		graphqlPages: map[string]string{
			"":             graphqlItemsPageFixture(t, firstPageRepos, 1, true, "CURSOR_PAGE2"),
			"CURSOR_PAGE2": graphqlItemsPageFixture(t, []string{"late/repo"}, 101, false, ""),
		},
	}
	catalogPath := githubrepo.ProjectRepositoryCatalogPath(t.TempDir())
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{ProjectRepositoriesPath: catalogPath},
	)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}

	graphqlCalls := 0
	for _, call := range cli.calls {
		if len(call) >= 2 && call[0] == "api" && call[1] == "graphql" {
			graphqlCalls++
		}
	}
	if graphqlCalls != 2 {
		t.Fatalf("graphql calls = %d, want 2 pages", graphqlCalls)
	}

	items := decodeBacklogOutput(t, out.String())
	if len(items) != 101 {
		t.Fatalf("backlog items = %d, want 101", len(items))
	}

	repositories, err := githubrepo.ReadProjectRepositoryCatalog(catalogPath)
	if err != nil {
		t.Fatalf("read project repository catalog: %v", err)
	}
	found := false
	for _, repo := range repositories {
		if repo == "late/repo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("repository catalog missing repo appearing after item 100: %#v", repositories)
	}
}

func TestProjectItemsQueryUsesRepositoryOwnerInlineFragments(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
	); err != nil {
		t.Fatalf("sync: %v", err)
	}

	query := ""
	for _, call := range cli.calls {
		if len(call) < 2 || call[0] != "api" || call[1] != "graphql" {
			continue
		}
		for i, arg := range call {
			if arg == "-f" && i+1 < len(call) && strings.HasPrefix(call[i+1], "query=") {
				query = strings.TrimPrefix(call[i+1], "query=")
			}
		}
	}
	if query == "" {
		t.Fatalf("graphql project items query not found in calls: %#v", cli.calls)
	}
	for _, want := range []string{"repositoryOwner(login: $owner)", "... on User", "... on Organization"} {
		if !strings.Contains(query, want) {
			t.Fatalf("project items query missing %q:\n%s", want, query)
		}
	}
	for _, unwanted := range []string{"user(login: $owner)", "organization(login: $owner)"} {
		if strings.Contains(query, unwanted) {
			t.Fatalf("project items query still uses type-specific root field %q:\n%s", unwanted, query)
		}
	}
}

func assertGitHubCallExists(t *testing.T, calls [][]string, want []string) {
	t.Helper()
	for _, call := range calls {
		if len(call) != len(want) {
			continue
		}
		match := true
		for i := range want {
			if call[i] != want[i] {
				match = false
				break
			}
		}
		if match {
			return
		}
	}
	t.Fatalf("call not found: %#v\ncalls: %#v", want, calls)
}

const githubProjectOrphanAndClosedItemsFixture = `{
  "items": [
    {
      "id": "PVTI_orphan",
      "title": "Done on board, issue still open",
      "status": "Done",
      "factory Stage": "Done",
      "repository": "markbentzjr/kyron",
      "content": {
        "number": 14,
        "repository": "markbentzjr/kyron",
        "title": "Done on board, issue still open",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/kyron/issues/14",
        "state": "OPEN"
      }
    },
    {
      "id": "PVTI_closed",
      "title": "Closed issue",
      "status": "Done",
      "factory Stage": "Done",
      "repository": "closed/repo",
      "content": {
        "number": 5,
        "repository": "closed/repo",
        "title": "Closed issue",
        "type": "Issue",
        "url": "https://github.com/closed/repo/issues/5",
        "state": "CLOSED"
      }
    },
    {
      "id": "PVTI_open",
      "title": "Ordinary open item",
      "status": "Todo",
      "factory Stage": "Ready",
      "repository": "markbentzjr/kyron",
      "content": {
        "number": 20,
        "repository": "markbentzjr/kyron",
        "title": "Ordinary open item",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/kyron/issues/20",
        "state": "OPEN"
      }
    }
  ]
}`

// A Project item marked Done whose GitHub issue is still open is a legacy
// orphan: a fresh runtime has no record of its delivery, so it must come back
// as actionable backlog with reconciliation metadata instead of being dropped.
func TestSyncGitHubBacklogDoneOpenIssueIsActionableOrphan(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectOrphanAndClosedItemsFixture}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
	)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}

	var orphan map[string]any
	for _, item := range decodeBacklogOutput(t, out.String()) {
		if item["id"] == "gh-markbentzjr-kyron-14" {
			orphan = item
		}
	}
	if orphan == nil {
		t.Fatalf("Done/Open orphan missing from backlog: %q", out.String())
	}
	assertJSONValue(t, orphan, "status", "open")
	assertJSONValue(t, orphan, "issue_state", "OPEN")
	assertJSONValue(t, orphan, "project_status", "Done")
	assertJSONValue(t, orphan, "factory_stage", "Done")
	assertJSONValue(t, orphan, "issue_url", "https://github.com/markbentzjr/kyron/issues/14")
	assertJSONValue(t, orphan, "repository_url", "https://github.com/markbentzjr/kyron")
	if orphan["needs_reconciliation"] != true {
		t.Fatalf("needs_reconciliation = %#v, want true", orphan["needs_reconciliation"])
	}
}

// A closed GitHub issue is never actionable backlog, whatever the Project
// fields say. Its repository still belongs in the complete catalog.
func TestSyncGitHubBacklogSuppressesClosedIssuesAndKeepsCatalog(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectOrphanAndClosedItemsFixture}
	catalogPath := githubrepo.ProjectRepositoryCatalogPath(t.TempDir())
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{ProjectRepositoriesPath: catalogPath},
	)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}

	items := decodeBacklogOutput(t, out.String())
	if len(items) != 2 {
		t.Fatalf("backlog items = %d, want 2 (orphan + open item): %#v", len(items), items)
	}
	for _, item := range items {
		if item["issue_url"] == "https://github.com/closed/repo/issues/5" {
			t.Fatalf("closed issue was returned as backlog: %#v", item)
		}
	}

	repositories, err := githubrepo.ReadProjectRepositoryCatalog(catalogPath)
	if err != nil {
		t.Fatalf("read project repository catalog: %v", err)
	}
	if got := strings.Join(repositories, ","); got != "closed/repo,markbentzjr/kyron" {
		t.Fatalf("project repository catalog = %q, want closed/repo kept", got)
	}
}
