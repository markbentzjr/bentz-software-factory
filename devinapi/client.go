package devinapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the public Devin Cloud API base URL.
	DefaultBaseURL = "https://api.devin.ai"
	// DefaultTimeout is applied when Config.HTTPClient is nil and Config.Timeout
	// is zero. Callers can still impose shorter deadlines through context.
	DefaultTimeout = 30 * time.Second

	maxResponseBodyBytes = 10 << 20
	maxErrorBodyBytes    = 64 << 10
)

// Config configures a Devin Cloud API client.
type Config struct {
	// Token is the service user or personal access token. It is never logged or
	// included in errors by this package.
	Token string
	// OrgID is the organization ID used in all v3 organization-scoped paths.
	OrgID string
	// BaseURL defaults to DefaultBaseURL. It is configurable for tests and
	// API-compatible proxies.
	BaseURL string
	// HTTPClient is used as provided when non-nil. When nil, a client with
	// DefaultTimeout (or Timeout, when set) is constructed.
	HTTPClient *http.Client
	// Timeout is applied only when HTTPClient is nil. Zero means DefaultTimeout.
	Timeout time.Duration
	// UserAgent is optional and sent verbatim when set.
	UserAgent string
}

// String returns a token-redacted representation for logs.
func (c Config) String() string {
	return fmt.Sprintf("devinapi.Config{org_id:%s base_url:%s token:%s}", c.OrgID, c.BaseURL, redactedToken)
}

// GoString returns a token-redacted representation for %#v formatting.
func (c Config) GoString() string {
	return c.String()
}

// Client is a typed Devin Cloud REST API v3 client. It is safe for concurrent
// use because it holds no mutable request state.
type Client struct {
	token      string
	orgID      string
	baseURL    string
	httpClient *http.Client
	userAgent  string
}

// NewClient constructs a client. The token and organization ID are required.
func NewClient(config Config) (*Client, error) {
	token := strings.TrimSpace(config.Token)
	if token == "" {
		return nil, errors.New("devin api token not set")
	}
	orgID := strings.TrimSpace(config.OrgID)
	if orgID == "" {
		return nil, errors.New("devin organization id not set")
	}

	baseURL := strings.TrimSpace(config.BaseURL)
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("devin api base url invalid: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, errors.New("devin api base url scheme is not http or https")
	}
	if parsed.Host == "" {
		return nil, errors.New("devin api base url host not set")
	}
	if parsed.User != nil {
		return nil, errors.New("devin api base url contains userinfo")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("devin api base url contains query or fragment")
	}
	baseURL = strings.TrimRight(baseURL, "/")

	httpClient := config.HTTPClient
	if httpClient == nil {
		timeout := config.Timeout
		if timeout == 0 {
			timeout = DefaultTimeout
		}
		httpClient = &http.Client{Timeout: timeout}
	}

	return &Client{
		token:      token,
		orgID:      orgID,
		baseURL:    baseURL,
		httpClient: httpClient,
		userAgent:  strings.TrimSpace(config.UserAgent),
	}, nil
}

// String returns a token-redacted representation for logs.
func (c *Client) String() string {
	if c == nil {
		return "devinapi.Client<nil>"
	}
	return fmt.Sprintf("devinapi.Client{org_id:%s base_url:%s token:%s}", c.orgID, c.baseURL, redactedToken)
}

// GoString returns a token-redacted representation for %#v formatting.
func (c *Client) GoString() string {
	return c.String()
}

// CreateSession creates a new Devin session.
func (c *Client) CreateSession(ctx context.Context, request CreateSessionRequest) (*Session, error) {
	if strings.TrimSpace(request.Prompt) == "" {
		return nil, errors.New("devin session prompt not set")
	}
	var session Session
	if err := c.do(ctx, http.MethodPost, c.sessionsPath(), nil, request, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

// GetSession fetches one session by its devin- prefixed ID.
func (c *Client) GetSession(ctx context.Context, sessionID string) (*Session, error) {
	path, err := c.sessionPath(sessionID)
	if err != nil {
		return nil, err
	}
	var session Session
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

// ListSessions lists sessions with optional filters and cursor pagination.
func (c *Client) ListSessions(ctx context.Context, params ListSessionsParams) (*SessionPage, error) {
	var page SessionPage
	if err := c.do(ctx, http.MethodGet, c.sessionsPath(), params.values(), nil, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// ListMessages lists session messages chronologically with cursor pagination.
func (c *Client) ListMessages(ctx context.Context, sessionID string, params ListMessagesParams) (*MessagePage, error) {
	path, err := c.sessionPath(sessionID)
	if err != nil {
		return nil, err
	}
	var page MessagePage
	if err := c.do(ctx, http.MethodGet, path+"/messages", params.values(), nil, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// SendMessage sends a user message to a session and returns the updated session.
func (c *Client) SendMessage(ctx context.Context, sessionID string, request SendMessageRequest) (*Session, error) {
	if strings.TrimSpace(request.Message) == "" {
		return nil, errors.New("devin session message not set")
	}
	path, err := c.sessionPath(sessionID)
	if err != nil {
		return nil, err
	}
	var session Session
	if err := c.do(ctx, http.MethodPost, path+"/messages", nil, request, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

// ArchiveSession archives a session and its descendants, putting running
// sessions to sleep. It returns the updated session.
func (c *Client) ArchiveSession(ctx context.Context, sessionID string) (*Session, error) {
	path, err := c.sessionPath(sessionID)
	if err != nil {
		return nil, err
	}
	var session Session
	if err := c.do(ctx, http.MethodPost, path+"/archive", nil, nil, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

// TerminateSession terminates a session. When archive is true, the session and
// its descendants are archived at the same time. It returns the final session.
func (c *Client) TerminateSession(ctx context.Context, sessionID string, archive bool) (*Session, error) {
	path, err := c.sessionPath(sessionID)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("archive", strconv.FormatBool(archive))
	var session Session
	if err := c.do(ctx, http.MethodDelete, path, query, nil, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

func (c *Client) sessionsPath() string {
	return "/v3/organizations/" + url.PathEscape(c.orgID) + "/sessions"
}

func (c *Client) sessionPath(sessionID string) (string, error) {
	if strings.TrimSpace(sessionID) == "" {
		return "", errors.New("devin session id not set")
	}
	return c.sessionsPath() + "/" + url.PathEscape(sessionID), nil
}

func (c *Client) do(ctx context.Context, method string, path string, query url.Values, requestBody any, responseBody any) error {
	if ctx == nil {
		return errors.New("context not set")
	}

	var body io.Reader
	if requestBody != nil {
		payload, err := json.Marshal(requestBody)
		if err != nil {
			return fmt.Errorf("devin api request body could not be encoded: %w", err)
		}
		body = bytes.NewReader(payload)
	}

	requestURL := c.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, requestURL, body)
	if err != nil {
		return fmt.Errorf("devin api request could not be constructed: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return newNetworkAPIError(err, c.token)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		errorBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes+1))
		if readErr != nil {
			return newNetworkAPIError(readErr, c.token)
		}
		return newHTTPAPIError(resp.StatusCode, resp.Header.Get("Retry-After"), errorBody, c.token)
	}

	if responseBody == nil {
		return nil
	}
	responseBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes+1))
	if readErr != nil {
		return newNetworkAPIError(readErr, c.token)
	}
	if len(responseBytes) > maxResponseBodyBytes {
		return fmt.Errorf("devin api response body exceeded %d bytes", maxResponseBodyBytes)
	}
	if len(bytes.TrimSpace(responseBytes)) == 0 {
		return errors.New("devin api response body empty")
	}
	if err := json.Unmarshal(responseBytes, responseBody); err != nil {
		return fmt.Errorf("devin api response body could not be decoded: %w", err)
	}
	return nil
}

func (p ListSessionsParams) values() url.Values {
	values := url.Values{}
	addString(values, "after", p.After)
	if p.First != 0 {
		values.Set("first", strconv.Itoa(p.First))
	}
	addStrings(values, "session_ids", p.SessionIDs)
	addInt64(values, "created_after", p.CreatedAfter)
	addInt64(values, "created_before", p.CreatedBefore)
	addInt64(values, "updated_after", p.UpdatedAfter)
	addInt64(values, "updated_before", p.UpdatedBefore)
	addStrings(values, "tags", p.Tags)
	addString(values, "playbook_id", p.PlaybookID)
	addStrings(values, "skills", p.Skills)
	for _, origin := range p.Origins {
		if origin != "" {
			values.Add("origins", string(origin))
		}
	}
	addString(values, "schedule_id", p.ScheduleID)
	addStrings(values, "user_ids", p.UserIDs)
	addStrings(values, "service_user_ids", p.ServiceUserIDs)
	addStrings(values, "repo_names", p.RepoNames)
	addString(values, "category", p.Category)
	if p.IsArchived != nil {
		values.Set("is_archived", strconv.FormatBool(*p.IsArchived))
	}
	addStrings(values, "automation_ids", p.AutomationIDs)
	addString(values, "parent_session_id", p.ParentSessionID)
	addString(values, "devin_id", p.DevinID)
	return values
}

func (p ListMessagesParams) values() url.Values {
	values := url.Values{}
	addString(values, "after", p.After)
	if p.First != 0 {
		values.Set("first", strconv.Itoa(p.First))
	}
	return values
}

func addString(values url.Values, key string, value string) {
	if value != "" {
		values.Set(key, value)
	}
}

func addStrings(values url.Values, key string, items []string) {
	for _, item := range items {
		if item != "" {
			values.Add(key, item)
		}
	}
}

func addInt64(values url.Values, key string, value *int64) {
	if value != nil {
		values.Set(key, strconv.FormatInt(*value, 10))
	}
}
