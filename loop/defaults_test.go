package loop

import (
	"io"
	"log/slog"
	"testing"

	"github.com/markbentzjr/noodle/config"
)

func TestDefaultDependenciesRegistersDevinRuntime(t *testing.T) {
	t.Setenv("DEVIN_API_TOKEN", "test-token")
	cfg, err := config.Parse([]byte(`
[runtime.devin]
org_id = "org-123"
repository = "example/project"
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	deps := defaultDependencies(t.TempDir(), t.TempDir(), "noodle", cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if _, ok := deps.Runtimes["devin"]; !ok {
		t.Fatal("devin runtime should be registered")
	}
	if _, ok := deps.Runtimes["process"]; !ok {
		t.Fatal("process runtime should still be registered")
	}
}

func TestDefaultDependenciesSkipsIncompleteDevinRuntime(t *testing.T) {
	t.Setenv("DEVIN_API_TOKEN", "")
	cfg, err := config.Parse([]byte(`
[runtime.devin]
org_id = "org-123"
repository = "example/project"
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	deps := defaultDependencies(t.TempDir(), t.TempDir(), "noodle", cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if _, ok := deps.Runtimes["devin"]; ok {
		t.Fatal("devin runtime should not be registered without an API token")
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
