package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/githubrepo"
)

type fakeGitHubCLI struct {
	itemList            string
	graphqlPages        map[string]string
	issues              string
	project             string
	fields              string
	permission          string
	issueState          string
	calls               [][]string
	failOn              string
	failError           error
	issueStates         map[string]string
	failStateRepository string
	issueStateRawOutput string
	issueStateRawError  error
}

type githubProjectItemsResponse struct {
	Items []githubProjectItem `json:"items"`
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
	isProjectItemsQuery := isItemsQuery && strings.Contains(joined, "repositoryOwner(login:")
	isIssuesQuery := len(args) >= 2 && args[0] == "api" && strings.Contains(joined, "repos/") && strings.Contains(joined, "/issues?")
	if f.failOn != "" && (strings.Contains(joined, f.failOn) ||
		(isProjectItemsQuery && (f.failOn == "item-list" || f.failOn == "project item-list"))) {
		if f.failError != nil {
			return nil, f.failError
		}
		return nil, errFakeGitHubCommand{joined}
	}
	if len(args) >= 4 && args[0] == "api" && args[1] == "graphql" && args[2] == "-f" {
		if strings.Contains(args[3], "issue0: issue(") {
			if f.issueStateRawOutput != "" || f.issueStateRawError != nil {
				return []byte(f.issueStateRawOutput), f.issueStateRawError
			}
			return f.issueStateResponse(args[3])
		}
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

func isGitHubIssueStateQuery(call []string) bool {
	if len(call) < 4 || call[0] != "api" || call[1] != "graphql" {
		return false
	}
	for _, arg := range call {
		if strings.HasPrefix(arg, "query=") && strings.Contains(arg, "issue0: issue(") {
			return true
		}
	}
	return false
}

func isGitHubProjectItemsQuery(call []string) bool {
	if len(call) < 4 || call[0] != "api" || call[1] != "graphql" {
		return false
	}
	for _, arg := range call {
		if strings.HasPrefix(arg, "query=") && strings.Contains(arg, "repositoryOwner(login:") {
			return true
		}
	}
	return false
}

func (f *fakeGitHubCLI) issueStateResponse(queryArg string) ([]byte, error) {
	query := strings.TrimPrefix(queryArg, "query=")
	repositoryMatch := regexp.MustCompile(`repository\(owner: "([^"]+)", name: "([^"]+)"\)`).FindStringSubmatch(query)
	if len(repositoryMatch) != 3 {
		return nil, errFakeGitHubCommand{"invalid issue-state query"}
	}
	repository := repositoryMatch[1] + "/" + repositoryMatch[2]
	if f.failStateRepository == repository {
		return nil, errFakeGitHubCommand{"issue-state access failed for " + repository}
	}
	issueMatches := regexp.MustCompile(`issue(\d+): issue\(number: (\d+)\)`).FindAllStringSubmatch(query, -1)
	response := map[string]any{"data": map[string]any{"repository": make(map[string]any)}}
	repositoryData := response["data"].(map[string]any)["repository"].(map[string]any)
	for _, match := range issueMatches {
		number := match[2]
		state := "OPEN"
		if configured := f.issueStates[repository+"#"+number]; configured != "" {
			state = configured
		}
		repositoryData["issue"+match[1]] = map[string]string{"state": state}
	}
	return json.Marshal(response)
}

type errFakeGitHubCommand struct{ command string }

func (e errFakeGitHubCommand) Error() string { return "fake gh failure: " + e.command }

const realGitHubIssueStatesCLIOutput = `{"data":{"repository":{"issue0":{"state":"CLOSED"},"issue1":{"state":"CLOSED"}}}}`

const realGitHubPartialIssueStatesCLIOutput = `{"data":{"repository":{"issue0":{"state":"CLOSED"},"issue1":null}},"errors":[{"type":"NOT_FOUND","path":["repository","issue1"],"locations":[{"line":1,"column":95}],"message":"Could not resolve to an Issue with the number of 99999."}]}`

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

const realGitHubPartialOpenIssueStatesCLIOutput = `{"data":{"repository":{"issue0":{"state":"OPEN"},"issue1":null}},"errors":[{"type":"NOT_FOUND","path":["repository","issue1"],"message":"Could not resolve to an Issue with the number of 3."}]}`

const githubProjectTwoIssueItemsFixture = `{
  "items": [
    {
      "id": "PVTI_open",
      "title": "Open issue",
      "repository": "markbentzjr/project-dashboard",
      "content": {
        "number": 2,
        "repository": "markbentzjr/project-dashboard",
        "title": "Open issue",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/project-dashboard/issues/2"
      }
    },
    {
      "id": "PVTI_unconfirmed",
      "title": "Unconfirmed issue",
      "repository": "markbentzjr/project-dashboard",
      "content": {
        "number": 3,
        "repository": "markbentzjr/project-dashboard",
        "title": "Unconfirmed issue",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/project-dashboard/issues/3"
      }
    }
  ]
}`

const githubProjectDuplicateIssueItemsFixture = `{
  "items": [
    {
      "id": "PVTI_first_copy",
      "title": "First copy",
      "repository": "markbentzjr/project-dashboard",
      "content": {
        "number": 2,
        "repository": "markbentzjr/project-dashboard",
        "title": "First copy",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/project-dashboard/issues/2"
      }
    },
    {
      "id": "PVTI_second_copy",
      "title": "Second copy",
      "repository": "markbentzjr/project-dashboard",
      "content": {
        "number": 2,
        "repository": "markbentzjr/project-dashboard",
        "title": "Second copy",
        "type": "Issue",
        "url": "https://github.com/markbentzjr/project-dashboard/issues/2"
      }
    }
  ]
}`

const githubProjectRepositoryMismatchFixture = `{
  "items": [
    {
      "id": "PVTI_repo_mismatch",
      "title": "Repository mismatch probe",
      "repository": "markbentzjr/project-dashboard",
      "content": {
        "number": 2,
        "repository": "other/repo",
        "title": "Repository mismatch probe",
        "type": "Issue",
        "url": "https://github.com/other/repo/issues/2"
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

func TestLookupGitHubIssueStatesDecodesRealGHCLIOutput(t *testing.T) {
	references := []githubIssueReference{
		makeIssueReference(t, "markbentzjr/kyron", 13),
		makeIssueReference(t, "markbentzjr/kyron", 14),
	}
	cli := &fakeGitHubCLI{issueStateRawOutput: realGitHubIssueStatesCLIOutput}

	states, warnings := lookupGitHubIssueStates(context.Background(), cli, references)
	if len(warnings) != 0 {
		t.Fatalf("state lookup warnings = %#v, want none", warnings)
	}
	for _, reference := range references {
		if states[reference.ID] != "CLOSED" {
			t.Fatalf("state for %s = %q, want CLOSED; states %#v", reference.ID, states[reference.ID], states)
		}
	}
}

func TestLookupGitHubIssueStatesPreservesPartialGHCLIOutput(t *testing.T) {
	references := []githubIssueReference{
		makeIssueReference(t, "markbentzjr/kyron", 13),
		makeIssueReference(t, "markbentzjr/kyron", 99999),
	}
	cli := &fakeGitHubCLI{
		issueStateRawOutput: realGitHubPartialIssueStatesCLIOutput,
		issueStateRawError:  errFakeGitHubCommand{"graphql partial failure"},
	}

	states, warnings := lookupGitHubIssueStates(context.Background(), cli, references)
	if states[references[0].ID] != "CLOSED" {
		t.Fatalf("valid issue state = %q, want CLOSED; states %#v", states[references[0].ID], states)
	}
	if _, exists := states[references[1].ID]; exists {
		t.Fatalf("missing issue received a state: %#v", states)
	}
	if len(warnings) == 0 {
		t.Fatal("partial state lookup did not report warnings")
	}
	var partialWarning, missingWarning bool
	for _, warning := range warnings {
		if strings.Contains(warning.Error(), "partial issue-state results") {
			partialWarning = true
		}
		if strings.Contains(warning.Error(), "upstream state is unavailable") {
			missingWarning = true
		}
	}
	if !partialWarning || !missingWarning {
		t.Fatalf("partial state lookup warnings = %#v, want partial-result and missing-issue warnings", warnings)
	}
}

func TestNumberedIssueBackedProjectItemMissingTypeIsSkippedWithWarning(t *testing.T) {
	projectItems := []githubProjectItem{{
		ID:         "PVTI_missing_type",
		Title:      "Missing type",
		Repository: "markbentzjr/project-dashboard",
		Content: githubProjectContent{
			Number:     11,
			Repository: "markbentzjr/project-dashboard",
			Title:      "Missing type",
			URL:        "https://github.com/markbentzjr/project-dashboard/issues/11",
		},
	}}
	cli := &fakeGitHubCLI{}

	items, warnings, verificationErr := githubRepositoryBacklogItems(
		context.Background(),
		cli,
		projectItems,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	if verificationErr != nil {
		t.Fatalf("invalid reference produced an upstream verification error: %v", verificationErr)
	}
	if len(items) != 0 {
		t.Fatalf("numbered issue-backed item without content.type remained actionable: %#v", items)
	}
	if len(warnings) == 0 {
		t.Fatal("numbered issue-backed item without content.type did not produce a warning")
	}
	var typeWarning bool
	for _, warning := range warnings {
		if strings.Contains(warning.Error(), "content.type") || strings.Contains(warning.Error(), "content type") {
			typeWarning = true
		}
	}
	if !typeWarning {
		t.Fatalf("warnings = %#v, want a content type warning", warnings)
	}
}

func TestLookupGitHubIssueStatesBatchBoundaries(t *testing.T) {
	for _, size := range []int{0, 1, 50, 51} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			references := makeIssueReferences(t, "markbentzjr/project-dashboard", size)
			cli := &fakeGitHubCLI{}
			states, warnings := lookupGitHubIssueStates(context.Background(), cli, references)
			if len(warnings) != 0 {
				t.Fatalf("state lookup warnings = %#v, want none", warnings)
			}
			if len(states) != size {
				t.Fatalf("states = %d, want %d", len(states), size)
			}
			graphqlCalls := 0
			for _, call := range cli.calls {
				if len(call) >= 2 && call[0] == "api" && call[1] == "graphql" {
					graphqlCalls++
				}
			}
			wantCalls := 0
			if size > 0 {
				wantCalls = (size + githubIssueStateBatchSize - 1) / githubIssueStateBatchSize
			}
			if graphqlCalls != wantCalls {
				t.Fatalf("graphql calls = %d, want %d", graphqlCalls, wantCalls)
			}
		})
	}
}

func mustDecodeProjectItems(t *testing.T, fixture string) []githubProjectItem {
	t.Helper()
	var response githubProjectItemsResponse
	if err := json.Unmarshal([]byte(fixture), &response); err != nil {
		t.Fatalf("decode Project items fixture: %v", err)
	}
	return response.Items
}

func makeIssueReferences(t *testing.T, repository string, count int) []githubIssueReference {
	t.Helper()
	references := make([]githubIssueReference, 0, count)
	for number := 1; number <= count; number++ {
		references = append(references, makeIssueReference(t, repository, number))
	}
	return references
}

func makeIssueReference(t *testing.T, repository string, number int) githubIssueReference {
	t.Helper()
	id, err := githubrepo.IssueID(repository, number)
	if err != nil {
		t.Fatalf("issue ID: %v", err)
	}
	return githubIssueReference{ID: id, Repository: repository, Number: number}
}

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

	assertJSONValue(t, item, "id", "gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2")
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

func TestSyncOmitsClosedUpstreamProjectIssue(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList: githubProjectItemsFixture,
		issueStates: map[string]string{
			"markbentzjr/project-dashboard#2": "CLOSED",
		},
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if items := decodeBacklogOutput(t, out.String()); len(items) != 0 {
		t.Fatalf("closed upstream issue remained in actionable backlog: %#v", items)
	}
}

func TestSyncKeepsOpenUpstreamProjectIssueActionable(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	if len(items) != 1 {
		t.Fatalf("backlog items = %#v, want one open issue", items)
	}
	assertJSONValue(t, items[0], "status", "open")
	assertJSONValue(t, items[0], "factory_stage", "Ready")
}

func TestSyncFailsClosedWhenUpstreamStateLookupFails(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList:            githubProjectItemsFixture,
		failStateRepository: "markbentzjr/project-dashboard",
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{})
	if err == nil {
		t.Fatal("sync succeeded with unconfirmed upstream issue state")
	}
	if out.Len() != 0 {
		t.Fatalf("unconfirmed upstream issue state emitted backlog output: %q", out.String())
	}
}

func TestIssueURLOnDraftWithoutNumberIsNotEmitted(t *testing.T) {
	fixture := `{"items":[{
		"id":"PVTI_malformed",
		"title":"Draft carrying an issue URL",
		"repository":"markbentzjr/project-dashboard",
		"content":{
			"title":"Draft carrying an issue URL",
			"type":"DraftIssue",
			"url":"https://github.com/markbentzjr/project-dashboard/issues/7"
		}
	}]}`
	cli := &fakeGitHubCLI{itemList: fixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
	); err != nil {
		t.Fatalf("sync malformed issue-like row: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("malformed issue-like row was emitted: %q", out.String())
	}
	for _, call := range cli.calls {
		if isGitHubIssueStateQuery(call) {
			t.Fatalf("malformed issue-like row reached state lookup: %#v", call)
		}
	}
}

func TestSyncFailsClosedWhenPartialUpstreamStateOutputLeavesIssueUnconfirmed(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList:            githubProjectTwoIssueItemsFixture,
		issueStateRawOutput: realGitHubPartialOpenIssueStatesCLIOutput,
		issueStateRawError:  errFakeGitHubCommand{"graphql partial failure"},
	}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{})
	if err == nil {
		t.Fatal("sync succeeded with a partial upstream issue-state response")
	}
	if out.Len() != 0 {
		t.Fatalf("partial upstream issue-state response emitted backlog output: %q", out.String())
	}
}

func TestSyncEmptyProjectBacklogIsLegitimateEmptyOutput(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: `{"items":[]}`}
	var out bytes.Buffer
	err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{})
	if err != nil {
		t.Fatalf("legitimate empty backlog returned an error: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("legitimate empty backlog emitted output: %q", out.String())
	}
	for _, call := range cli.calls {
		if isGitHubIssueStateQuery(call) {
			t.Fatalf("empty Project backlog still queried upstream issue state: %#v", call)
		}
	}
}

func TestVerifiedEmptySuccessfulOutputRoundTripsThroughCacheFallback(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cli := &fakeGitHubCLI{itemList: `{"items":[]}`}
	cfg := githubProjectConfig{Owner: "markbentzjr", Number: "2"}

	var first bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &first, cli, cfg, cache); err != nil {
		t.Fatalf("first empty sync: %v", err)
	}
	if first.Len() != 0 {
		t.Fatalf("first empty sync emitted output: %q", first.String())
	}
	content, err := os.ReadFile(cache.Path)
	if err != nil {
		t.Fatalf("verified empty sync was not cached: %v", err)
	}
	var cached githubProjectSyncCacheFile
	if err := json.Unmarshal(content, &cached); err != nil {
		t.Fatalf("parse empty sync cache: %v", err)
	}
	if !cached.HasOutput || cached.Output != "" {
		t.Fatalf("cached empty output = %#v, want present empty output", cached)
	}

	cli.failOn = "project item-list"
	var fallback bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &fallback, cli, cfg, cache); err != nil {
		t.Fatalf("verified empty cache fallback: %v", err)
	}
	if fallback.Len() != 0 {
		t.Fatalf("verified empty cache fallback emitted output: %q", fallback.String())
	}
	for _, call := range cli.calls {
		if isGitHubIssueStateQuery(call) {
			t.Fatalf("verified empty cache fallback queried upstream issue state: %#v", call)
		}
	}
}

func TestSyncDeduplicatesRepeatedProjectRowsForStateLookup(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectDuplicateIssueItemsFixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	graphqlCalls := 0
	for _, call := range cli.calls {
		if isGitHubIssueStateQuery(call) {
			graphqlCalls++
			aliases := strings.Count(call[3], ": issue(number:")
			if aliases != 1 {
				t.Fatalf("duplicate Project rows produced %d state aliases, want 1: %s", aliases, call[3])
			}
		}
	}
	if graphqlCalls != 1 {
		t.Fatalf("graphql calls = %d, want 1", graphqlCalls)
	}
}

func TestSyncSkipsTopLevelContentRepositoryMismatchBeforeStateLookup(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectRepositoryMismatchFixture}

	items, warnings, verificationErr := githubRepositoryBacklogItems(
		context.Background(),
		cli,
		mustDecodeProjectItems(t, githubProjectRepositoryMismatchFixture),
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	if verificationErr != nil {
		t.Fatalf("repository mismatch produced an upstream verification error: %v", verificationErr)
	}
	if len(items) != 0 {
		t.Fatalf("repository mismatch remained actionable: %#v", items)
	}
	var mismatchWarning bool
	for _, warning := range warnings {
		if strings.Contains(warning.Error(), "repository") && strings.Contains(warning.Error(), "mismatch") {
			mismatchWarning = true
		}
	}
	if !mismatchWarning {
		t.Fatalf("warnings = %#v, want a repository mismatch warning", warnings)
	}
	for _, call := range cli.calls {
		if len(call) >= 2 && call[0] == "api" && call[1] == "graphql" {
			t.Fatalf("repository mismatch reached upstream state lookup: %#v", call)
		}
	}
}

func TestSyncDeduplicatesRepeatedProjectRowsForEmission(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectDuplicateIssueItemsFixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	if len(items) != 1 {
		t.Fatalf("duplicate Project rows emitted %d actionable items, want 1: %#v", len(items), items)
	}
	assertJSONValue(t, items[0], "id", "gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2")
	assertJSONValue(t, items[0], "project_item_id", "PVTI_first_copy")
	assertJSONValue(t, items[0], "title", "First copy")
}

func TestSyncFailsClosedForInvalidProjectIssueReferences(t *testing.T) {
	tests := []struct {
		name     string
		itemList string
	}{
		{
			name:     "missing project item id",
			itemList: `{"items":[{"title":"Missing project item id","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"Missing project item id","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/issues/2"}}]}`,
		},
		{
			name:     "missing repository",
			itemList: `{"items":[{"id":"PVTI_missing_repo","title":"Missing repository","content":{"number":11,"title":"Missing repository","type":"Issue","url":"https://github.com/unknown/unknown/issues/11"}}]}`,
		},
		{
			name:     "invalid issue number",
			itemList: `{"items":[{"id":"PVTI_invalid_number","title":"Invalid issue number","repository":"markbentzjr/project-dashboard","content":{"number":0,"repository":"markbentzjr/project-dashboard","title":"Invalid issue number","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/issues/0"}}]}`,
		},
		{
			name:     "url repository mismatch",
			itemList: `{"items":[{"id":"PVTI_url_repo_mismatch","title":"URL repository mismatch","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"URL repository mismatch","type":"Issue","url":"https://github.com/other/repo/issues/2"}}]}`,
		},
		{
			name:     "url number mismatch",
			itemList: `{"items":[{"id":"PVTI_url_number_mismatch","title":"URL number mismatch","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"URL number mismatch","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/issues/99"}}]}`,
		},
		{
			name:     "malformed url",
			itemList: `{"items":[{"id":"PVTI_malformed_url","title":"Malformed URL","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"Malformed URL","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/pull/2"}}]}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cli := &fakeGitHubCLI{itemList: tc.itemList}
			var out bytes.Buffer
			err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{})
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if items := decodeBacklogOutput(t, out.String()); len(items) != 0 {
				t.Fatalf("invalid project issue reference remained actionable: %#v", items)
			}
		})
	}
}

func TestSyncFailsClosedWhenAnyProjectRepositoryIssueStateLookupFails(t *testing.T) {
	cli := &fakeGitHubCLI{
		itemList:            githubProjectItemsWithRepositoriesFixture,
		failStateRepository: "contributor/repo",
	}
	settings := githubrepo.Settings{
		ExcludedProjectRepositories: []string{"blocked/repo"},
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
	if err == nil {
		t.Fatal("sync succeeded even though one repository issue-state lookup failed")
	}
	if out.Len() != 0 {
		t.Fatalf("partial upstream verification emitted backlog output: %q", out.String())
	}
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
	if _, exists := ids["gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-4"]; !exists {
		t.Fatal("unconfigured Project board repository should remain included")
	}
	if _, exists := ids["gh-project-issue-Y29udHJpYnV0b3IvcmVwbw-7"]; !exists {
		t.Fatal("Project board item for linked repo should be kept")
	}
	assertJSONValue(t, ids["gh-project-issue-Y29udHJpYnV0b3IvcmVwbw-7"], "repository_url", "https://github.com/contributor/repo")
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
	if len(cli.calls) != 5 {
		t.Fatalf("GitHub calls = %#v, want repository access check, Project item-list, two batched issue-state lookups, and linked issue scan", cli.calls)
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
	if len(cli.calls) < 2 || cli.calls[0][0] != "repo" || cli.calls[0][1] != "view" ||
		cli.calls[1][0] != "api" || cli.calls[1][1] != "graphql" {
		t.Fatalf("GitHub calls after permission revocation = %#v, want access check before GraphQL Project read", cli.calls)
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
	if len(cli.calls) != 4 {
		t.Fatalf("gh calls = %d, want 2 project fetches and 2 batched state lookups: %#v", len(cli.calls), cli.calls)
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

func TestSyncGitHubProjectBacklogUsesCacheOnlyAfterProjectFetchFailure(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cache.Fingerprint = githubRepositorySyncFingerprint(
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	cachedOutput := "{\"id\":\"gh-project-item-UFZUSV9jYWNoZWRfZHJhZnQ\",\"project_item_id\":\"PVTI_cached_draft\",\"title\":\"Cached draft\",\"content_type\":\"DraftIssue\"}\n"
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
	if len(cli.calls) != 1 || !isGitHubProjectItemsQuery(cli.calls[0]) {
		t.Fatalf("cache fallback calls = %#v, want one failed GraphQL Project fetch", cli.calls)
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
	if len(cli.calls) != 2 {
		t.Fatalf("gh calls = %d, want project fetch and batched issue-state lookup", len(cli.calls))
	}
}

func TestGitHubProjectCacheFingerprintCoversSerializedOutput(t *testing.T) {
	cache := githubProjectSyncCache{
		Path:        filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:         time.Minute,
		Fingerprint: "current-scope",
	}
	writeGitHubProjectSyncCache(cache, "{\"id\":\"original\"}\n")
	content, err := os.ReadFile(cache.Path)
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	var cached githubProjectSyncCacheFile
	if err := json.Unmarshal(content, &cached); err != nil {
		t.Fatalf("parse cache: %v", err)
	}
	cached.Output = "{\"id\":\"changed\"}\n"
	content, err = json.Marshal(cached)
	if err != nil {
		t.Fatalf("encode modified cache: %v", err)
	}
	if err := os.WriteFile(cache.Path, content, 0o600); err != nil {
		t.Fatalf("write modified cache: %v", err)
	}
	if _, ok := readGitHubProjectSyncCache(cache); ok {
		t.Fatal("cache output changed without invalidating its fingerprint")
	}
}

func TestSyncGitHubProjectBacklogDoesNotUseExpiredCacheFallback(t *testing.T) {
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
	if err == nil {
		t.Fatal("sync succeeded from an expired cache")
	}
	if out.Len() != 0 {
		t.Fatalf("expired cached backlog was emitted: %q", out.String())
	}
	if len(cli.calls) != 1 {
		t.Fatalf("gh calls = %d, want 1: %#v", len(cli.calls), cli.calls)
	}
}

func TestGitHubProjectCacheFallbackAgeHasFixedMaximum(t *testing.T) {
	cache := githubProjectSyncCache{TTL: time.Hour}
	cached := githubProjectSyncCacheFile{FetchedAt: time.Now().Add(-maxGitHubProjectCacheFallbackAge - time.Second)}
	if withinGitHubProjectCacheFallbackAge(cache, cached) {
		t.Fatal("cache fallback exceeded the fixed maximum age")
	}
}

func TestCacheFallbackFailsWhenNoCachedIssueStatesCanBeConfirmed(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	cfg := githubProjectConfig{Owner: "markbentzjr", Number: "2"}
	var first bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&first,
		cli,
		cfg,
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	if len(decodeBacklogOutput(t, first.String())) != 1 {
		t.Fatalf("initial sync did not cache the open issue: %q", first.String())
	}

	cli.failOn = "project item-list"
	cli.failStateRepository = "markbentzjr/project-dashboard"
	var fallback bytes.Buffer
	err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&fallback,
		cli,
		cfg,
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	if err == nil {
		t.Fatal("cache fallback succeeded even though no cached issue states could be confirmed")
	}
	if fallback.Len() != 0 {
		t.Fatalf("unconfirmed cached backlog was emitted during outage: %q", fallback.String())
	}
}

func TestCacheFallbackFailsWhenAnyCachedIssueStateCannotBeConfirmed(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cli := &fakeGitHubCLI{itemList: githubProjectTwoIssueItemsFixture}
	cfg := githubProjectConfig{Owner: "markbentzjr", Number: "2"}
	var first bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&first,
		cli,
		cfg,
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	if len(decodeBacklogOutput(t, first.String())) != 2 {
		t.Fatalf("initial sync did not cache both open issues: %q", first.String())
	}

	cli.failOn = "project item-list"
	cli.issueStateRawOutput = realGitHubPartialOpenIssueStatesCLIOutput
	cli.issueStateRawError = errFakeGitHubCommand{"graphql partial failure"}
	var fallback bytes.Buffer
	err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&fallback,
		cli,
		cfg,
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	if err == nil {
		t.Fatal("cache fallback succeeded with a partially confirmed cached backlog")
	}
	if fallback.Len() != 0 {
		t.Fatalf("partially confirmed cache fallback emitted backlog output: %q", fallback.String())
	}
}

func TestClosedProjectIssueIsRemovedFromCacheFallback(t *testing.T) {
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	cfg := githubProjectConfig{Owner: "markbentzjr", Number: "2"}
	var first bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&first,
		cli,
		cfg,
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	if len(decodeBacklogOutput(t, first.String())) != 1 {
		t.Fatalf("initial sync did not cache the open issue: %q", first.String())
	}

	cli.failOn = "project item-list"
	cli.issueStates = map[string]string{"markbentzjr/project-dashboard#2": "CLOSED"}
	var fallback bytes.Buffer
	if err := syncGitHubProjectBacklogWithSettings(
		context.Background(),
		&fallback,
		cli,
		cfg,
		cache,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	); err != nil {
		t.Fatalf("sync with cache fallback: %v", err)
	}
	if items := decodeBacklogOutput(t, fallback.String()); len(items) != 0 {
		t.Fatalf("closed issue reappeared from cache fallback: %#v", items)
	}
}
