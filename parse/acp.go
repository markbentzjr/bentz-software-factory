package parse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
