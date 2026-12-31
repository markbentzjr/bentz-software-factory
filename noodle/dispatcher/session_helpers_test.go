package dispatcher

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/poteto/noodle/parse"
)

func TestEventFromCanonicalCancelledCompleteHasCancelledOutcome(t *testing.T) {
	ev, ok := eventFromCanonical("session-a", parse.CanonicalEvent{
		Type:      parse.EventComplete,
		Message:   "cancelled",
		Timestamp: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC),
	})
	if !ok {
		t.Fatal("cancelled completion did not convert to an event")
	}
	var payload struct {
		Message string `json:"message"`
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal(ev.Payload, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload.Outcome != "cancelled" {
		t.Fatalf("outcome = %q, want cancelled", payload.Outcome)
	}
	if payload.Message != "cancelled" {
		t.Fatalf("message = %q, want cancelled", payload.Message)
	}
}

func TestEventFromCanonicalSuccessfulCompleteHasCompletedOutcome(t *testing.T) {
	ev, ok := eventFromCanonical("session-a", parse.CanonicalEvent{
		Type:      parse.EventComplete,
		Message:   "task complete",
		Timestamp: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC),
	})
	if !ok {
		t.Fatal("successful completion did not convert to an event")
	}
	var payload struct {
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal(ev.Payload, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload.Outcome != "completed" {
		t.Fatalf("outcome = %q, want completed", payload.Outcome)
	}
}
