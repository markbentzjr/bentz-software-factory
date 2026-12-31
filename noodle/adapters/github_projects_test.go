package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type fakeGitHubCLI struct {
	itemList  string
	project   string
	fields    string
	calls     [][]string
	failOn    string
	failError error
}

func (f *fakeGitHubCLI) Run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	joined := strings.Join(args, " ")
	if f.failOn != "" && strings.Contains(joined, f.failOn) {
		if f.failError != nil {
			return nil, f.failError
		}
		return nil, errFakeGitHubCommand{joined}
	}
	if len(args) >= 2 && args[0] == "project" && args[1] == "item-list" {
		return []byte(f.itemList), nil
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

func TestSyncGitHubProjectBacklogMapsIssueMetadata(t *testing.T) {
	cli := &fakeGitHubCLI{itemList: githubProjectItemsFixture}
	var out bytes.Buffer
	err := syncGitHubProjectBacklog(context.Background(), &out, cli, githubProjectConfig{Owner: "markbentzjr", Number: "2"})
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
		if len(call) >= 2 && call[0] == "project" && call[1] == "item-edit" {
			t.Fatalf("unknown item triggered project edit: %#v", call)
		}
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
