package dispatcher

import (
	"encoding/json"
	"io"
)

// devinCloudEventStream writes synthetic ACP-shaped JSON-RPC objects. The
// objects are produced from REST polling data and are only a transport for the
// existing stamp/canonical pipeline.
type devinCloudEventStream struct {
	writer    io.Writer
	sessionID string
}

func (s *devinCloudEventStream) write(payload map[string]any) error {
	line, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.writer.Write(append(line, '\n'))
	return err
}

func (s *devinCloudEventStream) init(sessionID string) error {
	return s.write(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"result": map[string]any{
			"sessionId": sessionID,
		},
	})
}

func (s *devinCloudEventStream) update(update map[string]any) error {
	return s.write(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": s.sessionID,
			"update":    update,
		},
	})
}

func (s *devinCloudEventStream) completion(stopReason string) error {
	return s.write(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"result": map[string]any{
			"stopReason": stopReason,
		},
	})
}

func (s *devinCloudEventStream) state(state, stopReason, detail string) error {
	update := map[string]any{
		"sessionUpdate": "state_update",
		"state":         state,
	}
	if stopReason != "" {
		update["stopReason"] = stopReason
	}
	if detail != "" {
		update["error"] = detail
		update["message"] = detail
	}
	return s.update(update)
}

func (s *devinCloudEventStream) agentMessage(id, text string) error {
	return s.update(map[string]any{
		"sessionUpdate": "agent_message",
		"messageId":     id,
		"content": map[string]any{
			"type": "text",
			"text": text,
		},
	})
}

func (s *devinCloudEventStream) userMessage(id, text string) error {
	return s.update(map[string]any{
		"sessionUpdate": "user_message",
		"messageId":     id,
		"content": map[string]any{
			"type": "text",
			"text": text,
		},
	})
}
