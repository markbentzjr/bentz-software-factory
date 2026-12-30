package loop

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/poteto/noodle/config"
)

func TestDefaultDependenciesDoesNotRegisterDevinRuntime(t *testing.T) {
	cfg, err := config.Parse([]byte(`
[runtime.devin]
org_id = "org-123"
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))

	deps := defaultDependencies(t.TempDir(), t.TempDir(), "noodle", cfg, logger, nil)
	if _, ok := deps.Runtimes["devin"]; ok {
		t.Fatal("devin runtime should not be registered before its dispatcher exists")
	}
	if !strings.Contains(logs.String(), "devin runtime configured but dispatcher is not implemented") {
		t.Fatalf("expected devin dispatcher warning, got %q", logs.String())
	}
	if _, ok := deps.Runtimes["process"]; !ok {
		t.Fatal("process runtime should still be registered")
	}
}

func TestProviderConfigsFromConfigIncludesDevin(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Agents.Claude.Path = "/claude/bin"
	cfg.Agents.Claude.Args = []string{"--claude"}
	cfg.Agents.Codex.Path = "/codex/bin"
	cfg.Agents.Codex.Args = []string{"--codex"}
	cfg.Agents.Devin.Path = "/devin/bin"
	cfg.Agents.Devin.Args = []string{"--devin"}

	configs := providerConfigsFromConfig(cfg)
	if configs.Devin.Path != "/devin/bin" {
		t.Fatalf("devin path = %q, want /devin/bin", configs.Devin.Path)
	}
	if len(configs.Devin.Args) != 1 || configs.Devin.Args[0] != "--devin" {
		t.Fatalf("devin args = %#v", configs.Devin.Args)
	}
	if configs.Claude.Path != "/claude/bin" || configs.Codex.Path != "/codex/bin" {
		t.Fatalf("existing provider wiring changed: %#v", configs)
	}
}
