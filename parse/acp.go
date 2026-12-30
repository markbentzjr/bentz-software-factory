package parse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/markbentzjr/noodle/internal/stringx"
)

// ACPAdapter parses Devin's newline-delimited ACP JSON-RPC stream. ACP tool
// calls, usage, and turn state are incremental, so the adapter keeps state
// across lines. Each stamp processor owns one adapter instance.
type ACPAdapter struct {
	initEmitted      bool
	foregroundActive bool
	running          bool
	terminalEmitted  bool
	terminalFromRPC  bool
	completionSeen   map[string]bool
	turnSequence     int

	tools     map[string]*acpToolState
	chunkText map[string]string
	finalSeen map[string]bool

	cumulativeCostUSD   float64
	cumulativeTokensIn  int
	cumulativeTokensOut int
	lastResultCostUSD   float64
	lastResultTokensIn  int
	lastResultTokensOut int
}

type acpLine struct {
	JSONRPC   string          `json:"jsonrpc"`
	ID        json.RawMessage `json:"id"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
	Result    json.RawMessage `json:"result"`
	Error     json.RawMessage `json:"error"`
	Timestamp json.RawMessage `json:"timestamp"`
	Injected  json.RawMessage `json:"_ts"`
}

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

// NewACPAdapter creates an initialized stateful Devin ACP adapter.
func NewACPAdapter() *ACPAdapter {
	adapter := &ACPAdapter{}
	adapter.ensureState()
	return adapter
}

func (a *ACPAdapter) ensureState() {
	if a.turnSequence == 0 {
		a.turnSequence = 1
	}
	if a.tools == nil {
		a.tools = map[string]*acpToolState{}
	}
	if a.chunkText == nil {
		a.chunkText = map[string]string{}
	}
	if a.finalSeen == nil {
		a.finalSeen = map[string]bool{}
	}
	if a.completionSeen == nil {
		a.completionSeen = map[string]bool{}
	}
}

// Parse converts one ACP JSON-RPC object into canonical events. Unknown ACP
// notifications and malformed JSON-RPC fragments are transport noise here, so
// they produce no events and no parse error.
func (a *ACPAdapter) Parse(line []byte) ([]CanonicalEvent, error) {
	var payload acpLine
	if err := json.Unmarshal(line, &payload); err != nil {
		return nil, nil
	}
	a.ensureState()

	ts := parseTimestamp(parseTimestampField(payload.Injected), parseTimestampField(payload.Timestamp))
	if len(payload.Error) != 0 && !isACPNull(payload.Error) {
		if strings.TrimSpace(payload.Method) == "" {
			return nil, nil
		}
		return []CanonicalEvent{{
			Type:      EventError,
			Message:   acpRPCErrorMessage(payload.Error),
			Timestamp: ts,
		}}, nil
	}
	if len(payload.Result) != 0 && !isACPNull(payload.Result) {
		return a.parseACPResult(payload.Result, payload.ID, ts), nil
	}

	switch strings.TrimSpace(payload.Method) {
	case "session/update":
		return a.parseACPSessionUpdate(payload.Params, ts), nil
	case "_cognition.ai/agent_stopped":
		return a.parseACPAgentStopped(payload.Params, ts), nil
	default:
		return nil, nil
	}
}

func (a *ACPAdapter) parseACPResult(raw json.RawMessage, id json.RawMessage, ts time.Time) []CanonicalEvent {
	result, ok := acpObject(raw)
	if !ok {
		return nil
	}

	events := make([]CanonicalEvent, 0, 2)
	if acpString(result, "sessionId", "session_id") != "" {
		events = append(events, a.acpInitEvents(ts)...)
	}

	a.observeACPUsage(result)

	stopReason := acpString(result, "stopReason", "stop_reason")
	if stopReason != "" {
		identity := acpCompletionIdentity("rpc-result", id, raw)
		events = append(events, a.acpCompletionEvents(stopReason, result, ts, identity, false, true)...)
		return events
	}

	if acpString(result, "messageId", "message_id") != "" {
		a.startACPTurn()
	}
	return events
}

func (a *ACPAdapter) parseACPSessionUpdate(rawParams json.RawMessage, ts time.Time) []CanonicalEvent {
	events := a.acpInitEvents(ts)
	params, ok := acpObject(rawParams)
	if !ok {
		return events
	}

	updateRaw, ok := params["update"]
	if !ok || isACPNull(updateRaw) {
		if _, hasInlineKind := params["sessionUpdate"]; hasInlineKind {
			updateRaw = rawParams
		} else if _, hasInlineKind := params["session_update"]; hasInlineKind {
			updateRaw = rawParams
		} else {
			return events
		}
	}
	update, ok := acpObject(updateRaw)
	if !ok {
		return events
	}

	kind := stringx.Normalize(acpString(update, "sessionUpdate", "session_update", "type"))
	switch kind {
	case "agent_message_chunk", "agent_thought_chunk":
		a.startACPTurn()
		if event, ok := a.acpMessageChunk(kind, update, updateRaw, ts); ok {
			events = append(events, event)
		}
	case "user_message":
		a.startACPTurn()
		if event, ok := acpUserMessage(updateRaw, ts); ok {
			events = append(events, event)
		}
	case "agent_message", "agent_thought":
		a.startACPTurn()
		if event, ok := a.acpFinalMessage(kind, update, updateRaw, ts); ok {
			events = append(events, event)
		}
	case "tool_call", "tool_call_update":
		a.startACPTurn()
		events = append(events, a.acpToolUpdate(update, ts)...)
	case "usage_update":
		a.observeACPUsage(update)
	case "state_update":
		identity := acpCompletionIdentity("state-update", rawParams)
		events = append(events, a.acpStateUpdate(update, ts, identity)...)
	case "notice", "notification", "session_notice", "compaction", "compacted", "context_compaction", "context_compacted":
		if event, ok := acpNoticeEvent(kind, updateRaw, ts); ok {
			events = append(events, event)
		}
	default:
		// ACP extensions and client-only updates are intentionally ignored.
	}
	return events
}

func (a *ACPAdapter) acpInitEvents(ts time.Time) []CanonicalEvent {
	if a.initEmitted {
		return nil
	}
	a.initEmitted = true
	return []CanonicalEvent{{
		Type:      EventInit,
		Message:   "devin session started",
		Timestamp: ts,
	}}
}

func (a *ACPAdapter) startACPTurn() {
	if a.foregroundActive {
		return
	}
	a.foregroundActive = true
	a.running = false
	a.terminalEmitted = false
	a.terminalFromRPC = false
	a.completionSeen = map[string]bool{}
	a.chunkText = map[string]string{}
}

func (a *ACPAdapter) finishACPTurn() {
	a.foregroundActive = false
	a.running = false
	a.turnSequence++
	a.chunkText = map[string]string{}
}

func (a *ACPAdapter) acpMessageChunk(kind string, update map[string]json.RawMessage, updateRaw json.RawMessage, ts time.Time) (CanonicalEvent, bool) {
	text := extractACPText(updateRaw)
	if text == "" {
		return CanonicalEvent{}, false
	}
	baseKind := strings.TrimSuffix(kind, "_chunk")
	messageID := acpMessageID(update)
	streamKey := acpMessageStreamKey(baseKind, messageID)
	a.chunkText[streamKey] += text
	return CanonicalEvent{
		Type:      EventDelta,
		Message:   text,
		Timestamp: ts,
	}, true
}

func (a *ACPAdapter) acpFinalMessage(kind string, update map[string]json.RawMessage, updateRaw json.RawMessage, ts time.Time) (CanonicalEvent, bool) {
	text := strings.TrimSpace(extractACPText(updateRaw))
	if text == "" {
		return CanonicalEvent{}, false
	}

	messageID := acpMessageID(update)
	finalKey := strconv.Itoa(a.turnSequence) + "\x00" + kind + "\x00" + messageID + "\x00" + text
	if a.finalSeen[finalKey] {
		return CanonicalEvent{}, false
	}
	a.finalSeen[finalKey] = true

	streamKey := acpMessageStreamKey(kind, messageID)
	streamed := strings.TrimSpace(a.chunkText[streamKey])
	if streamed == "" && messageID != "" {
		if fallbackStreamed, ok := a.chunkText[acpMessageStreamKey(kind, "")]; ok {
			streamed = strings.TrimSpace(fallbackStreamed)
		}
	}
	if streamed != "" {
		if streamed == text {
			delete(a.chunkText, streamKey)
			delete(a.chunkText, acpMessageStreamKey(kind, ""))
			return CanonicalEvent{}, false
		}
		if strings.HasPrefix(text, streamed) {
			if suffix := strings.TrimSpace(text[len(streamed):]); suffix != "" {
				text = suffix
				delete(a.chunkText, streamKey)
				delete(a.chunkText, acpMessageStreamKey(kind, ""))
				return CanonicalEvent{
					Type:      EventAction,
					Message:   "text:" + text,
					Timestamp: ts,
				}, true
			}
		}
	}
	return CanonicalEvent{
		Type:      EventAction,
		Message:   "text:" + text,
		Timestamp: ts,
	}, true
}

func acpUserMessage(updateRaw json.RawMessage, ts time.Time) (CanonicalEvent, bool) {
	text := strings.TrimSpace(extractACPText(updateRaw))
	if text == "" || isInterruptNotice(text) {
		return CanonicalEvent{}, false
	}
	return CanonicalEvent{
		Type:      EventAction,
		Message:   "user:" + text,
		Timestamp: ts,
	}, true
}

func acpNoticeEvent(kind string, updateRaw json.RawMessage, ts time.Time) (CanonicalEvent, bool) {
	text := strings.TrimSpace(extractACPText(updateRaw))
	if text == "" {
		if update, ok := acpObject(updateRaw); ok {
			for _, key := range []string{"notice", "notification", "body", "detail", "reason"} {
				if nested, ok := update[key]; ok && !isACPNull(nested) {
					text = strings.TrimSpace(extractACPText(nested))
					if text != "" {
						break
					}
				}
			}
		}
	}
	if text == "" {
		switch kind {
		case "compaction", "compacted", "context_compaction", "context_compacted":
			text = "context compacted"
		default:
			return CanonicalEvent{}, false
		}
	}
	return CanonicalEvent{
		Type:      EventAction,
		Message:   "text:" + text,
		Timestamp: ts,
	}, true
}

func (a *ACPAdapter) acpStateUpdate(update map[string]json.RawMessage, ts time.Time, identity string) []CanonicalEvent {
	state := stringx.Normalize(extractACPState(update))
	switch state {
	case "running":
		if !a.foregroundActive {
			a.startACPTurn()
		}
		if a.running {
			return nil
		}
		a.running = true
		return []CanonicalEvent{{
			Type:      EventAction,
			Message:   "text:turn started",
			Timestamp: ts,
		}}
	case "idle":
		a.running = false
		stopReason := extractACPStopReason(update)
		if stopReason == "" {
			if rawError, ok := update["error"]; ok && !isACPNull(rawError) {
				stopReason = "error"
			}
		}
		if stopReason == "" {
			stopReason = "end_turn"
		}
		return a.acpCompletionEvents(stopReason, update, ts, identity, true, false)
	case "error", "failed", "failure":
		return a.acpCompletionEvents("error", update, ts, identity, true, false)
	default:
		return nil
	}
}

func (a *ACPAdapter) acpCompletionEvents(stopReason string, source map[string]json.RawMessage, ts time.Time, identity string, requireActiveTurn bool, fromRPCResult bool) []CanonicalEvent {
	classification := classifyACPStopReason(stopReason)
	if a.completionSeen[identity] {
		return nil
	}
	if classification != "error" {
		if requireActiveTurn && !a.foregroundActive {
			return nil
		}
		if a.terminalEmitted && (!fromRPCResult || !a.terminalFromRPC) {
			return nil
		}
	}
	a.completionSeen[identity] = true
	if classification != "error" {
		a.terminalEmitted = true
		a.terminalFromRPC = fromRPCResult
	}
	turnSequence := uint64(a.turnSequence)
	a.finishACPTurn()

	switch classification {
	case "cancelled":
		return []CanonicalEvent{{
			Type:         EventCancelled,
			Message:      "cancelled",
			Timestamp:    ts,
			TurnSequence: turnSequence,
		}}
	case "error":
		return []CanonicalEvent{{
			Type:         EventError,
			Message:      acpTurnErrorMessage(stopReason, source),
			Timestamp:    ts,
			Terminal:     true,
			TurnSequence: turnSequence,
		}}
	default:
		cost, tokensIn, tokensOut := a.acpUsageDiff()
		return []CanonicalEvent{{
			Type:         EventResult,
			Message:      "turn complete",
			Timestamp:    ts,
			CostUSD:      cost,
			TokensIn:     tokensIn,
			TokensOut:    tokensOut,
			TurnSequence: turnSequence,
		}}
	}
}

func (a *ACPAdapter) parseACPAgentStopped(rawParams json.RawMessage, ts time.Time) []CanonicalEvent {
	params, ok := acpObject(rawParams)
	if !ok {
		return nil
	}
	stopReason, terminal := acpAgentStoppedStopReason(params)
	if !terminal {
		return nil
	}
	identity := acpCompletionIdentity("agent-stopped", rawParams)
	return a.acpCompletionEvents(stopReason, params, ts, identity, false, false)
}

func acpCompletionIdentity(kind string, parts ...json.RawMessage) string {
	hash := sha256.New()
	hash.Write([]byte(kind))
	for _, part := range parts {
		hash.Write([]byte{0})
		hash.Write(part)
	}
	return kind + ":" + hex.EncodeToString(hash.Sum(nil))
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

func (a *ACPAdapter) observeACPUsage(container map[string]json.RawMessage) {
	usage := container
	if raw, ok := container["usage"]; ok {
		if nested, nestedOK := acpObject(raw); nestedOK {
			usage = nested
		}
	}

	if cost, ok := extractACPCost(usage); ok {
		a.cumulativeCostUSD = cost
	} else if cost, ok := extractACPCost(container); ok {
		a.cumulativeCostUSD = cost
	}
	if used, ok := acpInt(usage, "used", "tokensIn", "tokens_in", "inputTokens", "input_tokens"); ok {
		a.cumulativeTokensIn = used
	} else if used, ok := acpInt(container, "used", "tokensIn", "tokens_in", "inputTokens", "input_tokens"); ok {
		a.cumulativeTokensIn = used
	}
	if output, ok := acpInt(usage, "tokensOut", "tokens_out", "outputTokens", "output_tokens", "completionTokens", "completion_tokens"); ok {
		a.cumulativeTokensOut = output
	} else if output, ok := acpInt(container, "tokensOut", "tokens_out", "outputTokens", "output_tokens", "completionTokens", "completion_tokens"); ok {
		a.cumulativeTokensOut = output
	}
}

func (a *ACPAdapter) acpUsageDiff() (float64, int, int) {
	cost := a.cumulativeCostUSD - a.lastResultCostUSD
	if cost < 0 {
		cost = a.cumulativeCostUSD
	}
	cost = math.Round(cost*1e9) / 1e9
	if cost < 0.0000000001 {
		cost = 0
	}
	tokensIn := a.cumulativeTokensIn - a.lastResultTokensIn
	if tokensIn < 0 {
		tokensIn = a.cumulativeTokensIn
	}
	tokensOut := a.cumulativeTokensOut - a.lastResultTokensOut
	if tokensOut < 0 {
		tokensOut = a.cumulativeTokensOut
	}

	a.lastResultCostUSD = a.cumulativeCostUSD
	a.lastResultTokensIn = a.cumulativeTokensIn
	a.lastResultTokensOut = a.cumulativeTokensOut
	return cost, tokensIn, tokensOut
}

func classifyACPStopReason(stopReason string) string {
	normalized := strings.NewReplacer("-", "_", " ", "_").Replace(stringx.Normalize(stopReason))
	switch normalized {
	case "cancelled", "canceled", "aborted", "interrupt", "interrupted", "user_cancelled", "user_canceled":
		return "cancelled"
	case "error", "failed", "failure", "refusal", "refused":
		return "error"
	}
	if strings.Contains(normalized, "error") || strings.Contains(normalized, "fail") || strings.Contains(normalized, "refus") {
		return "error"
	}
	return "success"
}

func acpTurnErrorMessage(stopReason string, source map[string]json.RawMessage) string {
	for _, key := range []string{"error", "message", "detail", "reason"} {
		if raw, ok := source[key]; ok && !isACPNull(raw) {
			if message := extractFlexibleMessage(raw); message != "" {
				return message
			}
		}
	}
	normalized := stringx.Normalize(stopReason)
	if normalized != "" && normalized != "error" && normalized != "failed" && normalized != "failure" {
		return "turn failed: " + strings.TrimSpace(stopReason)
	}
	return "turn failed"
}

func acpAgentStoppedStopReason(params map[string]json.RawMessage) (string, bool) {
	stopReason := strings.NewReplacer("-", "_", " ", "_").Replace(stringx.Normalize(acpString(params, "stopReason", "stop_reason")))
	switch stopReason {
	case "end_turn", "stop", "stop_sequence", "max_tokens", "max_turn_requests", "complete", "completed", "success":
		return "end_turn", true
	}
	switch classifyACPStopReason(stopReason) {
	case "cancelled":
		return "cancelled", true
	case "error":
		return "error", true
	}
	for _, key := range []string{"status", "state", "result", "outcome"} {
		normalized := strings.NewReplacer("-", "_", " ", "_").Replace(stringx.Normalize(acpString(params, key)))
		switch normalized {
		case "success", "succeeded", "complete", "completed", "finished", "end_turn":
			return "end_turn", true
		case "cancelled", "canceled", "aborted", "interrupt", "interrupted", "user_cancelled", "user_canceled":
			return "cancelled", true
		case "error", "failed", "failure":
			return "error", true
		}
	}
	if value, ok := acpBool(params, "success", "succeeded", "ok"); ok {
		if value {
			return "end_turn", true
		}
		return "error", true
	}
	return "", false
}

func extractACPState(update map[string]json.RawMessage) string {
	for _, key := range []string{"state", "status", "sessionState", "session_state"} {
		raw, ok := update[key]
		if !ok || isACPNull(raw) {
			continue
		}
		if value := acpRawString(raw); value != "" {
			return value
		}
		if nested, nestedOK := acpObject(raw); nestedOK {
			if value := extractACPState(nested); value != "" {
				return value
			}
		}
	}
	if nested, ok := acpObject(update["stateUpdate"]); ok {
		return extractACPState(nested)
	}
	if nested, ok := acpObject(update["state_update"]); ok {
		return extractACPState(nested)
	}
	return ""
}

func extractACPStopReason(update map[string]json.RawMessage) string {
	if value := acpString(update, "stopReason", "stop_reason"); value != "" {
		return value
	}
	for _, key := range []string{"state", "stateUpdate", "state_update"} {
		if nested, ok := acpObject(update[key]); ok {
			if value := acpString(nested, "stopReason", "stop_reason"); value != "" {
				return value
			}
		}
	}
	return ""
}

func acpMessageID(update map[string]json.RawMessage) string {
	return acpString(update, "messageId", "message_id")
}

func acpMessageStreamKey(kind, messageID string) string {
	return kind + "\x00" + messageID
}

func acpRPCErrorMessage(raw json.RawMessage) string {
	if message := extractFlexibleMessage(raw); message != "" {
		return message
	}
	return "devin ACP error"
}

func acpObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	if len(raw) == 0 || isACPNull(raw) {
		return nil, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, false
	}
	return object, true
}

func isACPNull(raw json.RawMessage) bool {
	return strings.TrimSpace(string(raw)) == "null"
}

func acpString(object map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		raw, ok := object[key]
		if !ok || isACPNull(raw) {
			continue
		}
		if value := acpRawString(raw); value != "" {
			return value
		}
	}
	return ""
}

func acpRawString(raw json.RawMessage) string {
	return strings.TrimSpace(acpRawText(raw))
}

func acpRawText(raw json.RawMessage) string {
	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String()
	}
	return ""
}

func acpBool(object map[string]json.RawMessage, keys ...string) (bool, bool) {
	for _, key := range keys {
		raw, ok := object[key]
		if !ok || isACPNull(raw) {
			continue
		}
		var value bool
		if err := json.Unmarshal(raw, &value); err == nil {
			return value, true
		}
	}
	return false, false
}

func acpInt(object map[string]json.RawMessage, keys ...string) (int, bool) {
	for _, key := range keys {
		raw, ok := object[key]
		if !ok || isACPNull(raw) {
			continue
		}
		if value, ok := acpNumeric(raw); ok {
			return int(value), true
		}
	}
	return 0, false
}

func acpNumeric(raw json.RawMessage) (float64, bool) {
	var number float64
	if err := json.Unmarshal(raw, &number); err == nil {
		return number, true
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func extractACPCost(usage map[string]json.RawMessage) (float64, bool) {
	for _, key := range []string{"costUsd", "costUSD", "cost_usd", "totalCostUsd", "total_cost_usd"} {
		if raw, ok := usage[key]; ok && !isACPNull(raw) {
			return acpNumeric(raw)
		}
	}
	raw, ok := usage["cost"]
	if !ok || isACPNull(raw) {
		return 0, false
	}
	if value, ok := acpNumeric(raw); ok {
		return value, true
	}
	costObject, ok := acpObject(raw)
	if !ok {
		return 0, false
	}
	if currency := stringx.Normalize(acpString(costObject, "currency")); currency != "" && currency != "usd" {
		return 0, false
	}
	for _, key := range []string{"amount", "value", "usd", "total"} {
		if amountRaw, ok := costObject[key]; ok && !isACPNull(amountRaw) {
			return acpNumeric(amountRaw)
		}
	}
	return 0, false
}

func extractACPText(raw json.RawMessage) string {
	if len(raw) == 0 || isACPNull(raw) {
		return ""
	}

	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}

	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err == nil {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			if part := strings.TrimSpace(extractACPText(item)); part != "" {
				parts = append(parts, part)
			}
		}
		return strings.Join(parts, "\n")
	}

	object, ok := acpObject(raw)
	if !ok {
		return ""
	}
	for _, key := range []string{"text", "message"} {
		if rawText, ok := object[key]; ok && !isACPNull(rawText) {
			if value := acpRawText(rawText); value != "" {
				return value
			}
			if value := extractACPText(rawText); value != "" {
				return value
			}
		}
	}
	for _, key := range []string{"content", "delta", "parts"} {
		if nested, ok := object[key]; ok && !isACPNull(nested) {
			if value := extractACPText(nested); value != "" {
				return value
			}
		}
	}
	return ""
}

func extractACPCommand(raw json.RawMessage) string {
	object, ok := acpInputObject(raw)
	if !ok {
		var command string
		if err := json.Unmarshal(raw, &command); err == nil {
			return strings.TrimSpace(command)
		}
		return ""
	}
	for _, key := range []string{"command", "cmd"} {
		if rawCommand, ok := object[key]; ok && !isACPNull(rawCommand) {
			if command := acpCommandString(rawCommand); command != "" {
				return command
			}
		}
	}
	return ""
}

func acpCommandString(raw json.RawMessage) string {
	var command string
	if err := json.Unmarshal(raw, &command); err == nil {
		return strings.TrimSpace(command)
	}
	var parts []string
	if err := json.Unmarshal(raw, &parts); err == nil {
		cleaned := make([]string, 0, len(parts))
		for _, part := range parts {
			if part = strings.TrimSpace(part); part != "" {
				cleaned = append(cleaned, part)
			}
		}
		return strings.Join(cleaned, " ")
	}
	return ""
}

func extractACPPath(input json.RawMessage, locations json.RawMessage) string {
	if object, ok := acpInputObject(input); ok {
		for _, key := range []string{"path", "filePath", "file_path", "filename", "file"} {
			if path := acpString(object, key); path != "" {
				return path
			}
		}
	}

	var entries []json.RawMessage
	if err := json.Unmarshal(locations, &entries); err == nil {
		for _, entry := range entries {
			var path string
			if err := json.Unmarshal(entry, &path); err == nil && strings.TrimSpace(path) != "" {
				return strings.TrimSpace(path)
			}
			if object, ok := acpObject(entry); ok {
				if path := acpString(object, "path", "filePath", "file_path", "uri"); path != "" {
					return path
				}
			}
		}
	}
	return ""
}

func acpInputObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	if object, ok := acpObject(raw); ok {
		return object, true
	}
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err != nil || strings.TrimSpace(encoded) == "" {
		return nil, false
	}
	return acpObject(json.RawMessage(encoded))
}
