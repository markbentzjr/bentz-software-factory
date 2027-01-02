package config

import (
	"fmt"
	"strings"
)

const (
	ModelRoleScheduler = "scheduler"
	ModelRoleAI1       = "ai-1"
	ModelRoleAI2       = "ai-2"
	ModelRoleAI3       = "ai-3"
	ModelRoleAI4       = "ai-4"
	ModelRoleAI5       = "ai-5"
	ModelRoleAI6       = "ai-6"
	ModelRoleAI7       = "ai-7"
	ModelRoleAI8       = "ai-8"
	ModelRoleAI9       = "ai-9"
	ModelRoleAI10      = "ai-10"
)

// MaxAgentCount bounds how many AI worker profiles a project can configure.
const MaxAgentCount = 10

// DefaultAgentCount is how many agent profiles a fresh project starts with.
const DefaultAgentCount = 4

// MaxSubagentsPerSession bounds the per-session spawned-subagent limit a
// profile can request. A stored value of 0 means no subagents may spawn.
const MaxSubagentsPerSession = 10

// DefaultMaxSubagents is the spawned-subagent cap new profiles start with.
const DefaultMaxSubagents = 1

// AgentModelRoles lists every stable agent role a profile may hold.
var AgentModelRoles = []string{
	ModelRoleAI1,
	ModelRoleAI2,
	ModelRoleAI3,
	ModelRoleAI4,
	ModelRoleAI5,
	ModelRoleAI6,
	ModelRoleAI7,
	ModelRoleAI8,
	ModelRoleAI9,
	ModelRoleAI10,
}

type ModelOption struct {
	Model string `json:"model"`
	Label string `json:"label"`
}

type ModelAssignment struct {
	Role           string   `json:"role"`
	Model          string   `json:"model"`
	FallbackModels []string `json:"fallbacks"`
	// Disabled keeps the profile out of dispatch without removing it.
	Disabled bool `json:"disabled"`
	// UseDefaults inherits routing.defaults.model and routing.defaults.fallbacks
	// instead of the stored Model/FallbackModels.
	UseDefaults bool `json:"use_defaults"`
	// MaxSubagents caps spawned subagents per session. 0 = no subagents.
	MaxSubagents int `json:"max_subagents"`
}

type ModelAssignments struct {
	Scheduler ModelAssignment   `json:"scheduler"`
	Agents    []ModelAssignment `json:"agents"`
}

type ModelPoolDefinition struct {
	Key           string   `json:"key"`
	Label         string   `json:"label"`
	Models        []string `json:"models"`
	MaxConcurrent int      `json:"max_concurrent"`
}

var devinModelChain = []ModelOption{
	{Model: "swe-2-1-medium", Label: "SWE-2.1 Medium (medium thinking)"},
	{Model: "swe-2-medium", Label: "SWE-2 Medium"},
	{Model: "gpt-6-luna-medium", Label: "GPT-6 Luna Medium Thinking"},
}

var devinModelPoolDefinitions = []ModelPoolDefinition{
	{
		Key:           "swe",
		Label:         "SWE",
		Models:        []string{"swe-2-1-medium", "swe-2-medium"},
		MaxConcurrent: MaxAgentCount,
	},
	{
		Key:           "gpt",
		Label:         "GPT-6 Luna",
		Models:        []string{"gpt-6-luna-medium"},
		MaxConcurrent: MaxAgentCount,
	},
}

func DevinModelOptions() []ModelOption {
	return append([]ModelOption(nil), devinModelChain...)
}

func DevinModelPools() []ModelPoolDefinition {
	pools := make([]ModelPoolDefinition, 0, len(devinModelPoolDefinitions))
	for _, pool := range devinModelPoolDefinitions {
		pool.Models = append([]string(nil), pool.Models...)
		pools = append(pools, pool)
	}
	return pools
}

func DevinModelPoolFor(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(model, "swe-"):
		return "swe"
	case strings.HasPrefix(model, "gpt-6-luna-"):
		return "gpt"
	default:
		return ""
	}
}

func DevinRoutingPolicy(model string) (ModelPolicy, error) {
	model = strings.TrimSpace(model)
	for _, option := range devinModelChain {
		if model != option.Model {
			continue
		}
		fallbacks := make([]string, 0, len(devinModelChain)-1)
		for _, fallback := range devinModelChain {
			if fallback.Model != option.Model {
				fallbacks = append(fallbacks, fallback.Model)
			}
		}
		return ModelPolicy{
			Provider:       "devin",
			Model:          option.Model,
			FallbackModels: fallbacks,
		}, nil
	}
	return ModelPolicy{}, fmt.Errorf("unsupported Devin model %q", model)
}

func DefaultModelAssignments(defaults ModelPolicy) ModelAssignments {
	defaultModel := strings.TrimSpace(defaults.Model)
	if policy, err := DevinRoutingPolicy(defaultModel); err == nil {
		defaults = policy
	}
	assignment := func(role string) ModelAssignment {
		return ModelAssignment{
			Role:           role,
			Model:          defaults.Model,
			FallbackModels: append([]string(nil), defaults.FallbackModels...),
			MaxSubagents:   DefaultMaxSubagents,
		}
	}
	agents := make([]ModelAssignment, 0, DefaultAgentCount)
	for _, role := range AgentModelRoles[:DefaultAgentCount] {
		agents = append(agents, assignment(role))
	}
	return ModelAssignments{
		Scheduler: assignment(ModelRoleScheduler),
		Agents:    agents,
	}
}

func EnsureModelAssignments(assignments ModelAssignments, defaults ModelPolicy) ModelAssignments {
	fallback := DefaultModelAssignments(defaults)
	if assignments.Scheduler.Role == "" && len(assignments.Agents) == 0 {
		// Nothing configured at all — seed the default scheduler + agent pool.
		return fallback
	}
	if assignments.Scheduler.Role != ModelRoleScheduler || !supportedDevinModel(assignments.Scheduler.Model) {
		assignments.Scheduler = fallback.Scheduler
	} else {
		assignments.Scheduler = normalizeAgentAssignment(assignments.Scheduler)
	}

	seen := make(map[string]struct{}, len(assignments.Agents))
	agents := make([]ModelAssignment, 0, min(len(assignments.Agents), MaxAgentCount))
	for _, assignment := range assignments.Agents {
		if len(agents) == MaxAgentCount {
			break
		}
		if !IsAgentModelRole(assignment.Role) {
			continue
		}
		if _, dup := seen[assignment.Role]; dup {
			continue
		}
		seen[assignment.Role] = struct{}{}
		agents = append(agents, normalizeAgentAssignment(assignment))
	}
	assignments.Agents = agents
	return assignments
}

// normalizeAgentAssignment repairs one stored assignment: invalid models fall
// back to the default-model policy and missing fallback chains are derived.
func normalizeAgentAssignment(assignment ModelAssignment) ModelAssignment {
	if assignment.MaxSubagents < 0 {
		assignment.MaxSubagents = 0
	}
	if assignment.MaxSubagents > MaxSubagentsPerSession {
		assignment.MaxSubagents = MaxSubagentsPerSession
	}
	if assignment.UseDefaults {
		return assignment
	}
	if !supportedDevinModel(assignment.Model) {
		assignment.Model = devinModelChain[0].Model
		assignment.FallbackModels = nil
	}
	if assignment.FallbackModels == nil {
		if policy, err := DevinRoutingPolicy(assignment.Model); err == nil {
			assignment.FallbackModels = policy.FallbackModels
		}
	} else {
		fallbacks := make([]string, 0, len(assignment.FallbackModels))
		for _, model := range assignment.FallbackModels {
			if supportedDevinModel(model) && model != assignment.Model {
				fallbacks = append(fallbacks, model)
			}
		}
		assignment.FallbackModels = fallbacks
	}
	return assignment
}

func (assignments ModelAssignments) ForRole(role string) (ModelAssignment, bool) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == ModelRoleScheduler {
		return cloneModelAssignment(assignments.Scheduler), assignments.Scheduler.Model != ""
	}
	for _, assignment := range assignments.Agents {
		if assignment.Role == role {
			return cloneModelAssignment(assignment), assignment.Model != ""
		}
	}
	return ModelAssignment{}, false
}

// Resolve returns the effective assignment. Profiles marked use_defaults
// inherit the routing defaults; every other profile keeps its stored route.
func (assignment ModelAssignment) Resolve(defaults ModelPolicy) ModelAssignment {
	resolved := cloneModelAssignment(assignment)
	if resolved.UseDefaults {
		resolved.Model = strings.TrimSpace(defaults.Model)
		resolved.FallbackModels = append([]string(nil), defaults.FallbackModels...)
	}
	return resolved
}

// EnabledAgentRoles lists configured agent roles that may receive dispatches,
// in configured order.
func (assignments ModelAssignments) EnabledAgentRoles() []string {
	roles := make([]string, 0, len(assignments.Agents))
	for _, assignment := range assignments.Agents {
		if assignment.Disabled || !IsAgentModelRole(assignment.Role) {
			continue
		}
		roles = append(roles, assignment.Role)
	}
	return roles
}

// FirstFreeAgentRole returns the lowest-numbered agent role not yet assigned.
func (assignments ModelAssignments) FirstFreeAgentRole() string {
	used := make(map[string]struct{}, len(assignments.Agents))
	for _, assignment := range assignments.Agents {
		used[assignment.Role] = struct{}{}
	}
	for _, role := range AgentModelRoles {
		if _, ok := used[role]; !ok {
			return role
		}
	}
	return ""
}

func (assignments ModelAssignments) WithModel(role, model string) (ModelAssignments, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if !validModelRole(role) {
		return ModelAssignments{}, fmt.Errorf("unsupported model role %q", role)
	}
	policy, err := DevinRoutingPolicy(model)
	if err != nil {
		return ModelAssignments{}, fmt.Errorf("unsupported model role %q", role)
	}
	updated := cloneModelAssignments(assignments)
	apply := func(assignment ModelAssignment) ModelAssignment {
		assignment.Model = policy.Model
		assignment.FallbackModels = append([]string(nil), policy.FallbackModels...)
		assignment.UseDefaults = false
		return assignment
	}
	if role == ModelRoleScheduler {
		updated.Scheduler = apply(updated.Scheduler)
		return updated, nil
	}
	for i := range updated.Agents {
		if updated.Agents[i].Role == role {
			updated.Agents[i] = apply(updated.Agents[i])
			return updated, nil
		}
	}
	return ModelAssignments{}, fmt.Errorf("unsupported model role %q", role)
}

// WithAssignment replaces the assignment stored for assignment.Role.
func (assignments ModelAssignments) WithAssignment(assignment ModelAssignment) (ModelAssignments, error) {
	role := strings.ToLower(strings.TrimSpace(assignment.Role))
	if !validModelRole(role) {
		return ModelAssignments{}, fmt.Errorf("unsupported model role %q", role)
	}
	assignment.Role = role
	updated := cloneModelAssignments(assignments)
	if role == ModelRoleScheduler {
		updated.Scheduler = assignment
		return updated, nil
	}
	for i := range updated.Agents {
		if updated.Agents[i].Role == role {
			updated.Agents[i] = assignment
			return updated, nil
		}
	}
	return ModelAssignments{}, fmt.Errorf("model role %q is not configured", role)
}

// AddAgent appends a profile at the first free agent role and returns the role
// it claimed. The new profile inherits the routing defaults.
func (assignments ModelAssignments) AddAgent() (ModelAssignments, string, error) {
	role := assignments.FirstFreeAgentRole()
	if role == "" {
		return ModelAssignments{}, "", fmt.Errorf("all %d agent roles are already configured", MaxAgentCount)
	}
	updated := cloneModelAssignments(assignments)
	updated.Agents = append(updated.Agents, ModelAssignment{
		Role:         role,
		UseDefaults:  true,
		MaxSubagents: DefaultMaxSubagents,
	})
	return updated, role, nil
}

// RemoveAgent drops the agent profile at role. The scheduler cannot be removed.
func (assignments ModelAssignments) RemoveAgent(role string) (ModelAssignments, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == ModelRoleScheduler {
		return ModelAssignments{}, fmt.Errorf("the scheduler role cannot be removed")
	}
	updated := cloneModelAssignments(assignments)
	for i := range updated.Agents {
		if updated.Agents[i].Role == role {
			updated.Agents = append(updated.Agents[:i], updated.Agents[i+1:]...)
			return updated, nil
		}
	}
	return ModelAssignments{}, fmt.Errorf("model role %q is not configured", role)
}

// IsAgentModelRole reports whether role is one of the stable agent role names.
func IsAgentModelRole(role string) bool {
	for _, agentRole := range AgentModelRoles {
		if role == agentRole {
			return true
		}
	}
	return false
}

func validModelRole(role string) bool {
	return role == ModelRoleScheduler || IsAgentModelRole(role)
}

func supportedDevinModel(model string) bool {
	_, err := DevinRoutingPolicy(model)
	return err == nil
}

func cloneModelAssignment(assignment ModelAssignment) ModelAssignment {
	if assignment.FallbackModels != nil {
		assignment.FallbackModels = append([]string{}, assignment.FallbackModels...)
	}
	return assignment
}

func cloneModelAssignments(assignments ModelAssignments) ModelAssignments {
	assignments.Scheduler = cloneModelAssignment(assignments.Scheduler)
	agents := make([]ModelAssignment, len(assignments.Agents))
	for i, assignment := range assignments.Agents {
		agents[i] = cloneModelAssignment(assignment)
	}
	assignments.Agents = agents
	return assignments
}
