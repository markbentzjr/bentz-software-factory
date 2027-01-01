package config

import "testing"

func TestDevinModelPoolDefinitionsMatchRoutingModels(t *testing.T) {
	pools := DevinModelPools()
	if len(pools) != 2 {
		t.Fatalf("model pools = %d, want 2", len(pools))
	}
	if pools[0].Key != "swe" || pools[0].MaxConcurrent != MaxAgentCount {
		t.Fatalf("SWE pool = %#v, want a %d-session SWE pool", pools[0], MaxAgentCount)
	}
	if pools[1].Key != "gpt" || pools[1].MaxConcurrent != MaxAgentCount {
		t.Fatalf("GPT pool = %#v, want a %d-session GPT pool", pools[1], MaxAgentCount)
	}

	for _, option := range DevinModelOptions() {
		poolKey := DevinModelPoolFor(option.Model)
		if poolKey == "" {
			t.Errorf("model %q is not assigned to a pool", option.Model)
		}
	}
	if got := DevinModelPoolFor("SWE-2-FUTURE-MEDIUM"); got != "swe" {
		t.Errorf("future SWE model pool = %q, want swe", got)
	}
	if got := DevinModelPoolFor("unsupported"); got != "" {
		t.Errorf("unsupported model pool = %q, want empty", got)
	}
}
