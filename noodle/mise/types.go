package mise

import (
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/event"
)

type ActiveOrderSummary struct {
	OrderID      string `json:"order_id"`
	SessionID    string `json:"session_id,omitempty"`
	TaskKey      string `json:"task_key"`
	StageIndex   int    `json:"stage_index"`
	Runtime      string `json:"runtime,omitempty"`
	Status       string `json:"status"`
	WorktreeName string `json:"worktree_name,omitempty"`
}

type ActiveSummary struct {
	Total      int                  `json:"total"`
	ByTaskKey  map[string]int       `json:"by_task_key,omitempty"`
	ByStatus   map[string]int       `json:"by_status,omitempty"`
	ByRuntime  map[string]int       `json:"by_runtime,omitempty"`
	Orders     []ActiveOrderSummary `json:"orders,omitempty"`
	ModelPools []ModelPoolStatus    `json:"model_pools,omitempty"`
}

type ModelPoolStatus struct {
	Key               string     `json:"key"`
	Label             string     `json:"label"`
	Models            []string   `json:"models"`
	MaxConcurrent     int        `json:"max_concurrent"`
	Active            int        `json:"active"`
	CoolingDown       bool       `json:"cooling_down"`
	CooldownEstimated bool       `json:"cooldown_estimated"`
	CooldownUntil     *time.Time `json:"cooldown_until,omitempty"`
	LastRateLimitAt   *time.Time `json:"last_rate_limit_at,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
}

type ResourceSnapshot struct {
	MaxConcurrency int `json:"max_concurrency"`
	Active         int `json:"active"`
	Available      int `json:"available"`
}

type HistoryItem struct {
	SessionID   string    `json:"session_id"`
	OrderID     string    `json:"order_id,omitempty"`
	TaskKey     string    `json:"task_key,omitempty"`
	Status      string    `json:"status"`
	DurationS   int64     `json:"duration_s"`
	CompletedAt time.Time `json:"completed_at"`
}

type RoutingSnapshot struct {
	Defaults          RoutingPolicy       `json:"defaults"`
	Assignments       []RoutingAssignment `json:"assignments,omitempty"`
	AvailableRuntimes []string            `json:"available_runtimes,omitempty"`
	ModelPools        []ModelPoolStatus   `json:"model_pools,omitempty"`
}

type RoutingAssignment struct {
	Role      string   `json:"role"`
	Model     string   `json:"model"`
	Fallbacks []string `json:"fallbacks,omitempty"`
}

type RoutingPolicy struct {
	Provider  string   `json:"provider"`
	Model     string   `json:"model"`
	Fallbacks []string `json:"fallbacks,omitempty"`
}

// TaskTypeSummary describes a schedulable task type discovered from skill frontmatter.
type TaskTypeSummary struct {
	Key      string `json:"key"`
	Schedule string `json:"schedule"`
}

// RecentEvent is a lifecycle event emitted by the loop, surfaced in the brief
// so the schedule agent can react to state changes.
type RecentEvent struct {
	Type    string    `json:"type"`
	Seq     uint64    `json:"seq"`
	At      time.Time `json:"at"`
	Summary string    `json:"summary"`
}

type Brief struct {
	GeneratedAt   time.Time             `json:"generated_at"`
	Backlog       []adapter.BacklogItem `json:"backlog"`
	ActiveSummary ActiveSummary         `json:"active_summary"`
	Tickets       []event.Ticket        `json:"tickets"`
	Resources     ResourceSnapshot      `json:"resources"`
	RecentHistory []HistoryItem         `json:"recent_history"`
	RecentEvents  []RecentEvent         `json:"recent_events"`
	Routing       RoutingSnapshot       `json:"routing"`
	TaskTypes     []TaskTypeSummary     `json:"task_types,omitempty"`
	Warnings      []string              `json:"warnings,omitempty"`
}
