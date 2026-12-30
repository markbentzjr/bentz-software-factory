package parse

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// LogAdapter parses one NDJSON line into canonical events.
type LogAdapter interface {
	Parse(line []byte) ([]CanonicalEvent, error)
}

// Registry resolves provider adapters by name.
type Registry struct {
	adapters map[string]LogAdapter
}

var codexLineTypes = map[string]struct{}{
	"event_msg":      {},
	"response_item":  {},
	"session_meta":   {},
	"turn_context":   {},
	"thread.started": {},
	"turn.started":   {},
	"turn.completed": {},
	"item.started":   {},
	"item.completed": {},
	"compacted":      {},
}

var claudeLineTypes = map[string]struct{}{
	"system":           {},
	"assistant":        {},
	"result":           {},
	"stream_event":     {},
	"user":             {},
	"rate_limit_event": {},
	"controlresponse":  {},
}

var (
	acpJSONRPCFragment = regexp.MustCompile(`"jsonrpc"\s*:\s*"2\.0"`)
	acpMethodFragment  = regexp.MustCompile(`"method"\s*:\s*"(session/update|_cognition\.ai/[^"]+)"`)
)

func NewRegistry() *Registry {
	return &Registry{
		adapters: map[string]LogAdapter{
			"claude": ClaudeAdapter{},
			"codex":  CodexAdapter{},
			"devin":  NewACPAdapter(),
		},
	}
}

func (r *Registry) Register(provider string, adapter LogAdapter) {
	if r.adapters == nil {
		r.adapters = map[string]LogAdapter{}
	}
	r.adapters[provider] = adapter
}

func (r *Registry) AdapterForProvider(provider string) (LogAdapter, bool) {
	adapter, ok := r.adapters[provider]
	return adapter, ok
}

// ParseLine detects the provider and parses one line with that adapter.
func (r *Registry) ParseLine(line []byte) (string, []CanonicalEvent, error) {
	provider, err := DetectProvider(line)
	if err != nil {
		return "", nil, err
	}

	adapter, ok := r.AdapterForProvider(provider)
	if !ok {
		return "", nil, fmt.Errorf("adapter not found for provider %q", provider)
	}

	events, err := adapter.Parse(line)
	if err != nil {
		return "", nil, err
	}
	return provider, events, nil
}

// DetectProvider picks the best adapter from a line's provider-specific envelope.
func DetectProvider(line []byte) (string, error) {
	var probe struct {
		Type    string `json:"type"`
		JSONRPC string `json:"jsonrpc"`
		Method  string `json:"method"`
	}
	if err := json.Unmarshal(line, &probe); err != nil {
		if acpJSONRPCFragment.Match(line) || acpMethodFragment.Match(line) {
			return "devin", nil
		}
		return "", fmt.Errorf("parse NDJSON line: %w", err)
	}

	method := strings.TrimSpace(probe.Method)
	if probe.JSONRPC == "2.0" || method == "session/update" || strings.HasPrefix(method, "_cognition.ai/") {
		return "devin", nil
	}

	lineType := strings.TrimSpace(probe.Type)
	if lineType == "" {
		return "", fmt.Errorf("provider unresolved for line type: missing type")
	}

	if _, ok := codexLineTypes[lineType]; ok {
		return "codex", nil
	}
	if _, ok := claudeLineTypes[lineType]; ok {
		return "claude", nil
	}

	// Claude transport control responses can appear with type variants across
	// provider/runtime versions; route these variants to Claude and drop them
	// in the adapter as non-canonical noise.
	switch strings.ToLower(lineType) {
	case "controlresponse", "control_response":
		return "claude", nil
	}

	return "", fmt.Errorf("provider unresolved for line type %q", lineType)
}
