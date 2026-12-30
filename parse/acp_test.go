package parse

import (
	"math"
	"testing"
)

func parseACPTestLine(t *testing.T, adapter *ACPAdapter, line string) []CanonicalEvent {
	t.Helper()
	events, err := adapter.Parse([]byte(line))
	if err != nil {
		t.Fatalf("parse ACP line: %v", err)
	}
	return events
}

func drainACPTestInit(t *testing.T, adapter *ACPAdapter) {
	t.Helper()
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"sessionId":"session-1"}}`)
	if len(events) != 1 || events[0].Type != EventInit {
		t.Fatalf("init events = %#v, want one init", events)
	}
}

func assertACPTypeMessage(t *testing.T, events []CanonicalEvent, index int, wantType EventType, wantMessage string) {
	t.Helper()
	if len(events) <= index {
		t.Fatalf("missing event %d in %#v", index, events)
	}
	if events[index].Type != wantType {
		t.Fatalf("event %d type = %q, want %q", index, events[index].Type, wantType)
	}
	if events[index].Message != wantMessage {
		t.Fatalf("event %d message = %q, want %q", index, events[index].Message, wantMessage)
	}
}

func TestACPAdapterV1MessageAndStopReasonFlow(t *testing.T) {
	adapter := NewACPAdapter()

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"sessionId":"session-1"}}`)
	if len(events) != 1 {
		t.Fatalf("init event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventInit, "devin session started")

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"user_message","content":{"type":"text","text":"Fix the parser"}}}}`)
	if len(events) != 1 {
		t.Fatalf("user event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventAction, "user:Fix the parser")

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello, "}}}}`)
	if len(events) != 1 {
		t.Fatalf("first chunk event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventDelta, "Hello, ")

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"world"}}}}`)
	if len(events) != 1 {
		t.Fatalf("second chunk event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventDelta, "world")

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"agent_message","content":{"type":"text","text":"Hello, world"}}}}`)
	if len(events) != 0 {
		t.Fatalf("streamed final message emitted duplicate events: %#v", events)
	}

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"agent_thought","content":{"type":"text","text":"Check the tool schema"}}}}`)
	if len(events) != 1 {
		t.Fatalf("thought event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventAction, "text:Check the tool schema")

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":2,"result":{"stopReason":"end_turn"}}`)
	if len(events) != 1 {
		t.Fatalf("result event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventResult, "turn complete")
}

func TestACPAdapterV2StateCompletionAndCostDiffing(t *testing.T) {
	adapter := NewACPAdapter()

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":10,"result":{"messageId":"message-1"}}`)
	if len(events) != 0 {
		t.Fatalf("prompt acceptance emitted events: %#v", events)
	}

	runningLine := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"state_update","state":"running"}}}`
	events = parseACPTestLine(t, adapter, runningLine)
	if len(events) != 2 {
		t.Fatalf("first running event count = %d, want init plus turn started: %#v", len(events), events)
	}
	assertACPTypeMessage(t, events, 0, EventInit, "devin session started")
	assertACPTypeMessage(t, events, 1, EventAction, "text:turn started")

	events = parseACPTestLine(t, adapter, runningLine)
	if len(events) != 0 {
		t.Fatalf("repeated running emitted events: %#v", events)
	}

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"usage_update","usage":{"used":100,"cost":{"amount":0.25,"currency":"USD"}}}}}`)
	if len(events) != 0 {
		t.Fatalf("usage update emitted events: %#v", events)
	}

	idleEndTurn := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"state_update","state":"idle","stopReason":"end_turn"}}}`
	events = parseACPTestLine(t, adapter, idleEndTurn)
	if len(events) != 1 {
		t.Fatalf("idle event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventResult, "turn complete")
	if math.Abs(events[0].CostUSD-0.25) > 0.000001 {
		t.Fatalf("first cost diff = %f, want 0.25", events[0].CostUSD)
	}
	if events[0].TokensIn != 100 || events[0].TokensOut != 0 {
		t.Fatalf("first tokens = in %d out %d, want 100/0", events[0].TokensIn, events[0].TokensOut)
	}

	events = parseACPTestLine(t, adapter, idleEndTurn)
	if len(events) != 0 {
		t.Fatalf("repeated idle snapshot emitted events: %#v", events)
	}

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":11,"result":{"messageId":"message-2"}}`)
	if len(events) != 0 {
		t.Fatalf("second prompt acceptance emitted events: %#v", events)
	}
	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"usage_update","usage":{"used":250,"cost":{"amount":0.70,"currency":"USD"}}}}}`)
	if len(events) != 0 {
		t.Fatalf("second usage update emitted events: %#v", events)
	}
	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"state_update","state":"idle","stopReason":"max_tokens"}}}`)
	if len(events) != 1 {
		t.Fatalf("second idle event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventResult, "turn complete")
	if math.Abs(events[0].CostUSD-0.45) > 0.000001 {
		t.Fatalf("second cost diff = %f, want 0.45", events[0].CostUSD)
	}
	if events[0].TokensIn != 150 {
		t.Fatalf("second token diff = %d, want 150", events[0].TokensIn)
	}

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":12,"result":{"messageId":"message-3"}}`)
	if len(events) != 0 {
		t.Fatalf("third prompt acceptance emitted events: %#v", events)
	}
	events = parseACPTestLine(t, adapter, idleEndTurn)
	if len(events) != 1 {
		t.Fatalf("acceptance-only idle event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventResult, "turn complete")
}

func TestACPAdapterBareIdleCompletesActiveTurn(t *testing.T) {
	adapter := NewACPAdapter()
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":10,"result":{"messageId":"message-1"}}`)

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"session-1","update":{"sessionUpdate":"state_update","state":"idle"}}}`)
	if len(events) != 2 {
		t.Fatalf("bare idle event count = %d, want init plus result: %#v", len(events), events)
	}
	assertACPTypeMessage(t, events, 1, EventResult, "turn complete")
}

func TestACPAdapterV1StopReasonVariants(t *testing.T) {
	tests := []struct {
		name        string
		stopReason  string
		wantType    EventType
		wantMessage string
	}{
		{name: "end_turn", stopReason: "end_turn", wantType: EventResult, wantMessage: "turn complete"},
		{name: "max_tokens", stopReason: "max_tokens", wantType: EventResult, wantMessage: "turn complete"},
		{name: "cancelled", stopReason: "cancelled", wantType: EventCancelled, wantMessage: "cancelled"},
		{name: "error", stopReason: "error", wantType: EventError, wantMessage: "turn failed"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			adapter := NewACPAdapter()
			events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"stopReason":"`+test.stopReason+`"}}`)
			if len(events) != 1 {
				t.Fatalf("event count = %d, want 1", len(events))
			}
			assertACPTypeMessage(t, events, 0, test.wantType, test.wantMessage)
		})
	}
}

func TestACPAdapterV2CancelledAndErrorCompletions(t *testing.T) {
	t.Run("cancelled", func(t *testing.T) {
		adapter := NewACPAdapter()
		parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"messageId":"message-1"}}`)
		events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"cancelled"}}}`)
		if len(events) != 2 {
			t.Fatalf("cancel event count = %d, want init plus cancellation: %#v", len(events), events)
		}
		assertACPTypeMessage(t, events, 1, EventCancelled, "cancelled")
	})

	t.Run("error_is_not_a_result", func(t *testing.T) {
		adapter := NewACPAdapter()
		parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"messageId":"message-1"}}`)
		events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"error","error":{"message":"provider exploded"}}}}`)
		if len(events) != 2 {
			t.Fatalf("error event count = %d, want init plus error: %#v", len(events), events)
		}
		assertACPTypeMessage(t, events, 1, EventError, "provider exploded")
		for _, event := range events {
			if event.Type == EventResult {
				t.Fatalf("error completion emitted result: %#v", events)
			}
		}
	})
}

func TestACPAdapterSessionStateErrorMarksTerminalEvent(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"running"}}}`)

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"error","error":{"message":"remote session failed"}}}}`)
	if len(events) != 1 {
		t.Fatalf("state error event count = %d, want 1: %#v", len(events), events)
	}
	assertACPTypeMessage(t, events, 0, EventError, "remote session failed")
	if !events[0].Terminal {
		t.Fatal("session-level error event did not carry terminal=true")
	}
}

func TestACPAdapterTurnErrorMarksTerminalEvent(t *testing.T) {
	adapter := NewACPAdapter()
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"messageId":"message-1"}}`)
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"error","error":{"message":"provider exploded"}}}}`)
	if len(events) != 2 {
		t.Fatalf("turn error event count = %d, want init plus error: %#v", len(events), events)
	}
	assertACPTypeMessage(t, events, 1, EventError, "provider exploded")
	if !events[1].Terminal {
		t.Fatal("turn-level stopReason error did not carry terminal=true")
	}
}

func TestACPAdapterCompletionEventsCarryTurnSequence(t *testing.T) {
	adapter := NewACPAdapter()
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"messageId":"message-1"}}`)
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"cancelled"}}}`)
	if len(events) != 2 || events[1].Type != EventCancelled {
		t.Fatalf("cancellation events = %#v, want init plus cancellation", events)
	}
	if events[1].TurnSequence != 1 {
		t.Fatalf("first completion turn sequence = %d, want 1", events[1].TurnSequence)
	}

	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":2,"result":{"messageId":"message-2"}}`)
	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"end_turn"}}}`)
	if len(events) != 1 || events[0].Type != EventResult {
		t.Fatalf("second completion events = %#v, want result", events)
	}
	if events[0].TurnSequence != 2 {
		t.Fatalf("second completion turn sequence = %d, want 2", events[0].TurnSequence)
	}
}

func TestACPAdapterImmediateRPCCompletionsAreNotCollapsed(t *testing.T) {
	adapter := NewACPAdapter()
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":10,"result":{"stopReason":"end_turn"}}`)
	if len(events) != 1 || events[0].Type != EventResult || events[0].TurnSequence != 1 {
		t.Fatalf("first immediate completion = %#v, want turn 1 result", events)
	}
	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":11,"result":{"stopReason":"end_turn"}}`)
	if len(events) != 1 || events[0].Type != EventResult || events[0].TurnSequence != 2 {
		t.Fatalf("second immediate completion = %#v, want turn 2 result", events)
	}
	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":11,"result":{"stopReason":"end_turn"}}`)
	if len(events) != 0 {
		t.Fatalf("replayed RPC completion emitted duplicate events: %#v", events)
	}
}

func TestACPAdapterImmediateRPCCancellationsAreNotCollapsed(t *testing.T) {
	adapter := NewACPAdapter()
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":10,"result":{"stopReason":"cancelled"}}`)
	if len(events) != 1 || events[0].Type != EventCancelled || events[0].TurnSequence != 1 {
		t.Fatalf("first immediate cancellation = %#v, want turn 1 cancellation", events)
	}
	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":11,"result":{"stopReason":"cancelled"}}`)
	if len(events) != 1 || events[0].Type != EventCancelled || events[0].TurnSequence != 2 {
		t.Fatalf("second immediate cancellation = %#v, want turn 2 cancellation", events)
	}
}

func TestACPAdapterTerminalErrorAfterCancellationIsNotSuppressed(t *testing.T) {
	adapter := NewACPAdapter()
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"messageId":"message-1"}}`)
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"cancelled"}}}`)
	if len(events) != 2 || events[1].Type != EventCancelled {
		t.Fatalf("cancellation events = %#v, want init plus cancellation", events)
	}

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"error","error":{"message":"remote session failed"}}}}`)
	if len(events) != 1 {
		t.Fatalf("post-cancellation error count = %d, want 1: %#v", len(events), events)
	}
	assertACPTypeMessage(t, events, 0, EventError, "remote session failed")
	if !events[0].Terminal {
		t.Fatal("post-cancellation error did not carry terminal=true")
	}
}

func TestACPAdapterTerminalStateUpdatesWithoutForegroundActivity(t *testing.T) {
	t.Run("idle without an active turn is ignored", func(t *testing.T) {
		adapter := NewACPAdapter()
		events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"end_turn"}}}`)
		if len(events) != 1 {
			t.Fatalf("idle event count = %d, want init only: %#v", len(events), events)
		}
		assertACPTypeMessage(t, events, 0, EventInit, "devin session started")
	})

	t.Run("error fails terminally", func(t *testing.T) {
		adapter := NewACPAdapter()
		events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"state_update","state":"error","error":{"message":"remote session failed"}}}}`)
		if len(events) != 2 {
			t.Fatalf("error event count = %d, want init plus error: %#v", len(events), events)
		}
		assertACPTypeMessage(t, events, 1, EventError, "remote session failed")
		if !events[1].Terminal {
			t.Fatal("state error without foreground activity did not carry terminal=true")
		}
	})
}

func TestACPAdapterFailedAgentStoppedIsTerminal(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   string
	}{
		{name: "success false", params: `{"success":false,"error":{"message":"agent crashed"}}`, want: "agent crashed"},
		{name: "failed status", params: `{"status":"failed","reason":"remote stopped"}`, want: "remote stopped"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			adapter := NewACPAdapter()
			events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"_cognition.ai/agent_stopped","params":`+test.params+`}`)
			if len(events) != 1 {
				t.Fatalf("failed agent_stopped event count = %d, want 1: %#v", len(events), events)
			}
			assertACPTypeMessage(t, events, 0, EventError, test.want)
			if !events[0].Terminal {
				t.Fatal("failed agent_stopped did not carry terminal=true")
			}
		})
	}
}

func TestACPAdapterCancelledAgentStoppedIsNotFailure(t *testing.T) {
	adapter := NewACPAdapter()
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"_cognition.ai/agent_stopped","params":{"success":false,"stopReason":"cancelled"}}`)
	if len(events) != 1 {
		t.Fatalf("cancelled agent_stopped event count = %d, want 1: %#v", len(events), events)
	}
	assertACPTypeMessage(t, events, 0, EventCancelled, "cancelled")
}

func TestACPAdapterToolPatchStateAndDedupe(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call","toolCallId":"tool-1","kind":"execute","title":"Run tests","status":"pending"}}}`)
	if len(events) != 0 {
		t.Fatalf("incomplete execute tool emitted events: %#v", events)
	}

	patch := `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","toolCallId":"tool-1","input":{"command":"/bin/bash -lc \"go test ./...\""},"status":"in_progress"}}}`
	events = parseACPTestLine(t, adapter, patch)
	if len(events) != 1 {
		t.Fatalf("patched tool event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventAction, "$ go test ./...")

	events = parseACPTestLine(t, adapter, patch)
	if len(events) != 0 {
		t.Fatalf("repeated tool patch emitted duplicate events: %#v", events)
	}

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","toolCallId":"tool-1","status":"completed"}}}`)
	if len(events) != 0 {
		t.Fatalf("tool completion emitted duplicate events: %#v", events)
	}
}

func TestACPAdapterToolSummaryFormats(t *testing.T) {
	tests := []struct {
		name   string
		update string
		want   string
	}{
		{
			name:   "read",
			update: `"sessionUpdate":"tool_call","toolCallId":"read-1","kind":"read","input":{"file_path":"README.md"},"status":"in_progress"`,
			want:   "Read README.md",
		},
		{
			name:   "write",
			update: `"sessionUpdate":"tool_call","toolCallId":"write-1","name":"write_file","input":{"path":"out.txt"},"status":"in_progress"`,
			want:   "Write out.txt",
		},
		{
			name:   "edit_from_location",
			update: `"sessionUpdate":"tool_call","toolCallId":"edit-1","kind":"edit","locations":[{"path":"parse/acp.go"}],"status":"in_progress"`,
			want:   "Edit parse/acp.go",
		},
		{
			name:   "title_fallback",
			update: `"sessionUpdate":"tool_call","toolCallId":"search-1","title":"Search open issues","status":"in_progress"`,
			want:   "Search open issues",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			adapter := NewACPAdapter()
			drainACPTestInit(t, adapter)
			line := `{"jsonrpc":"2.0","method":"session/update","params":{"update":{` + test.update + `}}}`
			events := parseACPTestLine(t, adapter, line)
			if len(events) != 1 {
				t.Fatalf("event count = %d, want 1: %#v", len(events), events)
			}
			assertACPTypeMessage(t, events, 0, EventAction, test.want)
		})
	}
}

func TestACPAdapterFailedAndCancelledTools(t *testing.T) {
	t.Run("failed", func(t *testing.T) {
		adapter := NewACPAdapter()
		drainACPTestInit(t, adapter)
		line := `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","toolCallId":"tool-1","kind":"execute","input":{"command":"false"},"status":"failed","error":{"message":"exit code 1"}}}}`
		events := parseACPTestLine(t, adapter, line)
		if len(events) != 2 {
			t.Fatalf("failed tool event count = %d, want action plus error: %#v", len(events), events)
		}
		assertACPTypeMessage(t, events, 0, EventAction, "$ false")
		assertACPTypeMessage(t, events, 1, EventError, "exit code 1")

		events = parseACPTestLine(t, adapter, line)
		if len(events) != 0 {
			t.Fatalf("repeated failed tool emitted events: %#v", events)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		adapter := NewACPAdapter()
		drainACPTestInit(t, adapter)
		line := `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","toolCallId":"tool-1","name":"execute","input":{"command":"sleep 99"},"status":"cancelled"}}}`
		events := parseACPTestLine(t, adapter, line)
		if len(events) != 2 {
			t.Fatalf("cancelled tool event count = %d, want action plus cancellation: %#v", len(events), events)
		}
		assertACPTypeMessage(t, events, 0, EventAction, "$ sleep 99")
		assertACPTypeMessage(t, events, 1, EventAction, "text:execute cancelled")

		events = parseACPTestLine(t, adapter, line)
		if len(events) != 0 {
			t.Fatalf("repeated cancelled tool emitted events: %#v", events)
		}
	})
}

func TestACPAdapterNoticesAndCompaction(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"notice","message":"Waiting for approval"}}}`)
	if len(events) != 1 {
		t.Fatalf("notice event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventAction, "text:Waiting for approval")

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"compaction"}}}`)
	if len(events) != 1 {
		t.Fatalf("compaction event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventAction, "text:context compacted")
}

func TestACPAdapterRPCErrorUnknownAndMalformedLines(t *testing.T) {
	adapter := NewACPAdapter()

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":9,"error":{"code":-32603,"message":"backend unavailable"}}`)
	if len(events) != 0 {
		t.Fatalf("client-RPC response error emitted canonical events: %#v", events)
	}

	for _, line := range []string{
		`{"jsonrpc":"2.0","method":"_cognition.ai/unknown","params":{"x":1}}`,
		`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"future_custom_update","value":1}}}`,
		`{"jsonrpc":"2.0","id":3,"result":{"unknown":"shape"}}`,
		`{"jsonrpc":"2.0","method":`,
		`not json at all`,
	} {
		events := parseACPTestLine(t, adapter, line)
		if len(events) != 0 && !(len(events) == 1 && events[0].Type == EventInit) {
			t.Fatalf("noise line %q emitted events: %#v", line, events)
		}
	}
}

func TestACPAdapterAgentStoppedRequiresClearSuccess(t *testing.T) {
	adapter := NewACPAdapter()
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"_cognition.ai/agent_stopped","params":{"status":"stopped"}}`)
	if len(events) != 0 {
		t.Fatalf("ambiguous agent_stopped emitted events: %#v", events)
	}

	events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"_cognition.ai/agent_stopped","params":{"success":true}}`)
	if len(events) != 1 {
		t.Fatalf("successful agent_stopped event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventResult, "turn complete")
}

func TestACPAdapterNonStreamedFinalMessageAndRepeatedFinalDedupe(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)
	line := `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message","content":{"type":"text","text":"Final answer"}}}}`

	events := parseACPTestLine(t, adapter, line)
	if len(events) != 1 {
		t.Fatalf("non-streamed final event count = %d, want 1", len(events))
	}
	assertACPTypeMessage(t, events, 0, EventAction, "text:Final answer")

	events = parseACPTestLine(t, adapter, line)
	if len(events) != 0 {
		t.Fatalf("repeated final emitted duplicate events: %#v", events)
	}
}

func TestDetectProviderACP(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{name: "jsonrpc_response", line: `{"jsonrpc":"2.0","id":1,"result":{"sessionId":"s"}}`},
		{name: "session_update_method", line: `{"method":"session/update","params":{}}`},
		{name: "cognition_method", line: `{"jsonrpc":"2.0","method":"_cognition.ai/agent_stopped","params":{}}`},
		{name: "malformed_jsonrpc_fragment", line: `{"jsonrpc":"2.0","method":`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provider, err := DetectProvider([]byte(test.line))
			if err != nil {
				t.Fatalf("detect provider: %v", err)
			}
			if provider != "devin" {
				t.Fatalf("provider = %q, want devin", provider)
			}
		})
	}
}

func TestRegistryUsesStatefulDevinAdapter(t *testing.T) {
	registry := NewRegistry()
	provider, events, err := registry.ParseLine([]byte(`{"jsonrpc":"2.0","id":1,"result":{"sessionId":"session-1"}}`))
	if err != nil {
		t.Fatalf("parse session response: %v", err)
	}
	if provider != "devin" {
		t.Fatalf("provider = %q, want devin", provider)
	}
	if len(events) != 1 || events[0].Type != EventInit {
		t.Fatalf("init events = %#v, want one init", events)
	}

	_, events, err = registry.ParseLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message","content":{"type":"text","text":"hello"}}}}`))
	if err != nil {
		t.Fatalf("parse session update: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want final message without repeated init: %#v", len(events), events)
	}
	assertACPTypeMessage(t, events, 0, EventAction, "text:hello")
}

func TestACPAdapterTimestampUsesInjectedStamp(t *testing.T) {
	adapter := NewACPAdapter()
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"sessionId":"session-1"},"_ts":"2026-03-04T12:00:00Z"}`)
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if got := events[0].Timestamp.Format("2006-01-02T15:04:05Z07:00"); got != "2026-03-04T12:00:00Z" {
		t.Fatalf("timestamp = %q, want injected stamp", got)
	}
}

func TestACPAdapterDoesNotEmitUserInterruptNotice(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)
	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"user_message","content":{"type":"text","text":"Request interrupted by user"}}}}`)
	if len(events) != 0 {
		t.Fatalf("interrupt notice emitted events: %#v", events)
	}
}

func TestACPAdapterUnknownSessionUpdateDoesNotError(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)
	events, err := adapter.Parse([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"available_commands_update","commands":[]}}}`))
	if err != nil {
		t.Fatalf("parse unknown update: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("unknown update emitted events: %#v", events)
	}
}

func TestACPAdapterNoiseDoesNotIncludeUnexpectedInitAfterInit(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)
	for _, line := range []string{
		`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"future_custom_update"}}}`,
		`{"jsonrpc":"2.0","method":"_cognition.ai/custom","params":{}}`,
	} {
		events := parseACPTestLine(t, adapter, line)
		if len(events) != 0 {
			t.Fatalf("noise emitted events: %#v", events)
		}
	}
}

func TestACPAdapterMultipleMessagesInOneTurn(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)
	lines := []string{
		`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"first"}}}}`,
		`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message","content":{"type":"text","text":"first"}}}}`,
		`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message","content":{"type":"text","text":"second"}}}}`,
	}
	var all []CanonicalEvent
	for _, line := range lines {
		all = append(all, parseACPTestLine(t, adapter, line)...)
	}
	if len(all) != 2 {
		t.Fatalf("event count = %d, want chunk delta plus unstreamed second action: %#v", len(all), all)
	}
	assertACPTypeMessage(t, all, 0, EventDelta, "first")
	assertACPTypeMessage(t, all, 1, EventAction, "text:second")
}

func TestACPAdapterAgentStoppedAndStopReasonDoNotDoubleComplete(t *testing.T) {
	t.Run("agent stopped first", func(t *testing.T) {
		adapter := NewACPAdapter()
		parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"READY"}}}}`)
		events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"_cognition.ai/agent_stopped","params":{"success":true}}`)
		if len(events) != 1 || events[0].Type != EventResult {
			t.Fatalf("agent stopped events = %#v, want one result", events)
		}
		events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":2,"result":{"stopReason":"end_turn"}}`)
		if len(events) != 0 {
			t.Fatalf("stop reason emitted duplicate completion: %#v", events)
		}
	})

	t.Run("stop reason first", func(t *testing.T) {
		adapter := NewACPAdapter()
		parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"READY"}}}}`)
		events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":2,"result":{"stopReason":"end_turn"}}`)
		if len(events) != 1 || events[0].Type != EventResult {
			t.Fatalf("stop reason events = %#v, want one result", events)
		}
		events = parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"_cognition.ai/agent_stopped","params":{"success":true}}`)
		if len(events) != 0 {
			t.Fatalf("agent stopped emitted duplicate completion: %#v", events)
		}
	})
}

func TestACPAdapterIdenticalFinalMessagesAcrossTurnsAreNotDropped(t *testing.T) {
	adapter := NewACPAdapter()
	drainACPTestInit(t, adapter)
	finalMessage := `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message","content":{"type":"text","text":"Done"}}}}`

	events := parseACPTestLine(t, adapter, finalMessage)
	if len(events) != 1 || events[0].Message != "text:Done" {
		t.Fatalf("first final events = %#v", events)
	}
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","id":1,"result":{"stopReason":"end_turn"}}`)
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"user_message","content":{"type":"text","text":"again"}}}}`)

	events = parseACPTestLine(t, adapter, finalMessage)
	if len(events) != 1 || events[0].Message != "text:Done" {
		t.Fatalf("second final events = %#v", events)
	}
}

func TestACPAdapterFinalMessageDedupesFallbackChunkStream(t *testing.T) {
	adapter := NewACPAdapter()
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello, "}}}}`)
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"world"}}}}`)

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message","messageId":"message-1","content":{"type":"text","text":"Hello, world"}}}}`)
	if len(events) != 0 {
		t.Fatalf("final message duplicated fallback chunk stream: %#v", events)
	}
}

func TestACPAdapterFinalMessageEmitsOnlyUnstreamedSuffix(t *testing.T) {
	adapter := NewACPAdapter()
	parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello"}}}}`)

	events := parseACPTestLine(t, adapter, `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message","content":{"type":"text","text":"Hello world"}}}}`)
	if len(events) != 1 || events[0].Message != "text:world" {
		t.Fatalf("suffix events = %#v, want text:world", events)
	}
}
