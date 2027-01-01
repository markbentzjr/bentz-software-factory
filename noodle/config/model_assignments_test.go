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
	for i, role := range AgentModelRoles[:4] {
		if assignments.Agents[i].Role != role || assignments.Agents[i].Model != "swe-2-1-medium" {
			t.Fatalf("agent assignment %d = %+v, want role %q with the default model", i, assignments.Agents[i], role)
		}
	}
	if assignments.Scheduler.MaxSubagents != DefaultMaxSubagents {
		t.Fatalf("scheduler max_subagents = %d, want %d", assignments.Scheduler.MaxSubagents, DefaultMaxSubagents)
	}
	for i, assignment := range assignments.Agents {
		if assignment.MaxSubagents != DefaultMaxSubagents {
			t.Fatalf("agent assignment %d max_subagents = %d, want %d", i, assignment.MaxSubagents, DefaultMaxSubagents)
		}
	}
}

func TestAddAgentDefaultsMaxSubagentsToOne(t *testing.T) {
	assignments := DefaultModelAssignments(ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	updated, role, err := assignments.AddAgent()
	if err != nil {
		t.Fatalf("AddAgent: %v", err)
	}
	added := updated.Agents[len(updated.Agents)-1]
	if added.Role != role {
		t.Fatalf("AddAgent claimed %q, want %q", added.Role, role)
	}
	if added.MaxSubagents != DefaultMaxSubagents {
		t.Fatalf("new profile max_subagents = %d, want %d", added.MaxSubagents, DefaultMaxSubagents)
	}
}

func TestExplicitEmptyFallbackChainSurvivesRoundTrip(t *testing.T) {
	runtimeDir := t.TempDir()
	assignments := DefaultModelAssignments(ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	updated, err := assignments.WithAssignment(ModelAssignment{
		Role:           ModelRoleAI1,
		Model:          "swe-2-1-medium",
		FallbackModels: []string{},
	})
	if err != nil {
		t.Fatalf("WithAssignment: %v", err)
	}
	if err := WriteModelAssignments(runtimeDir, updated); err != nil {
		t.Fatalf("WriteModelAssignments: %v", err)
	}
	loaded, err := LoadModelAssignments(runtimeDir, ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	if err != nil {
		t.Fatalf("LoadModelAssignments: %v", err)
	}
	if len(loaded.Agents) == 0 || loaded.Agents[0].Role != ModelRoleAI1 {
		t.Fatalf("agents after round trip = %+v", loaded.Agents)
	}
	if loaded.Agents[0].FallbackModels == nil || len(loaded.Agents[0].FallbackModels) != 0 {
		t.Fatalf("ai-1 fallbacks = %#v, want an explicit empty chain", loaded.Agents[0].FallbackModels)
	}
}

func TestOmittedFallbackChainDerivesFromPrimary(t *testing.T) {
	runtimeDir := t.TempDir()
	assignments := DefaultModelAssignments(ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	updated, err := assignments.WithAssignment(ModelAssignment{
		Role:  ModelRoleAI2,
		Model: "gpt-6-luna-medium",
	})
	if err != nil {
		t.Fatalf("WithAssignment: %v", err)
	}
	if err := WriteModelAssignments(runtimeDir, updated); err != nil {
		t.Fatalf("WriteModelAssignments: %v", err)
	}
	loaded, err := LoadModelAssignments(runtimeDir, ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	if err != nil {
		t.Fatalf("LoadModelAssignments: %v", err)
	}
	ai2, _ := loaded.ForRole(ModelRoleAI2)
	if got, want := strings.Join(ai2.FallbackModels, ","), "swe-2-1-medium,swe-2-medium"; got != want {
		t.Fatalf("ai-2 fallbacks = %q, want the derived chain %q", got, want)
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

func TestAddAgentClaimsFirstFreeRoleAndCapsAtTen(t *testing.T) {
	defaults := ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"}
	assignments := DefaultModelAssignments(defaults)

	updated, err := assignments.RemoveAgent(ModelRoleAI2)
	if err != nil {
		t.Fatalf("RemoveAgent: %v", err)
	}
	updated, role, err := updated.AddAgent()
	if err != nil {
		t.Fatalf("AddAgent: %v", err)
	}
	if role != ModelRoleAI2 {
		t.Fatalf("AddAgent claimed %q, want the freed ai-2", role)
	}
	if len(updated.Agents) != 4 {
		t.Fatalf("agents = %d after remove+add, want 4", len(updated.Agents))
	}

	for i := 0; i < 6; i++ {
		if updated, _, err = updated.AddAgent(); err != nil {
			t.Fatalf("AddAgent %d: %v", i, err)
		}
	}
	if len(updated.Agents) != MaxAgentCount {
		t.Fatalf("agents = %d, want %d", len(updated.Agents), MaxAgentCount)
	}
	if _, _, err := updated.AddAgent(); err == nil {
		t.Fatal("AddAgent accepted an eleventh profile")
	}
}

func TestRemoveAgentGuardsSchedulerAndUnknownRoles(t *testing.T) {
	assignments := DefaultModelAssignments(ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	if _, err := assignments.RemoveAgent(ModelRoleScheduler); err == nil {
		t.Fatal("RemoveAgent removed the scheduler")
	}
	if _, err := assignments.RemoveAgent(ModelRoleAI7); err == nil {
		t.Fatal("RemoveAgent removed an unconfigured role")
	}
}

func TestUseDefaultsResolvesRoutingDefaults(t *testing.T) {
	defaults := ModelPolicy{
		Provider:       "devin",
		Model:          "swe-2-medium",
		FallbackModels: []string{"gpt-6-luna-medium"},
	}
	assignment := ModelAssignment{Role: ModelRoleAI1, UseDefaults: true, MaxSubagents: 5}
	resolved := assignment.Resolve(defaults)
	if resolved.Model != "swe-2-medium" || len(resolved.FallbackModels) != 1 || resolved.FallbackModels[0] != "gpt-6-luna-medium" {
		t.Fatalf("resolved assignment = %+v, want routing defaults", resolved)
	}
	if resolved.MaxSubagents != 5 || !resolved.UseDefaults {
		t.Fatalf("resolved assignment = %+v, flags must survive resolution", resolved)
	}
}

func TestValidateModelAssignmentsBoundsDynamicAgents(t *testing.T) {
	valid := ModelAssignments{
		Scheduler: ModelAssignment{Role: ModelRoleScheduler, Model: "swe-2-1-medium"},
		Agents: []ModelAssignment{
			{Role: ModelRoleAI1, UseDefaults: true, MaxSubagents: 10},
			{Role: ModelRoleAI3, Model: "swe-2-medium", FallbackModels: []string{"swe-2-1-medium"}, Disabled: true},
		},
	}
	if err := validateModelAssignments(valid); err != nil {
		t.Fatalf("validate valid assignments: %v", err)
	}

	cases := map[string]ModelAssignments{
		"eleven agents": {
			Scheduler: ModelAssignment{Role: ModelRoleScheduler, Model: "swe-2-1-medium"},
			Agents: append([]ModelAssignment{
				{Role: ModelRoleAI1, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI2, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI3, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI4, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI5, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI6, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI7, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI8, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI9, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI10, Model: "swe-2-1-medium"},
			}, ModelAssignment{Role: "ai-11", Model: "swe-2-1-medium"}),
		},
		"duplicate roles": {
			Scheduler: ModelAssignment{Role: ModelRoleScheduler, Model: "swe-2-1-medium"},
			Agents: []ModelAssignment{
				{Role: ModelRoleAI1, Model: "swe-2-1-medium"},
				{Role: ModelRoleAI1, Model: "swe-2-medium"},
			},
		},
		"bad max_subagents": {
			Scheduler: ModelAssignment{Role: ModelRoleScheduler, Model: "swe-2-1-medium"},
			Agents:    []ModelAssignment{{Role: ModelRoleAI1, Model: "swe-2-1-medium", MaxSubagents: 11}},
		},
		"unknown role": {
			Scheduler: ModelAssignment{Role: ModelRoleScheduler, Model: "swe-2-1-medium"},
			Agents:    []ModelAssignment{{Role: "ai-11", Model: "swe-2-1-medium"}},
		},
	}
	for name, assignments := range cases {
		if err := validateModelAssignments(assignments); err == nil {
			t.Errorf("validate accepted %s", name)
		}
	}
}

func TestEnabledAgentRolesSkipsDisabled(t *testing.T) {
	assignments := DefaultModelAssignments(ModelPolicy{Provider: "devin", Model: "swe-2-1-medium"})
	assignments.Agents[1].Disabled = true
	assignments.Agents[3].Disabled = true
	roles := assignments.EnabledAgentRoles()
	if len(roles) != 2 || roles[0] != ModelRoleAI1 || roles[1] != ModelRoleAI3 {
		t.Fatalf("enabled roles = %#v, want [ai-1 ai-3]", roles)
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
