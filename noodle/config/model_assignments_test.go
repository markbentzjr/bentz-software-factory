package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultModelAssignmentsUseDefaultPolicyForFiveRoles(t *testing.T) {
	assignments := DefaultModelAssignments(ModelPolicy{
		Provider: "devin",
		Model:    "swe-2-1-medium",
	})
	if assignments.Scheduler.Role != ModelRoleScheduler || assignments.Scheduler.Model != "swe-2-1-medium" {
		t.Fatalf("scheduler assignment = %+v", assignments.Scheduler)
	}
	if got, want := strings.Join(assignments.Scheduler.FallbackModels, ","), "swe-2-medium,gpt-6-luna-medium"; got != want {
		t.Fatalf("scheduler fallbacks = %q, want %q", got, want)
	}
	if len(assignments.Agents) != 4 {
		t.Fatalf("agent assignments = %d, want 4", len(assignments.Agents))
	}
	for i, role := range AgentModelRoles {
		if assignments.Agents[i].Role != role || assignments.Agents[i].Model != "swe-2-1-medium" {
			t.Fatalf("agent assignment %d = %+v, want role %q with the default model", i, assignments.Agents[i], role)
		}
	}
}

func TestWithModelChangesOnlySelectedRoleAndBuildsCompleteFallbacks(t *testing.T) {
	assignments := DefaultModelAssignments(ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	updated, err := assignments.WithModel(ModelRoleAI3, "gpt-6-luna-medium")
	if err != nil {
		t.Fatalf("WithModel: %v", err)
	}
	if assignments.Agents[2].Model != "swe-2-1-medium" {
		t.Fatal("original assignments were mutated")
	}
	if updated.Agents[2].Model != "gpt-6-luna-medium" {
		t.Fatalf("AI 3 model = %q", updated.Agents[2].Model)
	}
	if got, want := strings.Join(updated.Agents[2].FallbackModels, ","), "swe-2-1-medium,swe-2-medium"; got != want {
		t.Fatalf("AI 3 fallbacks = %q, want %q", got, want)
	}
	if updated.Agents[0].Model != "swe-2-1-medium" {
		t.Fatalf("AI 1 model changed to %q", updated.Agents[0].Model)
	}
}

func TestWithModelRejectsUnknownRoleAndModel(t *testing.T) {
	assignments := DefaultModelAssignments(ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	if _, err := assignments.WithModel("ai-5", "gpt-6-luna-medium"); err == nil {
		t.Fatal("WithModel accepted an unknown role")
	}
	if _, err := assignments.WithModel(ModelRoleAI1, "gpt-6-luna-max"); err == nil {
		t.Fatal("WithModel accepted an unsupported model")
	}
}

func TestModelAssignmentsPersistAcrossRestart(t *testing.T) {
	runtimeDir := t.TempDir()
	defaults := ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"}
	assignments := DefaultModelAssignments(defaults)
	updated, err := assignments.WithModel(ModelRoleScheduler, "gpt-6-luna-medium")
	if err != nil {
		t.Fatalf("WithModel: %v", err)
	}
	updated, err = updated.WithModel(ModelRoleAI2, "swe-2-medium")
	if err != nil {
		t.Fatalf("WithModel: %v", err)
	}
	if err := WriteModelAssignments(runtimeDir, updated); err != nil {
		t.Fatalf("WriteModelAssignments: %v", err)
	}
	loaded, err := LoadModelAssignments(runtimeDir, defaults)
	if err != nil {
		t.Fatalf("LoadModelAssignments: %v", err)
	}
	if loaded.Scheduler.Model != "gpt-6-luna-medium" || loaded.Agents[1].Model != "swe-2-medium" {
		t.Fatalf("loaded assignments = %+v", loaded)
	}
	if _, err := os.Stat(filepath.Join(runtimeDir, modelAssignmentsFilename)); err != nil {
		t.Fatalf("settings file missing: %v", err)
	}
}

func TestLoadModelAssignmentsRejectsCorruptState(t *testing.T) {
	runtimeDir := t.TempDir()
	path := filepath.Join(runtimeDir, modelAssignmentsFilename)
	if err := os.WriteFile(path, []byte(`{"scheduler":{"role":"scheduler","model":"not-real"}}`), 0o600); err != nil {
		t.Fatalf("write invalid state: %v", err)
	}
	if _, err := LoadModelAssignments(runtimeDir, ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"}); err == nil {
		t.Fatal("LoadModelAssignments accepted incomplete state")
	}
}
