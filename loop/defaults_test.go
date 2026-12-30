package loop

import (
	"testing"

	"github.com/poteto/noodle/config"
)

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
