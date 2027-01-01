package devinapi

// SessionStatus is the coarse lifecycle state returned by the Devin API.
type SessionStatus string

const (
	SessionStatusNew       SessionStatus = "new"
	SessionStatusClaimed   SessionStatus = "claimed"
	SessionStatusRunning   SessionStatus = "running"
	SessionStatusExit      SessionStatus = "exit"
	SessionStatusError     SessionStatus = "error"
	SessionStatusSuspended SessionStatus = "suspended"
	SessionStatusResuming  SessionStatus = "resuming"
)

// SessionStatusDetail is the API's finer-grained explanation of Status.
type SessionStatusDetail string

const (
	SessionStatusDetailWorking                   SessionStatusDetail = "working"
	SessionStatusDetailWaitingForUser            SessionStatusDetail = "waiting_for_user"
	SessionStatusDetailWaitingForApproval        SessionStatusDetail = "waiting_for_approval"
	SessionStatusDetailFinished                  SessionStatusDetail = "finished"
	SessionStatusDetailInactivity                SessionStatusDetail = "inactivity"
	SessionStatusDetailUserRequest               SessionStatusDetail = "user_request"
	SessionStatusDetailUsageLimitExceeded        SessionStatusDetail = "usage_limit_exceeded"
	SessionStatusDetailOutOfCredits              SessionStatusDetail = "out_of_credits"
	SessionStatusDetailOutOfQuota                SessionStatusDetail = "out_of_quota"
	SessionStatusDetailNoQuotaAllocation         SessionStatusDetail = "no_quota_allocation"
	SessionStatusDetailPaymentDeclined           SessionStatusDetail = "payment_declined"
	SessionStatusDetailOrgUsageLimitExceeded     SessionStatusDetail = "org_usage_limit_exceeded"
	SessionStatusDetailUserUsageLimitExceeded    SessionStatusDetail = "user_usage_limit_exceeded"
	SessionStatusDetailTotalSessionLimitExceeded SessionStatusDetail = "total_session_limit_exceeded"
	SessionStatusDetailContractExpired           SessionStatusDetail = "contract_expired"
	SessionStatusDetailError                     SessionStatusDetail = "error"
)

// DevinMode is the agent execution mode reported for a session.
type DevinMode string

const (
	DevinModeNormal     DevinMode = "normal"
	DevinModeFast       DevinMode = "fast"
	DevinModeFusion     DevinMode = "fusion"
	DevinModeLite       DevinMode = "lite"
	DevinModeUltra      DevinMode = "ultra"
	DevinModeFastUltra  DevinMode = "fast-ultra"
	DevinModeSWE2Medium DevinMode = "swe-2-medium"
	DevinModeSWE2High   DevinMode = "swe-2-high"
	DevinModeSWE2Max    DevinMode = "swe-2-max"
)

// SessionOrigin identifies where a session was created.
type SessionOrigin string

const (
	SessionOriginWebapp     SessionOrigin = "webapp"
	SessionOriginSlack      SessionOrigin = "slack"
	SessionOriginTeams      SessionOrigin = "teams"
	SessionOriginAPI        SessionOrigin = "api"
	SessionOriginLinear     SessionOrigin = "linear"
	SessionOriginJira       SessionOrigin = "jira"
	SessionOriginAutomation SessionOrigin = "automation"
	SessionOriginCLI        SessionOrigin = "cli"
	SessionOriginDesktop    SessionOrigin = "desktop"
	SessionOriginCodeScan   SessionOrigin = "code_scan"
	SessionOriginOther      SessionOrigin = "other"
)

// SecurityProfileSelection is the session's own security-profile binding kind.
type SecurityProfileSelection string

const (
	SecurityProfileSelectionInherit SecurityProfileSelection = "inherit"
	SecurityProfileSelectionNone    SecurityProfileSelection = "none"
	SecurityProfileSelectionProfile SecurityProfileSelection = "profile"
)

// PullRequest is a pull request associated with a session.
type PullRequest struct {
	PRURL   string  `json:"pr_url"`
	PRState *string `json:"pr_state"`
}

// SecurityProfile is the security profile binding reported for a session.
type SecurityProfile struct {
	Selection SecurityProfileSelection `json:"selection"`
	ProfileID *string                  `json:"profile_id"`
}

// SessionSkill identifies a skill used by a session.
type SessionSkill struct {
	RepoOrigin   string `json:"repo_origin"`
	SkillName    string `json:"skill_name"`
	SkillRelPath string `json:"skill_rel_path"`
}

// Session is the typed representation of the v3 SessionResponse object.
// Timestamp fields are Unix seconds. Nullable API fields are pointers.
type Session struct {
	SessionID        string               `json:"session_id"`
	URL              string               `json:"url"`
	Status           SessionStatus        `json:"status"`
	StatusDetail     *SessionStatusDetail `json:"status_detail"`
	OrgID            *string              `json:"org_id"`
	UserID           *string              `json:"user_id"`
	ServiceUserID    *string              `json:"service_user_id"`
	CreatedAt        int64                `json:"created_at"`
	UpdatedAt        int64                `json:"updated_at"`
	Title            *string              `json:"title"`
	Tags             []string             `json:"tags"`
	IsArchived       bool                 `json:"is_archived"`
	ACUsConsumed     float64              `json:"acus_consumed"`
	OnDemandUsage    *float64             `json:"on_demand_usage"`
	PullRequests     []PullRequest        `json:"pull_requests"`
	StructuredOutput map[string]any       `json:"structured_output"`
	ParentSessionID  *string              `json:"parent_session_id"`
	ChildSessionIDs  []string             `json:"child_session_ids"`
	PlaybookID       *string              `json:"playbook_id"`
	DevinMode        *DevinMode           `json:"devin_mode"`
	Origin           *SessionOrigin       `json:"origin"`
	SecurityProfile  *SecurityProfile     `json:"security_profile"`
	Skills           []SessionSkill       `json:"skills"`
}

// CreateSessionRequest is the request body for creating a session. Optional
// boolean and numeric fields are pointers so callers can send explicit false
// and zero values when the API distinguishes them from omission.
type CreateSessionRequest struct {
	Prompt                   string         `json:"prompt"`
	Title                    string         `json:"title,omitempty"`
	Repos                    []string       `json:"repos,omitempty"`
	Tags                     []string       `json:"tags,omitempty"`
	PlaybookID               string         `json:"playbook_id,omitempty"`
	KnowledgeIDs             []string       `json:"knowledge_ids,omitempty"`
	SecretIDs                []string       `json:"secret_ids,omitempty"`
	MaxACULimit              *int           `json:"max_acu_limit,omitempty"`
	Platform                 string         `json:"platform,omitempty"`
	DevinMode                *DevinMode     `json:"devin_mode,omitempty"`
	StructuredOutputSchema   map[string]any `json:"structured_output_schema,omitempty"`
	StructuredOutputRequired *bool          `json:"structured_output_required,omitempty"`
	BypassApproval           *bool          `json:"bypass_approval,omitempty"`
	Resumable                *bool          `json:"resumable,omitempty"`
	MemoryEnabled            *bool          `json:"memory_enabled,omitempty"`
	AttachmentURLs           []string       `json:"attachment_urls,omitempty"`
}

// ListSessionsParams are the query parameters accepted by the list sessions
// endpoint. Array values are encoded as repeated query parameters.
type ListSessionsParams struct {
	After           string
	First           int
	SessionIDs      []string
	CreatedAfter    *int64
	CreatedBefore   *int64
	UpdatedAfter    *int64
	UpdatedBefore   *int64
	Tags            []string
	PlaybookID      string
	Skills          []string
	Origins         []SessionOrigin
	ScheduleID      string
	UserIDs         []string
	ServiceUserIDs  []string
	RepoNames       []string
	Category        string
	IsArchived      *bool
	AutomationIDs   []string
	ParentSessionID string
	DevinID         string
}

// ListMessagesParams are the pagination parameters for session messages.
type ListMessagesParams struct {
	After string
	First int
}

// MessageSource identifies whether a session message came from Devin or a user.
type MessageSource string

const (
	MessageSourceDevin MessageSource = "devin"
	MessageSourceUser  MessageSource = "user"
)

// SessionMessage is one message in a session transcript.
type SessionMessage struct {
	CreatedAt int64         `json:"created_at"`
	EventID   string        `json:"event_id"`
	Message   string        `json:"message"`
	Source    MessageSource `json:"source"`
	Origin    *string       `json:"origin"`
	UserID    *string       `json:"user_id"`
	Username  *string       `json:"username"`
}

// SendMessageRequest is the request body for sending a session message.
type SendMessageRequest struct {
	Message         string   `json:"message"`
	AttachmentURLs  []string `json:"attachment_urls,omitempty"`
	MessageAsUserID string   `json:"message_as_user_id,omitempty"`
}

// Page is the cursor-paginated response shape used by the v3 API.
type Page[T any] struct {
	Items       []T     `json:"items"`
	HasNextPage bool    `json:"has_next_page"`
	EndCursor   *string `json:"end_cursor"`
	Total       *int    `json:"total"`
}

// SessionPage is a page of sessions.
type SessionPage = Page[Session]

// MessagePage is a page of session messages.
type MessagePage = Page[SessionMessage]
