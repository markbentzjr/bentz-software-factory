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

type setModelAssignmentRequest struct {
	Model string `json:"model"`
}

type modelAssignmentStatus struct {
	Role               string     `json:"role"`
	Label              string     `json:"label"`
	Model              string     `json:"model"`
	FallbackModels     []string   `json:"fallbacks"`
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

	assignments, err := currentAssignments.WithModel(role, req.Model)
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
		Action: "set-model-assignment",
		Role:   role,
		Model:  assignmentsForRole(assignments, role).Model,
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
	writeJSON(w, http.StatusOK, modelAssignmentStatuses(assignments, s.currentModelPools()))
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
		"model_assignments": modelAssignmentStatuses(cfg.Routing.Assignments, modelPools),
		"mode":              cfg.Mode,
		"task_types":        taskTypes,
	}
}

func assignmentsForRole(assignments config.ModelAssignments, role string) config.ModelAssignment {
	assignment, _ := assignments.ForRole(role)
	return assignment
}

func modelAssignmentStatuses(assignments config.ModelAssignments, pools []mise.ModelPoolStatus) []modelAssignmentStatus {
	poolByKey := make(map[string]mise.ModelPoolStatus, len(pools))
	for _, pool := range pools {
		poolByKey[pool.Key] = pool
	}

	all := make([]config.ModelAssignment, 0, 1+len(assignments.Agents))
	all = append(all, assignments.Scheduler)
	all = append(all, assignments.Agents...)
	statuses := make([]modelAssignmentStatus, 0, len(all))
	for _, assignment := range all {
		status := modelAssignmentStatus{
			Role:           assignment.Role,
			Label:          modelRoleLabel(assignment.Role),
			Model:          assignment.Model,
			FallbackModels: append([]string(nil), assignment.FallbackModels...),
		}
		priority := append([]string{assignment.Model}, assignment.FallbackModels...)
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
		status.PrimaryCoolingDown = poolByKey[config.DevinModelPoolFor(assignment.Model)].CoolingDown
		if status.Paused {
			status.RetryAt = &earliestCooldown
		}
		statuses = append(statuses, status)
	}
	return statuses
}

func modelRoleLabel(role string) string {
	switch role {
	case config.ModelRoleScheduler:
		return "Scheduler"
	case config.ModelRoleAI1:
		return "AI 1"
	case config.ModelRoleAI2:
		return "AI 2"
	case config.ModelRoleAI3:
		return "AI 3"
	case config.ModelRoleAI4:
		return "AI 4"
	default:
		return role
	}
}

func (s *Server) currentModelPools() []mise.ModelPoolStatus {
	if s.provider == nil {
		return nil
	}
	return append([]mise.ModelPoolStatus(nil), s.provider.State().ActiveSummary.ModelPools...)
}
