package config

import (
	"strings"
	"testing"
)

func TestDevinRoutingPolicyUsesRemainingModelsAsFallbacks(t *testing.T) {
	policy, err := DevinRoutingPolicy("swe-2-medium")
	if err != nil {
		t.Fatalf("DevinRoutingPolicy: %v", err)
	}
	if policy.Provider != "devin" || policy.Model != "swe-2-medium" {
		t.Fatalf("policy = %+v, want Devin SWE-2 Medium", policy)
	}
	if got, want := strings.Join(policy.FallbackModels, ","), "swe-2-1-medium,gpt-6-luna-medium"; got != want {
		t.Fatalf("fallbacks = %q, want %q", got, want)
	}
	if got := DevinModelOptions()[0].Label; got != "SWE-2.1 Medium (medium thinking)" {
		t.Fatalf("first model label = %q, want medium-thinking variant", got)
	}
}
