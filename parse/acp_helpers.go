package parse

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/markbentzjr/noodle/internal/stringx"
)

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
