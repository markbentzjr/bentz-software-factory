package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/poteto/noodle/internal/filex"
)

const modelAssignmentsFilename = "model-assignments.json"

func LoadModelAssignments(runtimeDir string, defaults ModelPolicy) (ModelAssignments, error) {
	path := filepath.Join(runtimeDir, modelAssignmentsFilename)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultModelAssignments(defaults), nil
	}
	if err != nil {
		return ModelAssignments{}, fmt.Errorf("read model assignments: %w", err)
	}

	var assignments ModelAssignments
	if err := json.Unmarshal(data, &assignments); err != nil {
		return ModelAssignments{}, fmt.Errorf("parse model assignments: %w", err)
	}
	if err := validateModelAssignments(assignments); err != nil {
		return ModelAssignments{}, err
	}
	normalized := EnsureModelAssignments(assignments, defaults)
	return normalized, nil
}

func WriteModelAssignments(runtimeDir string, assignments ModelAssignments) error {
	if err := validateModelAssignments(assignments); err != nil {
		return err
	}
	normalized := EnsureModelAssignments(assignments, ModelPolicy{})
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("encode model assignments: %w", err)
	}
	path := filepath.Join(runtimeDir, modelAssignmentsFilename)
	if err := filex.WriteFileAtomic(path, data); err != nil {
		return fmt.Errorf("write model assignments: %w", err)
	}
	return nil
}

func validateModelAssignments(assignments ModelAssignments) error {
	if assignments.Scheduler.Role != ModelRoleScheduler || !supportedDevinModel(assignments.Scheduler.Model) {
		return fmt.Errorf("model assignments are incomplete or contain unsupported scheduler model")
	}
	if len(assignments.Agents) > MaxAgentCount {
		return fmt.Errorf("model assignments configure %d agents, at most %d are supported", len(assignments.Agents), MaxAgentCount)
	}
	seen := make(map[string]struct{}, len(assignments.Agents))
	for _, assignment := range assignments.Agents {
		role := assignment.Role
		if !IsAgentModelRole(role) {
			return fmt.Errorf("model assignment role %q is not a supported agent role", role)
		}
		if _, dup := seen[role]; dup {
			return fmt.Errorf("model assignment role %q is configured more than once", role)
		}
		seen[role] = struct{}{}
		if !assignment.UseDefaults {
			if !supportedDevinModel(assignment.Model) {
				return fmt.Errorf("model assignment for %s is missing or unsupported", role)
			}
			for _, fallback := range assignment.FallbackModels {
				if !supportedDevinModel(fallback) {
					return fmt.Errorf("fallback model %q for %s is unsupported", fallback, role)
				}
			}
		}
		if assignment.MaxSubagents < 0 || assignment.MaxSubagents > MaxSubagentsPerSession {
			return fmt.Errorf("max_subagents for %s must be between 0 and %d", role, MaxSubagentsPerSession)
		}
	}
	return nil
}
