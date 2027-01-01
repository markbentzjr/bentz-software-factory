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
	if len(assignments.Agents) != len(AgentModelRoles) {
		return fmt.Errorf("model assignments are incomplete or contain unsupported roles")
	}
	for i, role := range AgentModelRoles {
		if assignments.Agents[i].Role != role || !supportedDevinModel(assignments.Agents[i].Model) {
			return fmt.Errorf("model assignment for %s is missing or unsupported", role)
		}
	}
	return nil
}
