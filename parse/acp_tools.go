package parse

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/markbentzjr/noodle/internal/stringx"
)

type acpToolState struct {
	id         string
	title      string
	name       string
	kind       string
	status     string
	input      json.RawMessage
	locations  json.RawMessage
	outputText string
	errorText  string

	emittedSummaries map[string]bool
	failureEmitted   bool
	cancelEmitted    bool
}

func (a *ACPAdapter) acpToolUpdate(update map[string]json.RawMessage, ts time.Time) []CanonicalEvent {
	fields := acpMergedToolFields(update)
	key := stringx.FirstNonEmpty(
		acpString(fields, "toolCallId", "tool_call_id", "toolCallID", "callId", "call_id", "id"),
		"anonymous:"+acpString(fields, "name", "toolName", "tool_name")+"|"+acpString(fields, "title"),
	)
	state := a.tools[key]
	if state == nil {
		state = &acpToolState{emittedSummaries: map[string]bool{}}
		a.tools[key] = state
	}
	mergeACPToolState(state, fields)

	events := make([]CanonicalEvent, 0, 2)
	summary := summarizeACPTool(state)
	if summary != "" && shouldEmitACPToolSummary(state, summary) && !state.emittedSummaries[summary] {
		state.emittedSummaries[summary] = true
		events = append(events, CanonicalEvent{
			Type:      EventAction,
			Message:   summary,
			Timestamp: ts,
		})
	}

	status := stringx.Normalize(state.status)
	if isACPToolFailure(status) && !state.failureEmitted {
		state.failureEmitted = true
		events = append(events, CanonicalEvent{
			Type:      EventError,
			Message:   acpToolFailureMessage(state),
			Timestamp: ts,
		})
	}
	if isACPToolCancelled(status) && !state.cancelEmitted {
		state.cancelEmitted = true
		events = append(events, CanonicalEvent{
			Type:      EventAction,
			Message:   "text:" + acpToolCancelName(state) + " cancelled",
			Timestamp: ts,
		})
	}
	return events
}

func mergeACPToolState(state *acpToolState, fields map[string]json.RawMessage) {
	if value := acpString(fields, "toolCallId", "tool_call_id", "toolCallID", "callId", "call_id", "id"); value != "" {
		state.id = value
	}
	if value := acpString(fields, "title"); value != "" {
		state.title = value
	}
	if value := acpString(fields, "name", "toolName", "tool_name"); value != "" {
		state.name = value
	}
	if value := acpString(fields, "kind"); value != "" {
		state.kind = value
	}
	if value := acpString(fields, "status"); value != "" {
		state.status = value
	}
	for _, key := range []string{"input", "rawInput", "raw_input", "arguments", "args"} {
		if raw, ok := fields[key]; ok && !isACPNull(raw) {
			state.input = raw
		}
	}
	if raw, ok := fields["locations"]; ok && !isACPNull(raw) {
		state.locations = raw
	}
	if raw, ok := fields["content"]; ok && !isACPNull(raw) {
		if text := strings.TrimSpace(extractACPText(raw)); text != "" {
			state.outputText = text
		}
	}
	for _, key := range []string{"rawOutput", "raw_output", "output"} {
		if raw, ok := fields[key]; ok && !isACPNull(raw) {
			if text := strings.TrimSpace(extractACPText(raw)); text != "" {
				state.outputText = text
			}
		}
	}
	for _, key := range []string{"error", "errorMessage", "error_message"} {
		if raw, ok := fields[key]; ok && !isACPNull(raw) {
			if text := extractFlexibleMessage(raw); text != "" {
				state.errorText = text
			}
		}
	}
}

func acpMergedToolFields(update map[string]json.RawMessage) map[string]json.RawMessage {
	merged := map[string]json.RawMessage{}
	nestedKeys := []string{"toolCall", "tool_call", "toolCallUpdate", "tool_call_update", "tool_update", "call", "tool"}
	nestedKeySet := map[string]bool{}
	for _, key := range nestedKeys {
		nestedKeySet[key] = true
		if nested, ok := acpObject(update[key]); ok {
			for nestedKey, value := range nested {
				merged[nestedKey] = value
			}
		}
	}
	for key, value := range update {
		if nestedKeySet[key] {
			continue
		}
		merged[key] = value
	}
	return merged
}

func summarizeACPTool(state *acpToolState) string {
	command := normalizeShellCommand(extractACPCommand(state.input))
	if command != "" && (isACPExecuteTool(state.kind, state.name) || (state.kind == "" && state.name == "")) {
		return "$ " + command
	}

	if canonical := canonicalACPFileTool(state.kind, state.name); canonical != "" {
		if path := extractACPPath(state.input, state.locations); path != "" {
			return canonical + " " + path
		}
		return canonical
	}

	if title := strings.TrimSpace(state.title); title != "" {
		return title
	}
	if name := strings.TrimSpace(state.name); name != "" {
		return name
	}
	if kind := strings.TrimSpace(state.kind); kind != "" {
		return kind
	}
	return "tool"
}

func shouldEmitACPToolSummary(state *acpToolState, summary string) bool {
	status := stringx.Normalize(state.status)
	terminal := isACPToolFailure(status) || isACPToolCancelled(status) || status == "completed" || status == "complete" || status == "success" || status == "succeeded"
	if summary == "tool" {
		return terminal
	}
	if isACPExecuteTool(state.kind, state.name) && extractACPCommand(state.input) == "" {
		return terminal
	}
	if canonicalACPFileTool(state.kind, state.name) != "" && extractACPPath(state.input, state.locations) == "" {
		return terminal
	}
	return true
}

func isACPExecuteTool(kind, name string) bool {
	for _, value := range []string{kind, name} {
		normalized := strings.NewReplacer("_", "", "-", "", " ", "").Replace(stringx.Normalize(value))
		switch normalized {
		case "execute", "exec", "shell", "bash", "terminal", "command", "run", "executecommand", "runcommand", "execcommand", "shellcommand", "bashcommand":
			return true
		}
	}
	return false
}

func canonicalACPFileTool(kind, name string) string {
	for _, value := range []string{kind, name} {
		normalized := strings.NewReplacer("_", "", "-", "", " ", "").Replace(stringx.Normalize(value))
		switch normalized {
		case "read", "readfile", "fileread", "fsread":
			return "Read"
		case "write", "writefile", "filewrite", "fswrite":
			return "Write"
		case "edit", "editfile", "fileedit", "fsedit", "multiedit", "applypatch", "patch":
			return "Edit"
		}
	}
	return ""
}

func isACPToolFailure(status string) bool {
	return status == "failed" || status == "failure" || status == "error"
}

func isACPToolCancelled(status string) bool {
	return status == "cancelled" || status == "canceled"
}

func acpToolFailureMessage(state *acpToolState) string {
	if detail := strings.TrimSpace(state.errorText); detail != "" {
		return detail
	}
	if detail := strings.TrimSpace(state.outputText); detail != "" && looksLikeErrorText(detail) {
		return detail
	}
	name := stringx.FirstNonEmpty(state.title, state.name, state.kind, "tool")
	return name + " failed"
}

func acpToolCancelName(state *acpToolState) string {
	return stringx.FirstNonEmpty(state.name, state.title, state.kind, "tool")
}
