package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/githubrepo"
)

func TestProjectIssueBacklogIDsAreCollisionResistantForValidRepositoryNames(t *testing.T) {
	fixture := `{"items":[
		{"id":"PVTI_underscore","title":"underscore","repository":"owner/a_b","content":{"number":1,"repository":"owner/a_b","title":"underscore","type":"Issue","url":"https://github.com/owner/a_b/issues/1"}},
		{"id":"PVTI_hyphen","title":"hyphen","repository":"owner/a-b","content":{"number":1,"repository":"owner/a-b","title":"hyphen","type":"Issue","url":"https://github.com/owner/a-b/issues/1"}},
		{"id":"PVTI_dot","title":"dot","repository":"owner/a.b","content":{"number":1,"repository":"owner/a.b","title":"dot","type":"Issue","url":"https://github.com/owner/a.b/issues/1"}}
	]}`
	cli := &fakeGitHubCLI{itemList: fixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "owner", Number: "2"}, githubProjectSyncCache{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	if len(items) != 3 {
		t.Fatalf("backlog items = %d, want 3: %#v", len(items), items)
	}
	wantIDs := []string{
		"gh-project-issue-b3duZXIvYV9i-1",
		"gh-project-issue-b3duZXIvYS1i-1",
		"gh-project-issue-b3duZXIvYS5i-1",
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		id, ok := item["id"].(string)
		if !ok || id == "" {
			t.Fatalf("item has no string ID: %#v", item)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != 3 {
		t.Fatalf("repository names collided in backlog IDs: %#v", seen)
	}
	for _, want := range wantIDs {
		if _, ok := seen[want]; !ok {
			t.Fatalf("missing collision-resistant ID %q in %#v", want, seen)
		}
	}
}

func TestDuplicateProjectRowPrecedenceIsIndependentOfResponseOrder(t *testing.T) {
	rowA := `{"id":"PVTI_a","title":"Lexically first project item","factory Stage":"Ready","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"Lexically first project item","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/issues/2"}}`
	rowZ := `{"id":"PVTI_z","title":"Lexically last project item","factory Stage":"Inbox","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"Lexically last project item","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/issues/2"}}`
	fixtures := map[string]string{
		"z-first": `{"items":[` + rowZ + `,` + rowA + `]}`,
		"a-first": `{"items":[` + rowA + `,` + rowZ + `]}`,
	}
	for name, fixture := range fixtures {
		t.Run(name, func(t *testing.T) {
			cli := &fakeGitHubCLI{itemList: fixture}
			var out bytes.Buffer
			if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{}); err != nil {
				t.Fatalf("sync: %v", err)
			}
			items := decodeBacklogOutput(t, out.String())
			if len(items) != 1 {
				t.Fatalf("duplicate rows emitted %d items, want 1: %#v", len(items), items)
			}
			assertJSONValue(t, items[0], "project_item_id", "PVTI_a")
			assertJSONValue(t, items[0], "title", "Lexically first project item")
		})
	}
}

func TestMissingProjectItemIDDoesNotSuppressValidDuplicate(t *testing.T) {
	fixture := `{"items":[
		{"title":"Missing Project item ID","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"Missing Project item ID","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/issues/2"}},
		{"id":"PVTI_valid","title":"Valid duplicate","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"Valid duplicate","type":"Issue","url":"https://github.com/markbentzjr/project-dashboard/issues/2"}}
	]}`
	cli := &fakeGitHubCLI{itemList: fixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(
		context.Background(),
		&out,
		cli,
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubProjectSyncCache{},
	); err != nil {
		t.Fatalf("sync duplicate rows: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	if len(items) != 1 {
		t.Fatalf("valid duplicate was suppressed by malformed row: %#v", items)
	}
	assertJSONValue(t, items[0], "project_item_id", "PVTI_valid")
	assertJSONValue(t, items[0], "title", "Valid duplicate")
}

func TestMalformedCachedBacklogInvalidatesFallback(t *testing.T) {
	validIssueLine := `{"id":"gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2","project_item_id":"PVTI_cached","repository":"markbentzjr/project-dashboard","repository_url":"https://github.com/markbentzjr/project-dashboard","issue_number":2,"issue_url":"https://github.com/markbentzjr/project-dashboard/issues/2","url":"https://github.com/markbentzjr/project-dashboard/issues/2","content_type":"Issue"}`
	tests := []struct {
		name   string
		output string
	}{
		{name: "malformed only", output: `{"broken"` + "\n"},
		{name: "non object line", output: `null` + "\n"},
		{name: "missing item id", output: `{}` + "\n"},
		{name: "malformed plus valid", output: `{"broken"` + "\n" + validIssueLine + "\n"},
		{name: "invalid cached issue reference", output: `{"id":"bad","repository":"not a repository","issue_number":1,"content_type":"Issue"}` + "\n"},
		{name: "cached issue metadata missing type", output: `{"id":"bad","repository":"markbentzjr/project-dashboard","issue_number":2}` + "\n"},
		{name: "duplicate cached issue rows", output: validIssueLine + "\n" + validIssueLine + "\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cache := githubProjectSyncCache{
				Path: filepath.Join(t.TempDir(), "sync-cache.json"),
				TTL:  5 * time.Minute,
			}
			cache.Fingerprint = githubRepositorySyncFingerprint(
				githubProjectConfig{Owner: "markbentzjr", Number: "2"},
				githubrepo.EmptySettings(),
				githubrepo.IssueState{},
			)
			writeGitHubProjectSyncCache(cache, tc.output)
			cli := &fakeGitHubCLI{failOn: "project item-list"}
			var out bytes.Buffer
			err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, cache)
			if err == nil {
				t.Fatal("malformed cached backlog produced successful fallback")
			}
			if out.Len() != 0 {
				t.Fatalf("malformed cached backlog emitted fallback output: %q", out.String())
			}
			for _, call := range cli.calls {
				if isGitHubIssueStateQuery(call) {
					t.Fatalf("malformed cache reached upstream state lookup: %#v", call)
				}
			}
		})
	}
}

func TestMalformedCachedBacklogCanonicalConsistencyInvalidatesFallback(t *testing.T) {
	tests := []struct {
		name   string
		output string
	}{
		{
			name:   "wrong cached issue URL",
			output: `{"id":"gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2","project_item_id":"PVTI_cached","repository":"markbentzjr/project-dashboard","repository_url":"https://github.com/markbentzjr/project-dashboard","issue_number":2,"issue_url":"https://github.com/other/repo/issues/99","url":"https://github.com/other/repo/issues/99","content_type":"Issue"}` + "\n",
		},
		{
			name:   "mismatched cached issue URL fields",
			output: `{"id":"gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2","project_item_id":"PVTI_cached","repository":"markbentzjr/project-dashboard","repository_url":"https://github.com/markbentzjr/project-dashboard","issue_number":2,"issue_url":"https://github.com/markbentzjr/project-dashboard/issues/2","url":"https://github.com/other/repo/issues/2","content_type":"Issue"}` + "\n",
		},
		{
			name:   "null cached issue URL",
			output: `{"id":"gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2","project_item_id":"PVTI_cached","repository":"markbentzjr/project-dashboard","issue_number":2,"issue_url":null,"content_type":"Issue"}` + "\n",
		},
		{
			name:   "noncanonical cached issue ID",
			output: `{"id":"gh-legacy-or-corrupt-id","project_item_id":"PVTI_cached","repository":"markbentzjr/project-dashboard","repository_url":"https://github.com/markbentzjr/project-dashboard","issue_number":2,"issue_url":"https://github.com/markbentzjr/project-dashboard/issues/2","url":"https://github.com/markbentzjr/project-dashboard/issues/2","content_type":"Issue"}` + "\n",
		},
		{
			name:   "pull request type carrying an issue URL",
			output: `{"id":"gh-project-item-UFZUSV9BQkMtZGVm","project_item_id":"PVTI_ABC-def","repository":"markbentzjr/project-dashboard","repository_url":"https://github.com/markbentzjr/project-dashboard","issue_number":2,"issue_url":"https://github.com/markbentzjr/project-dashboard/issues/2","url":"https://github.com/markbentzjr/project-dashboard/issues/2","content_type":"PullRequest"}` + "\n",
		},
		{
			name:   "draft type carrying an issue URL",
			output: `{"id":"gh-project-item-UFZUSV9BQkMtZGVm","project_item_id":"PVTI_ABC-def","title":"Draft","issue_url":"https://github.com/markbentzjr/project-dashboard/issues/2","url":"https://github.com/markbentzjr/project-dashboard/issues/2","content_type":"DraftIssue"}` + "\n",
		},
		{
			name:   "pull request row in cached projection",
			output: `{"id":"gh-project-item-UFZUSV9BQkMtZGVm","project_item_id":"PVTI_ABC-def","repository":"markbentzjr/project-dashboard","repository_url":"https://github.com/markbentzjr/project-dashboard","issue_number":2,"issue_url":"https://github.com/markbentzjr/project-dashboard/pull/2","url":"https://github.com/markbentzjr/project-dashboard/pull/2","content_type":"PullRequest"}` + "\n",
		},
		{
			name:   "malformed non-issue repository metadata",
			output: `{"id":"gh-project-item-UFZUSV9BQkMtZGVm","project_item_id":"PVTI_ABC-def","repository":"not a repository","content_type":"DraftIssue"}` + "\n",
		},
		{
			name:   "lossy legacy non-issue ID",
			output: `{"id":"gh-item-pvti-abc-def","project_item_id":"PVTI_ABC-def","title":"Draft","content_type":"DraftIssue"}` + "\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cache := githubProjectSyncCache{
				Path: filepath.Join(t.TempDir(), "sync-cache.json"),
				TTL:  5 * time.Minute,
			}
			cache.Fingerprint = githubRepositorySyncFingerprint(
				githubProjectConfig{Owner: "markbentzjr", Number: "2"},
				githubrepo.EmptySettings(),
				githubrepo.IssueState{},
			)
			writeGitHubProjectSyncCache(cache, tc.output)
			cli := &fakeGitHubCLI{failOn: "project item-list"}
			var out bytes.Buffer
			err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, cache)
			if err == nil {
				t.Fatal("internally inconsistent cached backlog produced successful fallback")
			}
			if out.Len() != 0 {
				t.Fatalf("internally inconsistent cached backlog emitted fallback output: %q", out.String())
			}
			for _, call := range cli.calls {
				if isGitHubIssueStateQuery(call) {
					t.Fatalf("invalid cache reached upstream state lookup: %#v", call)
				}
			}
		})
	}
}

func TestCachedIssueRowMissingURLIsCanonicallyRepaired(t *testing.T) {
	cachedOutput := `{"id":"gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2","project_item_id":"PVTI_cached","title":"Cached issue","status":"open","factory_stage":"Ready","repository":"markbentzjr/project-dashboard","issue_number":2,"content_type":"Issue"}` + "\n"
	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
	}
	cache.Fingerprint = githubRepositorySyncFingerprint(
		githubProjectConfig{Owner: "markbentzjr", Number: "2"},
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	writeGitHubProjectSyncCache(cache, cachedOutput)
	cli := &fakeGitHubCLI{failOn: "project item-list"}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, cache); err != nil {
		t.Fatalf("sync from cache with a missing canonical issue URL: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	if len(items) != 1 {
		t.Fatalf("fallback items = %d, want 1: %#v", len(items), items)
	}
	assertJSONValue(t, items[0], "issue_url", "https://github.com/markbentzjr/project-dashboard/issues/2")
	assertJSONValue(t, items[0], "url", "https://github.com/markbentzjr/project-dashboard/issues/2")
	assertJSONValue(t, items[0], "repository_url", "https://github.com/markbentzjr/project-dashboard")
}

func TestNonIssueProjectBacklogIDsAreLosslessAndCollisionResistant(t *testing.T) {
	fixture := `{"items":[
		{"id":"PVTI_ABC-def","title":"first draft","content":{"title":"first draft","type":"DraftIssue"}},
		{"id":"PVTI_abc_def","title":"second draft","content":{"title":"second draft","type":"DraftIssue"}}
	]}`
	cli := &fakeGitHubCLI{itemList: fixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "owner", Number: "2"}, githubProjectSyncCache{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	if len(items) != 2 {
		t.Fatalf("backlog items = %d, want 2: %#v", len(items), items)
	}
	ids := map[string]string{}
	for _, item := range items {
		id, ok := item["id"].(string)
		if !ok || id == "" {
			t.Fatalf("draft item has no string ID: %#v", item)
		}
		projectItemID, _ := item["project_item_id"].(string)
		ids[id] = projectItemID
	}
	want := map[string]string{
		"gh-project-item-UFZUSV9BQkMtZGVm": "PVTI_ABC-def",
		"gh-project-item-UFZUSV9hYmNfZGVm": "PVTI_abc_def",
	}
	for wantID, wantProjectItemID := range want {
		if ids[wantID] != wantProjectItemID {
			t.Fatalf("missing lossless ID %q for %q in %#v", wantID, wantProjectItemID, ids)
		}
	}
}

func TestPullRequestProjectRowsAreIgnoredWithDocumentedWarning(t *testing.T) {
	fixture := `{"items":[
		{"id":"PVTI_pr","title":"pull request row","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"pull request row","type":"PullRequest","url":"https://github.com/markbentzjr/project-dashboard/pull/2"}},
		{"id":"PVTI_draft","title":"draft row","content":{"title":"draft row","type":"DraftIssue"}}
	]}`
	var response githubProjectItemsResponse
	if err := json.Unmarshal([]byte(fixture), &response); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	items, warnings, err := githubRepositoryBacklogItems(
		context.Background(),
		&fakeGitHubCLI{},
		response.Items,
		githubrepo.EmptySettings(),
		githubrepo.IssueState{},
	)
	if err != nil {
		t.Fatalf("build backlog items: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("backlog items = %d, want only the draft row: %#v", len(items), items)
	}
	assertJSONValue(t, items[0], "title", "draft row")
	foundWarning := false
	for _, warning := range warnings {
		if strings.Contains(warning.Error(), "PullRequest project rows are out of scope") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("PullRequest row was ignored without the documented warning: %#v", warnings)
	}

	cache := githubProjectSyncCache{Path: filepath.Join(t.TempDir(), "sync-cache.json"), TTL: 5 * time.Minute}
	cli := &fakeGitHubCLI{itemList: fixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, cache); err != nil {
		t.Fatalf("sync with an out-of-scope PullRequest row: %v", err)
	}
	cache.Fingerprint = githubRepositorySyncFingerprint(githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubrepo.EmptySettings(), githubrepo.IssueState{})
	cached, ok := readGitHubProjectSyncCache(cache)
	if !ok || cached.Output != out.String() {
		t.Fatalf("out-of-scope PullRequest warning prevented canonical output caching: ok=%v output=%q cached=%q", ok, out.String(), cached.Output)
	}
}

func TestProjectIssueWithoutURLSynthesizesCanonicalIssueURL(t *testing.T) {
	fixture := `{"items":[{"id":"PVTI_missing_url","title":"Missing URL","repository":"markbentzjr/project-dashboard","content":{"number":2,"repository":"markbentzjr/project-dashboard","title":"Missing URL","type":"Issue"}}]}`
	cli := &fakeGitHubCLI{itemList: fixture}
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}, githubProjectSyncCache{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	items := decodeBacklogOutput(t, out.String())
	if len(items) != 1 {
		t.Fatalf("backlog items = %d, want 1: %#v", len(items), items)
	}
	assertJSONValue(t, items[0], "issue_url", "https://github.com/markbentzjr/project-dashboard/issues/2")
	assertJSONValue(t, items[0], "url", "https://github.com/markbentzjr/project-dashboard/issues/2")
}

func TestProjectInventoryUsesBoundedPaginatedLimitAndFailsAtCap(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: `{"items":[]}`}
	if _, err := listGitHubProjectItems(context.Background(), cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"}); err != nil {
		t.Fatalf("list project items: %v", err)
	}
	if len(cli.calls) != 1 {
		t.Fatalf("calls = %#v, want one item-list", cli.calls)
	}
	if !isGitHubProjectItemsQuery(cli.calls[0]) || !strings.Contains(cli.calls[0][3], "items(first: 100,") {
		t.Fatalf("Project fetch does not use the bounded GraphQL pagination path: %#v", cli.calls[0])
	}

	items := make([]githubProjectItem, 1000)
	for index := range items {
		items[index].ID = "PVTI_" + strconv.Itoa(index)
	}
	encoded, err := json.Marshal(githubProjectItemsResponse{Items: items})
	if err != nil {
		t.Fatalf("encode capped response: %v", err)
	}
	cappedCLI := &fakeGitHubCLI{itemList: string(encoded)}
	cfg := githubProjectConfig{Owner: "markbentzjr", Number: "2"}
	if _, err := listGitHubProjectItems(context.Background(), cappedCLI, cfg); err == nil {
		t.Fatal("project inventory at the fetch cap succeeded instead of failing closed as potentially truncated")
	}

	cache := githubProjectSyncCache{
		Path: filepath.Join(t.TempDir(), "sync-cache.json"),
		TTL:  5 * time.Minute,
		Fingerprint: githubRepositorySyncFingerprint(
			cfg,
			githubrepo.EmptySettings(),
			githubrepo.IssueState{},
		),
	}
	writeGitHubProjectSyncCache(cache, "{\"id\":\"cached\"}\n")
	var out bytes.Buffer
	if err := syncGitHubProjectBacklogDefault(context.Background(), &out, cappedCLI, cfg, cache); err == nil {
		t.Fatal("potentially truncated project inventory succeeded through cache fallback")
	}
	if out.Len() != 0 {
		t.Fatalf("potentially truncated project inventory emitted cache fallback output: %q", out.String())
	}
}

func TestRepositoryScopeDocumentationStatesFailClosedInvariant(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "brain", "codebase", "github-project-repository-scope.md"))
	if err != nil {
		t.Fatalf("read repository-scope note: %v", err)
	}
	note := string(content)
	for _, invariant := range []string{
		"Any unconfirmed Project issue state fails the whole sync without stdout",
		"warning-only success must not be reintroduced",
	} {
		if !strings.Contains(note, invariant) {
			t.Fatalf("repository-scope note does not state %q", invariant)
		}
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

	err := completeGitHubProjectBacklogItem(context.Background(), "gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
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
	err := completeGitHubProjectBacklogItem(context.Background(), "gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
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
	err := completeGitHubProjectBacklogItem(context.Background(), "gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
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
	err := completeGitHubProjectBacklogItem(context.Background(), "gh-project-issue-bWFya2JlbnR6anIvcHJvamVjdC1kYXNoYm9hcmQ-2", cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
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
	if got := githubProjectBacklogID(item); got != "gh-project-issue-bWFya2JlbnR6anIva3lyb24-21" {
		t.Fatalf("issue id = %q", got)
	}
	if got := githubProjectBacklogID(githubProjectItem{ID: "PVTI_ABC_DEF"}); got != "gh-project-item-UFZUSV9BQkNfREVG" {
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
		if isGitHubProjectItemsQuery(call) {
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
		if !isGitHubProjectItemsQuery(call) {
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
	cli := &fakeGitHubCLI{
		itemList:    githubProjectOrphanAndClosedItemsFixture,
		issueStates: map[string]string{"closed/repo#5": "CLOSED"},
	}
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
		if item["id"] == "gh-project-issue-bWFya2JlbnR6anIva3lyb24-14" {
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
	cli := &fakeGitHubCLI{
		itemList:    githubProjectOrphanAndClosedItemsFixture,
		issueStates: map[string]string{"closed/repo#5": "CLOSED"},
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
