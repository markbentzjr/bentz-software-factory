package config

import "testing"

func TestServerHostDefaultsAndNormalizes(t *testing.T) {
	defaultConfig, err := Parse(nil)
	if err != nil {
		t.Fatalf("Parse defaults: %v", err)
	}
	if defaultConfig.Server.Host != "127.0.0.1" {
		t.Fatalf("default server host = %q, want 127.0.0.1", defaultConfig.Server.Host)
	}

	configured, err := Parse([]byte(`
[server]
host = " 0.0.0.0 "
`))
	if err != nil {
		t.Fatalf("Parse configured host: %v", err)
	}
	if configured.Server.Host != "0.0.0.0" {
		t.Fatalf("configured server host = %q, want 0.0.0.0", configured.Server.Host)
	}
}
