package loop

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/worktree"
)

// recordStageFailure performs the state transition for a stage failure:
// builds failure metadata and emits StageFailed + OrderFailed loop events.
// It does NOT classify the order — callers handle classification after calling
// this (classifyOrderHard, classifyCookMistake, etc.).
func (l *Loop) recordStageFailure(cook *cookHandle, reason string, orderClass OrderFailureClass, mistake *AgentMistakeEnvelope) error {
	if cook != nil {
		l.recordModelRateLimit(
			nonEmpty(cook.stage.Provider, l.config.Routing.Defaults.Provider),
			cook.stage.Model,
			reason,
		)
	}
	if err := l.persistStageFailureMetadata(cook, reason); err != nil {
		return err
	}
	failureMetadata := eventFailureMetadataForLoop(
		CycleFailureClassOrderHard,
		orderClass,
		mistake,
	)
	payload := StageFailedPayload{
		OrderID:    cook.orderID,
		StageIndex: cook.stageIndex,
		Reason:     reason,
		SessionID:  sessionIDPtr(cook),
		Failure:    &failureMetadata,
	}
	if mistake != nil {
		payload.AgentMistake = mistake
	}
	_ = l.events.Emit(LoopEventStageFailed, payload)
	_ = l.events.Emit(LoopEventOrderFailed, OrderFailedPayload{
		OrderID:      cook.orderID,
		Reason:       reason,
		AgentMistake: mistake,
		Failure:      &failureMetadata,
	})
	return nil
}

func (l *Loop) terminalFailureDetail(cook *cookHandle) string {
	if cook == nil || cook.session == nil {
		return ""
	}
	if detail := l.latestSessionErrorMessage(cook.session.ID()); detail != "" {
		return detail
	}
	return compactFailureDetail(cook.session.Outcome().Reason)
}

func (l *Loop) latestSessionErrorMessage(sessionID string) string {
	reader := event.NewEventReader(l.runtimeDir)
	events, err := reader.TailSession(sessionID, 30, event.EventFilter{
		Types: map[event.EventType]struct{}{event.EventAction: {}},
	})
	if err != nil || len(events) == 0 {
		return ""
	}
	lastAt := events[len(events)-1].Timestamp
	windowStart := len(events) - 5
	if windowStart < 0 {
		windowStart = 0
	}
	for i := len(events) - 1; i >= windowStart; i-- {
		if !events[i].Timestamp.IsZero() && !lastAt.IsZero() && lastAt.Sub(events[i].Timestamp) > 2*time.Minute {
			break
		}
		var payload struct {
			Tool    string `json:"tool"`
			Action  string `json:"action"`
			Message string `json:"message"`
			Summary string `json:"summary"`
		}
		if err := json.Unmarshal(events[i].Payload, &payload); err != nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(payload.Tool), "error") && !strings.EqualFold(strings.TrimSpace(payload.Action), "error") {
			continue
		}
		if detail := compactFailureDetail(payload.Message); detail != "" {
			return detail
		}
		if detail := compactFailureDetail(payload.Summary); detail != "" {
			return detail
		}
	}
	return ""
}

func compactFailureDetail(detail string) string {
	detail = strings.Join(strings.Fields(strings.TrimSpace(detail)), " ")
	if detail == "" {
		return ""
	}
	runes := []rune(detail)
	if len(runes) <= 500 {
		return detail
	}
	return string(runes[:500]) + "..."
}

// cleanupCookWorktree removes the cook's worktree if it has a non-empty name.
func (l *Loop) cleanupCookWorktree(cook *cookHandle) {
	if strings.TrimSpace(cook.worktreeName) != "" {
		_ = l.deps.Worktree.Cleanup(cook.worktreeName, worktree.CleanupOpts{Force: true})
	}
}
