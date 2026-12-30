package devinapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testToken = "cog_test_secret_token"

const sessionResponseJSON = `{
	"session_id": "devin-123",
	"url": "https://app.devin.ai/sessions/devin-123",
	"status": "running",
	"status_detail": "working",
	"org_id": "org-test",
	"user_id": "user-1",
	"service_user_id": "service-user-1",
	"created_at": 1710000000,
	"updated_at": 1710000100,
	"title": "test session",
	"tags": ["noodle", "test"],
	"is_archived": false,
	"acus_consumed": 2.5,
	"on_demand_usage": 1.25,
	"pull_requests": [{"pr_url": "https://github.com/markbentzjr/noodle/pull/1", "pr_state": "open"}],
	"structured_output": {"result": "ok"},
	"parent_session_id": "devin-parent",
	"child_session_ids": ["devin-child"],
	"playbook_id": "playbook-1",
	"devin_mode": "normal",
	"origin": "api",
	"security_profile": {"selection": "inherit", "profile_id": null},
	"skills": [{"repo_origin": "github.com/markbentzjr/noodle", "skill_name": "execute", "skill_rel_path": "skills/execute/SKILL.md"}]
}`

func newTestClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	client, err := NewClient(Config{
		Token:   testToken,
		OrgID:   "org-test",
		BaseURL: server.URL,
	})
	if err != nil {
		server.Close()
		t.Fatalf("NewClient() error = %v", err)
	}
	return client, server
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, body string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write response: %v", err)
	}
}

func ptr[T any](value T) *T {
	return &value
}

func TestNewClientValidation(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		wantErr string
	}{
		{
			name:    "missing token",
			config:  Config{OrgID: "org-test"},
			wantErr: "token not set",
		},
		{
			name:    "missing org",
			config:  Config{Token: testToken},
			wantErr: "organization id not set",
		},
		{
			name:    "bad scheme",
			config:  Config{Token: testToken, OrgID: "org-test", BaseURL: "ftp://example.com"},
			wantErr: "scheme is not http or https",
		},
		{
			name:    "userinfo rejected",
			config:  Config{Token: testToken, OrgID: "org-test", BaseURL: "https://user:password@example.com"},
			wantErr: "contains userinfo",
		},
		{
			name:    "query rejected",
			config:  Config{Token: testToken, OrgID: "org-test", BaseURL: "https://example.com?token=abc"},
			wantErr: "contains query or fragment",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(tt.config)
			if err == nil {
				t.Fatalf("NewClient() succeeded with client %v, want error", client)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("NewClient() error = %q, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestAuthorizationHeaderExactlyOnceAndClientRedaction(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("Authorization")
		if len(values) != 1 {
			t.Errorf("Authorization header count = %d, want 1", len(values))
		}
		if len(values) == 1 && values[0] != "Bearer "+testToken {
			t.Errorf("Authorization header = %q, want bearer token", values[0])
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept header = %q, want application/json", got)
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()

	if _, err := client.GetSession(context.Background(), "devin-123"); err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}

	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		formatted := fmt.Sprintf(format, client)
		if strings.Contains(formatted, testToken) {
			t.Errorf("fmt.Sprintf(%q, client) contains token: %q", format, formatted)
		}
		if !strings.Contains(formatted, redactedToken) {
			t.Errorf("fmt.Sprintf(%q, client) = %q, want redacted token marker", format, formatted)
		}
	}

	config := Config{Token: testToken, OrgID: "org-test", BaseURL: server.URL}
	if formatted := fmt.Sprintf("%#v", config); strings.Contains(formatted, testToken) || !strings.Contains(formatted, redactedToken) {
		t.Errorf("fmt.Sprintf(%%#v, config) = %q, want redacted token", formatted)
	}
}

func TestCreateSession(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/v3/organizations/org-test/sessions" {
			t.Errorf("path = %q, want create sessions path", r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode create body: %v", err)
		}
		want := map[string]any{
			"prompt":                     "implement the thing",
			"title":                      "noodle task",
			"repos":                      []any{"markbentzjr/noodle"},
			"tags":                       []any{"noodle", "cloud"},
			"playbook_id":                "playbook-1",
			"knowledge_ids":              []any{"knowledge-1"},
			"secret_ids":                 []any{"secret-1"},
			"max_acu_limit":              float64(0),
			"platform":                   "linux",
			"structured_output_schema":   map[string]any{"type": "object"},
			"structured_output_required": false,
			"bypass_approval":            true,
			"resumable":                  false,
			"memory_enabled":             false,
			"attachment_urls":            []any{"https://example.com/spec.txt"},
		}
		if !reflect.DeepEqual(body, want) {
			t.Errorf("create body = %#v, want %#v", body, want)
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()

	session, err := client.CreateSession(context.Background(), CreateSessionRequest{
		Prompt:                   "implement the thing",
		Title:                    "noodle task",
		Repos:                    []string{"markbentzjr/noodle"},
		Tags:                     []string{"noodle", "cloud"},
		PlaybookID:               "playbook-1",
		KnowledgeIDs:             []string{"knowledge-1"},
		SecretIDs:                []string{"secret-1"},
		MaxACULimit:              ptr(0),
		Platform:                 "linux",
		StructuredOutputSchema:   map[string]any{"type": "object"},
		StructuredOutputRequired: ptr(false),
		BypassApproval:           ptr(true),
		Resumable:                ptr(false),
		MemoryEnabled:            ptr(false),
		AttachmentURLs:           []string{"https://example.com/spec.txt"},
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	assertSessionShape(t, session)
}

func TestCreateSessionOmitsUnsetOptionalFields(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode create body: %v", err)
		}
		if len(body) != 1 || body["prompt"] != "minimal" {
			t.Errorf("minimal create body = %#v, want only prompt", body)
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()

	if _, err := client.CreateSession(context.Background(), CreateSessionRequest{Prompt: "minimal"}); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
}

func TestCreateSessionRequiresPrompt(t *testing.T) {
	client, err := NewClient(Config{Token: testToken, OrgID: "org-test"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.CreateSession(context.Background(), CreateSessionRequest{}); err == nil {
		t.Fatal("CreateSession() with empty prompt succeeded")
	} else if !strings.Contains(err.Error(), "prompt not set") {
		t.Fatalf("CreateSession() error = %q, want prompt failure", err)
	}
}

func TestGetSession(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/v3/organizations/org-test/sessions/devin-123" {
			t.Errorf("path = %q, want get session path", r.URL.Path)
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()

	session, err := client.GetSession(context.Background(), "devin-123")
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	assertSessionShape(t, session)
}

func TestListSessionsPaginationAndQueryEncoding(t *testing.T) {
	createdAfter := int64(1700000000)
	createdBefore := int64(1700001000)
	updatedAfter := int64(1700002000)
	updatedBefore := int64(1700003000)
	isArchived := false

	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/v3/organizations/org-test/sessions" {
			t.Errorf("path = %q, want list sessions path", r.URL.Path)
		}
		query := r.URL.Query()
		wantSingles := map[string]string{
			"after":             "cursor-1",
			"first":             "25",
			"created_after":     "1700000000",
			"created_before":    "1700001000",
			"updated_after":     "1700002000",
			"updated_before":    "1700003000",
			"playbook_id":       "playbook-1",
			"schedule_id":       "schedule-1",
			"category":          "feature_development",
			"is_archived":       "false",
			"parent_session_id": "devin-parent",
			"devin_id":          "devin-123",
		}
		for key, want := range wantSingles {
			if got := query.Get(key); got != want {
				t.Errorf("query %s = %q, want %q (raw query %q)", key, got, want, r.URL.RawQuery)
			}
		}
		wantLists := map[string][]string{
			"session_ids":      {"devin-1", "devin-2"},
			"tags":             {"noodle", "cloud"},
			"skills":           {"github.com/markbentzjr/noodle|skills/execute/SKILL.md"},
			"origins":          {"api", "cli"},
			"user_ids":         {"user-1"},
			"service_user_ids": {"service-user-1"},
			"repo_names":       {"markbentzjr/noodle"},
			"automation_ids":   {"automation-1"},
		}
		for key, want := range wantLists {
			if got := query[key]; !reflect.DeepEqual(got, want) {
				t.Errorf("query %s = %#v, want %#v (raw query %q)", key, got, want, r.URL.RawQuery)
			}
		}

		writeJSON(t, w, http.StatusOK, `{
			"items": [`+sessionResponseJSON+`],
			"has_next_page": true,
			"end_cursor": "cursor-2",
			"total": 42
		}`)
	}))
	defer server.Close()

	page, err := client.ListSessions(context.Background(), ListSessionsParams{
		After:           "cursor-1",
		First:           25,
		SessionIDs:      []string{"devin-1", "devin-2"},
		CreatedAfter:    &createdAfter,
		CreatedBefore:   &createdBefore,
		UpdatedAfter:    &updatedAfter,
		UpdatedBefore:   &updatedBefore,
		Tags:            []string{"noodle", "cloud"},
		PlaybookID:      "playbook-1",
		Skills:          []string{"github.com/markbentzjr/noodle|skills/execute/SKILL.md"},
		Origins:         []SessionOrigin{SessionOriginAPI, SessionOriginCLI},
		ScheduleID:      "schedule-1",
		UserIDs:         []string{"user-1"},
		ServiceUserIDs:  []string{"service-user-1"},
		RepoNames:       []string{"markbentzjr/noodle"},
		Category:        "feature_development",
		IsArchived:      &isArchived,
		AutomationIDs:   []string{"automation-1"},
		ParentSessionID: "devin-parent",
		DevinID:         "devin-123",
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("len(page.Items) = %d, want 1", len(page.Items))
	}
	assertSessionShape(t, &page.Items[0])
	if !page.HasNextPage {
		t.Error("page.HasNextPage = false, want true")
	}
	if page.EndCursor == nil || *page.EndCursor != "cursor-2" {
		t.Errorf("page.EndCursor = %v, want cursor-2", page.EndCursor)
	}
	if page.Total == nil || *page.Total != 42 {
		t.Errorf("page.Total = %v, want 42", page.Total)
	}
}

func TestListMessages(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/v3/organizations/org-test/sessions/devin-123/messages" {
			t.Errorf("path = %q, want list messages path", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("after") != "message-cursor" || query.Get("first") != "50" {
			t.Errorf("query = %q, want after=message-cursor and first=50", r.URL.RawQuery)
		}
		writeJSON(t, w, http.StatusOK, `{
			"items": [{
				"created_at": 1710000001,
				"event_id": "event-1",
				"message": "hello",
				"source": "user",
				"origin": "api",
				"user_id": "user-1",
				"username": "mark"
			}],
			"has_next_page": false,
			"end_cursor": null,
			"total": 1
		}`)
	}))
	defer server.Close()

	page, err := client.ListMessages(context.Background(), "devin-123", ListMessagesParams{
		After: "message-cursor",
		First: 50,
	})
	if err != nil {
		t.Fatalf("ListMessages() error = %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("len(page.Items) = %d, want 1", len(page.Items))
	}
	message := page.Items[0]
	if message.EventID != "event-1" || message.Message != "hello" || message.Source != MessageSourceUser {
		t.Errorf("message = %#v, unexpected values", message)
	}
	if message.Origin == nil || *message.Origin != "api" {
		t.Errorf("message.Origin = %v, want api", message.Origin)
	}
	if page.HasNextPage {
		t.Error("page.HasNextPage = true, want false")
	}
	if page.EndCursor != nil {
		t.Errorf("page.EndCursor = %v, want nil", *page.EndCursor)
	}
}

func TestSendMessage(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/v3/organizations/org-test/sessions/devin-123/messages" {
			t.Errorf("path = %q, want messages path", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode message body: %v", err)
		}
		want := map[string]any{
			"message":            "please continue",
			"attachment_urls":    []any{"https://example.com/log.txt"},
			"message_as_user_id": "user-1",
		}
		if !reflect.DeepEqual(body, want) {
			t.Errorf("message body = %#v, want %#v", body, want)
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()

	session, err := client.SendMessage(context.Background(), "devin-123", SendMessageRequest{
		Message:         "please continue",
		AttachmentURLs:  []string{"https://example.com/log.txt"},
		MessageAsUserID: "user-1",
	})
	if err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
	assertSessionShape(t, session)
}

func TestSendMessageRequiresMessage(t *testing.T) {
	client, err := NewClient(Config{Token: testToken, OrgID: "org-test"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.SendMessage(context.Background(), "devin-123", SendMessageRequest{}); err == nil {
		t.Fatal("SendMessage() with empty message succeeded")
	} else if !strings.Contains(err.Error(), "message not set") {
		t.Fatalf("SendMessage() error = %q, want message failure", err)
	}
}

func TestArchiveSession(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/v3/organizations/org-test/sessions/devin-123/archive" {
			t.Errorf("path = %q, want archive path", r.URL.Path)
		}
		if r.Body == nil {
			t.Error("archive request body nil")
		} else if body, _ := io.ReadAll(r.Body); len(body) != 0 {
			t.Errorf("archive request body = %q, want empty", body)
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()

	if _, err := client.ArchiveSession(context.Background(), "devin-123"); err != nil {
		t.Fatalf("ArchiveSession() error = %v", err)
	}
}

func TestTerminateSession(t *testing.T) {
	tests := []struct {
		name    string
		archive bool
	}{
		{name: "archive true", archive: true},
		{name: "archive false", archive: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete {
					t.Errorf("method = %s, want DELETE", r.Method)
				}
				if r.URL.Path != "/v3/organizations/org-test/sessions/devin-123" {
					t.Errorf("path = %q, want terminate path", r.URL.Path)
				}
				wantArchive := fmt.Sprintf("%t", tt.archive)
				if got := r.URL.Query().Get("archive"); got != wantArchive {
					t.Errorf("archive query = %q, want %q", got, wantArchive)
				}
				writeJSON(t, w, http.StatusOK, sessionResponseJSON)
			}))
			defer server.Close()

			if _, err := client.TerminateSession(context.Background(), "devin-123", tt.archive); err != nil {
				t.Fatalf("TerminateSession() error = %v", err)
			}
		})
	}
}

func TestEmptySessionIDRejectedBeforeRequest(t *testing.T) {
	client, err := NewClient(Config{Token: testToken, OrgID: "org-test"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	for name, call := range map[string]func() error{
		"get": func() error {
			_, err := client.GetSession(context.Background(), "")
			return err
		},
		"list messages": func() error {
			_, err := client.ListMessages(context.Background(), "", ListMessagesParams{})
			return err
		},
		"archive": func() error {
			_, err := client.ArchiveSession(context.Background(), "")
			return err
		},
		"terminate": func() error {
			_, err := client.TerminateSession(context.Background(), "", false)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(); err == nil {
				t.Fatal("call with empty session ID succeeded")
			} else if !strings.Contains(err.Error(), "session id not set") {
				t.Fatalf("error = %q, want session id failure", err)
			}
		})
	}
}

func TestMalformedSuccessResponse(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, `{"session_id":`)
	}))
	defer server.Close()

	_, err := client.GetSession(context.Background(), "devin-123")
	if err == nil {
		t.Fatal("GetSession() succeeded for malformed success body")
	}
	if !strings.Contains(err.Error(), "could not be decoded") {
		t.Fatalf("GetSession() error = %q, want decode failure", err)
	}
}

func TestEscapedPathSegments(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.EscapedPath(), "devin-abc%2Fdef") {
			t.Errorf("escaped path = %q, want escaped slash", r.URL.EscapedPath())
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()
	client, err := NewClient(Config{Token: testToken, OrgID: "org-test", BaseURL: server.URL})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.GetSession(context.Background(), "devin-abc/def"); err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
}

func assertSessionShape(t *testing.T, session *Session) {
	t.Helper()
	if session == nil {
		t.Fatal("session is nil")
	}
	if session.SessionID != "devin-123" {
		t.Errorf("session.SessionID = %q, want devin-123", session.SessionID)
	}
	if session.Status != SessionStatusRunning {
		t.Errorf("session.Status = %q, want running", session.Status)
	}
	if session.StatusDetail == nil || *session.StatusDetail != SessionStatusDetailWorking {
		t.Errorf("session.StatusDetail = %v, want working", session.StatusDetail)
	}
	if session.OrgID == nil || *session.OrgID != "org-test" {
		t.Errorf("session.OrgID = %v, want org-test", session.OrgID)
	}
	if session.UserID == nil || *session.UserID != "user-1" {
		t.Errorf("session.UserID = %v, want user-1", session.UserID)
	}
	if session.ServiceUserID == nil || *session.ServiceUserID != "service-user-1" {
		t.Errorf("session.ServiceUserID = %v, want service-user-1", session.ServiceUserID)
	}
	if session.CreatedAt != 1710000000 || session.UpdatedAt != 1710000100 {
		t.Errorf("session timestamps = %d/%d, unexpected", session.CreatedAt, session.UpdatedAt)
	}
	if session.Title == nil || *session.Title != "test session" {
		t.Errorf("session.Title = %v, want test session", session.Title)
	}
	if !reflect.DeepEqual(session.Tags, []string{"noodle", "test"}) {
		t.Errorf("session.Tags = %#v, unexpected", session.Tags)
	}
	if session.ACUsConsumed != 2.5 {
		t.Errorf("session.ACUsConsumed = %f, want 2.5", session.ACUsConsumed)
	}
	if session.OnDemandUsage == nil || *session.OnDemandUsage != 1.25 {
		t.Errorf("session.OnDemandUsage = %v, want 1.25", session.OnDemandUsage)
	}
	if len(session.PullRequests) != 1 || session.PullRequests[0].PRURL == "" || session.PullRequests[0].PRState == nil || *session.PullRequests[0].PRState != "open" {
		t.Errorf("session.PullRequests = %#v, unexpected", session.PullRequests)
	}
	if session.StructuredOutput["result"] != "ok" {
		t.Errorf("session.StructuredOutput = %#v, want result ok", session.StructuredOutput)
	}
	if session.ParentSessionID == nil || *session.ParentSessionID != "devin-parent" {
		t.Errorf("session.ParentSessionID = %v, want devin-parent", session.ParentSessionID)
	}
	if !reflect.DeepEqual(session.ChildSessionIDs, []string{"devin-child"}) {
		t.Errorf("session.ChildSessionIDs = %#v, unexpected", session.ChildSessionIDs)
	}
	if session.PlaybookID == nil || *session.PlaybookID != "playbook-1" {
		t.Errorf("session.PlaybookID = %v, want playbook-1", session.PlaybookID)
	}
	if session.DevinMode == nil || *session.DevinMode != DevinModeNormal {
		t.Errorf("session.DevinMode = %v, want normal", session.DevinMode)
	}
	if session.Origin == nil || *session.Origin != SessionOriginAPI {
		t.Errorf("session.Origin = %v, want api", session.Origin)
	}
	if session.SecurityProfile == nil || session.SecurityProfile.Selection != SecurityProfileSelectionInherit {
		t.Errorf("session.SecurityProfile = %#v, unexpected", session.SecurityProfile)
	}
	if len(session.Skills) != 1 || session.Skills[0].SkillName != "execute" {
		t.Errorf("session.Skills = %#v, unexpected", session.Skills)
	}
	if got := session.State(); got != StateRunning {
		t.Errorf("session.State() = %q, want running", got)
	}
}

func TestDefaultClientTimeoutConfiguration(t *testing.T) {
	client, err := NewClient(Config{Token: testToken, OrgID: "org-test"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if client.httpClient.Timeout != DefaultTimeout {
		t.Errorf("default timeout = %v, want %v", client.httpClient.Timeout, DefaultTimeout)
	}

	custom, err := NewClient(Config{Token: testToken, OrgID: "org-test", Timeout: time.Second})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if custom.httpClient.Timeout != time.Second {
		t.Errorf("custom timeout = %v, want 1s", custom.httpClient.Timeout)
	}
}

func TestUserAgentAndBaseURLPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "noodle-test/1" {
			t.Errorf("User-Agent = %q, want noodle-test/1", got)
		}
		if r.URL.Path != "/proxy/v3/organizations/org-test/sessions/devin-123" {
			t.Errorf("path = %q, want proxied base path", r.URL.Path)
		}
		writeJSON(t, w, http.StatusOK, sessionResponseJSON)
	}))
	defer server.Close()
	client, err := NewClient(Config{
		Token:     testToken,
		OrgID:     "org-test",
		BaseURL:   server.URL + "/proxy/",
		UserAgent: "noodle-test/1",
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.GetSession(context.Background(), "devin-123"); err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
}

func TestURLQueryValuesUseRepeatedArrayParameters(t *testing.T) {
	values := ListSessionsParams{
		Tags:       []string{"one", "two"},
		SessionIDs: []string{"devin-1", "devin-2"},
	}.values()
	encoded := values.Encode()
	if strings.Count(encoded, "tags=") != 2 || strings.Count(encoded, "session_ids=") != 2 {
		t.Errorf("encoded query = %q, want repeated array parameters", encoded)
	}
	if _, err := url.ParseQuery(encoded); err != nil {
		t.Fatalf("encoded query %q did not parse: %v", encoded, err)
	}
}

func TestContextCancellation(t *testing.T) {
	started := make(chan struct{})
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	_, err := client.GetSession(ctx, "devin-123")
	if err == nil {
		t.Fatal("GetSession() succeeded after cancellation")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("GetSession() error = %v, want context.Canceled", err)
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		t.Fatalf("cancellation error unexpectedly classified as APIError: %#v", apiErr)
	}
}
