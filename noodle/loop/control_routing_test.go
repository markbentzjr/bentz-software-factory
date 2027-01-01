package loop

import (
	"encoding/json"
	"testing"

	"github.com/poteto/noodle/config"
)

func TestSetModelAssignmentControlUpdatesOnlySelectedRole(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Routing.Defaults.Provider = "devin"
	cfg.Routing.Defaults.Model = "swe-2-1-medium"
	cfg.Routing.Defaults.FallbackModels = []string{"swe-2-medium", "gpt-6-luna-medium"}
	l := New(t.TempDir(), "noodle", cfg, Dependencies{})

	cmd, err := json.Marshal(ControlCommand{
		ID:     "model-change-1",
		Action: "set-model-assignment",
		Role:   config.ModelRoleAI2,
		Model:  "gpt-6-luna-medium",
	})
	if err != nil {
		t.Fatalf("marshal command: %v", err)
	}
	ack := l.processControlLine(string(cmd))
	if ack.Status != "ok" {
		t.Fatalf("control status = %q, want ok: %s", ack.Status, ack.Message)
	}
	if got := l.config.Routing.Defaults.Model; got != "swe-2-1-medium" {
		t.Fatalf("default model changed to %q", got)
	}
	if got := l.config.Routing.Assignments.Agents[1].Model; got != "gpt-6-luna-medium" {
		t.Fatalf("AI 2 model = %q, want gpt-6-luna-medium", got)
	}
	if got := l.config.Routing.Assignments.Agents[0].Model; got != "swe-2-1-medium" {
		t.Fatalf("AI 1 model = %q, want unchanged default", got)
	}
}

func TestSetModelAssignmentControlRejectsNonDevinRouting(t *testing.T) {
	cfg := config.DefaultConfig()
	l := New(t.TempDir(), "noodle", cfg, Dependencies{})
	cmd, err := json.Marshal(ControlCommand{
		ID:     "model-change-1",
		Action: "set-model-assignment",
		Role:   config.ModelRoleAI1,
		Model:  "swe-2-medium",
	})
	if err != nil {
		t.Fatalf("marshal command: %v", err)
	}

	ack := l.processControlLine(string(cmd))
	if ack.Status != "error" {
		t.Fatalf("control status = %q, want error", ack.Status)
	}
	if got := l.config.Routing.Defaults.Model; got != "claude-opus-4-6" {
		t.Fatalf("default model changed to %q after rejected command", got)
	}
}
