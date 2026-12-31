package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/loop"
	"github.com/poteto/noodle/mise"
)

type setDefaultModelRequest struct {
	Model string `json:"model"`
}

func (s *Server) handleSetDefaultModel(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req setDefaultModelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	s.modelChangeMu.Lock()
	defer s.modelChangeMu.Unlock()

	s.configMu.RLock()
	provider := s.config.Routing.Defaults.Provider
	s.configMu.RUnlock()
	if !strings.EqualFold(strings.TrimSpace(provider), "devin") {
		http.Error(w, "model selection is only available for Devin routing", http.StatusConflict)
		return
	}

	policy, err := config.DevinRoutingPolicy(req.Model)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	now := s.now().UTC()
	s.modelCommandSeq++
	cmd := loop.ControlCommand{
		ID:     fmt.Sprintf("model-%d-%d", now.UnixNano(), s.modelCommandSeq),
		Action: "set-default-model",
		Model:  policy.Model,
		At:     now,
	}
	if err := appendControlCommand(s.runtimeDir, cmd); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.configMu.Lock()
	s.config.Routing.Defaults = policy
	temporaryOverride := policy.Model != s.baseModel
	s.configMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":              policy.Model,
		"fallbacks":          policy.FallbackModels,
		"temporary_override": temporaryOverride,
	})
}

func configResponse(cfg config.Config, taskTypes []string, temporaryOverride bool, modelPools []mise.ModelPoolStatus) map[string]any {
	modelOptions := []config.ModelOption{}
	if strings.EqualFold(strings.TrimSpace(cfg.Routing.Defaults.Provider), "devin") {
		modelOptions = config.DevinModelOptions()
	}
	fallbacks := append([]string{}, cfg.Routing.Defaults.FallbackModels...)
	return map[string]any{
		"provider":           cfg.Routing.Defaults.Provider,
		"model":              cfg.Routing.Defaults.Model,
		"fallbacks":          fallbacks,
		"model_options":      modelOptions,
		"model_pools":        modelPools,
		"temporary_override": temporaryOverride,
		"mode":               cfg.Mode,
		"task_types":         taskTypes,
	}
}
