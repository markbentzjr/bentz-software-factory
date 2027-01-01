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
)

var AgentModelRoles = []string{ModelRoleAI1, ModelRoleAI2, ModelRoleAI3, ModelRoleAI4}

type ModelOption struct {
	Model string `json:"model"`
	Label string `json:"label"`
}

type ModelAssignment struct {
	Role           string   `json:"role"`
	Model          string   `json:"model"`
	FallbackModels []string `json:"fallbacks"`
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
		MaxConcurrent: 2,
	},
	{
		Key:           "gpt",
		Label:         "GPT-6 Luna",
		Models:        []string{"gpt-6-luna-medium"},
		MaxConcurrent: 2,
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
		}
	}
	return ModelAssignments{
		Scheduler: assignment(ModelRoleScheduler),
		Agents: []ModelAssignment{
			assignment(ModelRoleAI1),
			assignment(ModelRoleAI2),
			assignment(ModelRoleAI3),
			assignment(ModelRoleAI4),
		},
	}
}

func EnsureModelAssignments(assignments ModelAssignments, defaults ModelPolicy) ModelAssignments {
	fallback := DefaultModelAssignments(defaults)
	if assignments.Scheduler.Role != ModelRoleScheduler || !supportedDevinModel(assignments.Scheduler.Model) {
		assignments.Scheduler = fallback.Scheduler
	} else {
		assignments.Scheduler = assignmentForModel(ModelRoleScheduler, assignments.Scheduler.Model)
	}

	byRole := make(map[string]ModelAssignment, len(assignments.Agents))
	for _, assignment := range assignments.Agents {
		byRole[assignment.Role] = assignment
	}
	agents := make([]ModelAssignment, 0, len(AgentModelRoles))
	for i, role := range AgentModelRoles {
		assignment, ok := byRole[role]
		if !ok || !supportedDevinModel(assignment.Model) {
			assignment = fallback.Agents[i]
		} else {
			assignment = assignmentForModel(role, assignment.Model)
		}
		agents = append(agents, assignment)
	}
	assignments.Agents = agents
	return assignments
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

func (assignments ModelAssignments) WithModel(role, model string) (ModelAssignments, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	updated := cloneModelAssignments(assignments)
	assignment := assignmentForModel(role, model)
	if assignment.Model == "" {
		return ModelAssignments{}, fmt.Errorf("unsupported model role %q", role)
	}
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
	return ModelAssignments{}, fmt.Errorf("unsupported model role %q", role)
}

func assignmentForModel(role, model string) ModelAssignment {
	policy, err := DevinRoutingPolicy(model)
	if err != nil || !validModelRole(role) {
		return ModelAssignment{}
	}
	return ModelAssignment{
		Role:           role,
		Model:          policy.Model,
		FallbackModels: append([]string(nil), policy.FallbackModels...),
	}
}

func validModelRole(role string) bool {
	if role == ModelRoleScheduler {
		return true
	}
	for _, agentRole := range AgentModelRoles {
		if role == agentRole {
			return true
		}
	}
	return false
}

func supportedDevinModel(model string) bool {
	_, err := DevinRoutingPolicy(model)
	return err == nil
}

func cloneModelAssignment(assignment ModelAssignment) ModelAssignment {
	assignment.FallbackModels = append([]string(nil), assignment.FallbackModels...)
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
