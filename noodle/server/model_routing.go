package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/loop"
	"github.com/poteto/noodle/mise"
)

// setModelAssignmentRequest replaces the configurable fields of one profile.
// An omitted fallbacks field derives the chain from the primary model; an
// explicit empty list selects no fallback. When use_defaults is set the
// profile inherits routing.defaults instead.
type setModelAssignmentRequest struct {
	Model        string    `json:"model"`
	Fallbacks    *[]string `json:"fallbacks"`
	Disabled     bool      `json:"disabled"`
	UseDefaults  bool      `json:"use_defaults"`
	MaxSubagents int       `json:"max_subagents"`
}

type modelAssignmentStatus struct {
	Role               string     `json:"role"`
	Label              string     `json:"label"`
	Model              string     `json:"model"`
	FallbackModels     []string   `json:"fallbacks"`
	Disabled           bool       `json:"disabled"`
	UseDefaults        bool       `json:"use_defaults"`
	MaxSubagents       int        `json:"max_subagents"`
	Paused             bool       `json:"paused"`
	PrimaryCoolingDown bool       `json:"primary_cooling_down"`
	RetryAt            *time.Time `json:"retry_at,omitempty"`
}

func (s *Server) handleSetModelAssignment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req setModelAssignmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	role := strings.ToLower(strings.TrimSpace(r.PathValue("role")))

	s.mutateModelAssignments(w, func(current config.ModelAssignments) (config.ModelAssignments, error) {
		if role == config.ModelRoleScheduler {
			if req.Disabled || req.UseDefaults {
				return config.ModelAssignments{}, fmt.Errorf("the scheduler role cannot be disabled or inherit defaults")
			}
		}
		assignment := config.ModelAssignment{
			Role:         role,
			Model:        strings.TrimSpace(req.Model),
			Disabled:     req.Disabled,
			UseDefaults:  req.UseDefaults,
			MaxSubagents: req.MaxSubagents,
		}
		if req.Fallbacks != nil {
			assignment.FallbackModels = append([]string{}, (*req.Fallbacks)...)
		}
		if assignment.UseDefaults {
			assignment.Model = ""
			assignment.FallbackModels = nil
		} else {
			policy, err := config.DevinRoutingPolicy(assignment.Model)
			if err != nil {
				return config.ModelAssignments{}, err
			}
			if assignment.FallbackModels == nil {
				assignment.FallbackModels = policy.FallbackModels
			}
		}
		return current.WithAssignment(assignment)
	})
}

func (s *Server) handleAddModelAgent(w http.ResponseWriter, r *http.Request) {
	s.mutateModelAssignments(w, func(current config.ModelAssignments) (config.ModelAssignments, error) {
		updated, _, err := current.AddAgent()
		return updated, err
	})
}

func (s *Server) handleRemoveModelAgent(w http.ResponseWriter, r *http.Request) {
	role := strings.ToLower(strings.TrimSpace(r.PathValue("role")))
	s.mutateModelAssignments(w, func(current config.ModelAssignments) (config.ModelAssignments, error) {
		return current.RemoveAgent(role)
	})
}

// mutateModelAssignments applies an assignment change under the model lock:
// persist, queue the reload control command, then swap live config.
func (s *Server) mutateModelAssignments(
	w http.ResponseWriter,
	mutate func(config.ModelAssignments) (config.ModelAssignments, error),
) {
	s.modelChangeMu.Lock()
	defer s.modelChangeMu.Unlock()

	s.configMu.RLock()
	provider := s.config.Routing.Defaults.Provider
	currentAssignments := s.config.Routing.Assignments
	s.configMu.RUnlock()
	if !strings.EqualFold(strings.TrimSpace(provider), "devin") {
		http.Error(w, "model selection is only available for Devin routing", http.StatusConflict)
		return
	}

	assignments, err := mutate(currentAssignments)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := config.WriteModelAssignments(s.runtimeDir, assignments); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	now := s.now().UTC()
	s.modelCommandSeq++
	cmd := loop.ControlCommand{
		ID:     fmt.Sprintf("model-%d-%d", now.UnixNano(), s.modelCommandSeq),
		Action: "reload-model-assignments",
		At:     now,
	}
	if err := appendControlCommand(s.runtimeDir, cmd); err != nil {
		if rollbackErr := config.WriteModelAssignments(s.runtimeDir, currentAssignments); rollbackErr != nil {
			http.Error(w, fmt.Sprintf("%v (settings rollback failed: %v)", err, rollbackErr), http.StatusInternalServerError)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.configMu.Lock()
	s.config.Routing.Assignments = assignments
	s.configMu.Unlock()
	writeJSON(w, http.StatusOK, modelAssignmentStatuses(assignments, s.config.Routing.Defaults, s.currentModelPools()))
}

func configResponse(cfg config.Config, taskTypes []string, modelPools []mise.ModelPoolStatus) map[string]any {
	modelOptions := []config.ModelOption{}
	if strings.EqualFold(strings.TrimSpace(cfg.Routing.Defaults.Provider), "devin") {
		modelOptions = config.DevinModelOptions()
	}
	fallbacks := append([]string{}, cfg.Routing.Defaults.FallbackModels...)
	return map[string]any{
		"provider":          cfg.Routing.Defaults.Provider,
		"model":             cfg.Routing.Defaults.Model,
		"fallbacks":         fallbacks,
		"model_options":     modelOptions,
		"model_pools":       modelPools,
		"model_assignments": modelAssignmentStatuses(cfg.Routing.Assignments, cfg.Routing.Defaults, modelPools),
		"mode":              cfg.Mode,
		"task_types":        taskTypes,
	}
}

func modelAssignmentStatuses(
	assignments config.ModelAssignments,
	defaults config.ModelPolicy,
	pools []mise.ModelPoolStatus,
) []modelAssignmentStatus {
	poolByKey := make(map[string]mise.ModelPoolStatus, len(pools))
	for _, pool := range pools {
		poolByKey[pool.Key] = pool
	}

	all := make([]config.ModelAssignment, 0, 1+len(assignments.Agents))
	all = append(all, assignments.Scheduler)
	all = append(all, assignments.Agents...)
	statuses := make([]modelAssignmentStatus, 0, len(all))
	for _, stored := range all {
		resolved := stored.Resolve(defaults)
		status := modelAssignmentStatus{
			Role:           stored.Role,
			Label:          modelRoleLabel(stored.Role),
			Model:          resolved.Model,
			FallbackModels: append([]string{}, resolved.FallbackModels...),
			Disabled:       stored.Disabled,
			UseDefaults:    stored.UseDefaults,
			MaxSubagents:   stored.MaxSubagents,
		}
		priority := append([]string{resolved.Model}, resolved.FallbackModels...)
		available := false
		var earliestCooldown time.Time
		for _, model := range priority {
			poolKey := config.DevinModelPoolFor(model)
			pool, ok := poolByKey[poolKey]
			if !ok || !pool.CoolingDown {
				available = true
				break
			}
			if pool.CooldownUntil != nil &&
				(earliestCooldown.IsZero() || pool.CooldownUntil.Before(earliestCooldown)) {
				earliestCooldown = *pool.CooldownUntil
			}
		}
		status.Paused = !available && !earliestCooldown.IsZero()
		status.PrimaryCoolingDown = poolByKey[config.DevinModelPoolFor(resolved.Model)].CoolingDown
		if status.Paused {
			status.RetryAt = &earliestCooldown
		}
		statuses = append(statuses, status)
	}
	return statuses
}

func modelRoleLabel(role string) string {
	if role == config.ModelRoleScheduler {
		return "Scheduler"
	}
	if strings.HasPrefix(role, "ai-") {
		return "AI " + strings.TrimPrefix(role, "ai-")
	}
	return role
}

func (s *Server) currentModelPools() []mise.ModelPoolStatus {
	if s.provider == nil {
		return nil
	}
	return append([]mise.ModelPoolStatus(nil), s.provider.State().ActiveSummary.ModelPools...)
}
