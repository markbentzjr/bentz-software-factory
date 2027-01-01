package loop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/reducer"
)

func validateCanonicalMutation(mutation CanonicalMutation) error {
	if !ingest.IsKnownEventType(mutation.EventType) {
		return fmt.Errorf("unknown canonical event type %q", mutation.EventType)
	}
	if len(mutation.Payload) == 0 || !json.Valid(mutation.Payload) {
		return errors.New("canonical mutation payload is not valid JSON")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(mutation.Payload, &fields); err != nil || fields == nil {
		return errors.New("canonical mutation payload must be a JSON object")
	}
	if mutation.PayloadDigest != payloadDigest(mutation.Payload) {
		return errors.New("canonical mutation payload digest does not match its payload")
	}
	if mutation.MutationID != "" {
		if strings.TrimSpace(mutation.IdempotencyKey) == "" ||
			strings.TrimSpace(mutation.IdempotencyKey) != mutation.IdempotencyKey ||
			mutation.MutationID != mutationIDForKey(mutation.IdempotencyKey) {
			return errors.New("canonical mutation id does not match its idempotency key")
		}
	} else if mutation.IdempotencyKey != "" {
		return errors.New("canonical mutation id is missing for its idempotency key")
	}
	if strings.TrimSpace(mutation.Actor) != mutation.Actor ||
		strings.TrimSpace(mutation.Reason) != mutation.Reason ||
		strings.TrimSpace(mutation.OrderID) != mutation.OrderID ||
		strings.TrimSpace(mutation.StageID) != mutation.StageID ||
		strings.TrimSpace(mutation.AttemptID) != mutation.AttemptID {
		return errors.New("canonical mutation identity and audit fields must be trimmed")
	}
	if err := matchPayloadIdentity(fields, "order_id", mutation.OrderID); err != nil {
		return err
	}
	if err := matchPayloadIdentity(fields, "stage_id", mutation.StageID); err != nil {
		return err
	}
	if err := matchPayloadIdentity(fields, "attempt_id", mutation.AttemptID); err != nil {
		return err
	}
	if _, hasActor := fields["actor"]; hasActor {
		actor, err := payloadString(fields, "actor")
		if err != nil {
			return err
		}
		if mutation.Actor != "" && actor != mutation.Actor {
			return errors.New("canonical mutation actor does not match its payload")
		}
	} else if _, hasRequestedBy := fields["requested_by"]; hasRequestedBy {
		actor, err := payloadString(fields, "requested_by")
		if err != nil {
			return err
		}
		if mutation.Actor != "" && actor != mutation.Actor {
			return errors.New("canonical mutation actor does not match its payload")
		}
	}
	if _, hasReason := fields["reason"]; hasReason {
		reason, err := payloadString(fields, "reason")
		if err != nil {
			return err
		}
		if mutation.Reason != "" && reason != mutation.Reason {
			return errors.New("canonical mutation reason does not match its payload")
		}
	}
	return nil
}

func validateAppliedMutationRegistry(registry reducer.AppliedMutationRegistry) error {
	seenEventIDs := make(map[uint64]string, len(registry))
	for mutationID, mutation := range registry {
		if mutationID != mutation.MutationID || !validMutationHashID(mutationID) {
			return fmt.Errorf("invalid applied mutation id %q", mutationID)
		}
		if !ingest.IsKnownEventType(ingest.EventType(mutation.MutationType)) {
			return fmt.Errorf("applied mutation %q has unknown event type %q", mutationID, mutation.MutationType)
		}
		if mutation.EventID == 0 {
			return fmt.Errorf("applied mutation %q has no canonical event id", mutationID)
		}
		if priorID, exists := seenEventIDs[mutation.EventID]; exists {
			return fmt.Errorf("applied mutations %q and %q share event id %d", priorID, mutationID, mutation.EventID)
		}
		seenEventIDs[mutation.EventID] = mutationID
		if len(mutation.PayloadDigest) != sha256.Size*2 {
			return fmt.Errorf("applied mutation %q has invalid payload digest", mutationID)
		}
		if strings.ToLower(mutation.PayloadDigest) != mutation.PayloadDigest {
			return fmt.Errorf("applied mutation %q has non-canonical payload digest", mutationID)
		}
		if _, err := hex.DecodeString(mutation.PayloadDigest); err != nil {
			return fmt.Errorf("applied mutation %q has invalid payload digest: %w", mutationID, err)
		}
		if mutation.AppliedAt.IsZero() {
			return fmt.Errorf("applied mutation %q has no applied timestamp", mutationID)
		}
	}
	return nil
}

func validMutationHashID(mutationID string) bool {
	if !strings.HasPrefix(mutationID, "cm-") {
		return false
	}
	hash := strings.TrimPrefix(mutationID, "cm-")
	if len(hash) != sha256.Size*2 || strings.ToLower(hash) != hash {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

func matchPayloadIdentity(fields map[string]json.RawMessage, key, envelopeValue string) error {
	raw, present := fields[key]
	if !present {
		if envelopeValue != "" {
			return fmt.Errorf("canonical mutation %s is absent from its payload", key)
		}
		return nil
	}
	var payloadValue string
	if err := json.Unmarshal(raw, &payloadValue); err != nil {
		return fmt.Errorf("canonical mutation %s must be a non-empty string", key)
	}
	if payloadValue == "" && envelopeValue == "" && key != "order_id" {
		return nil
	}
	if strings.TrimSpace(payloadValue) == "" {
		return fmt.Errorf("canonical mutation %s must be a non-empty string", key)
	}
	if strings.TrimSpace(payloadValue) != payloadValue {
		return fmt.Errorf("canonical mutation %s must be trimmed", key)
	}
	if envelopeValue != "" && envelopeValue != payloadValue {
		return fmt.Errorf("canonical mutation %s does not match its payload", key)
	}
	return nil
}

func populateMutationIdentity(mutation *CanonicalMutation) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(mutation.Payload, &fields); err != nil || fields == nil {
		return errors.New("canonical mutation payload must be a JSON object")
	}
	var err error
	if mutation.OrderID, err = mergePayloadIdentity(mutation.OrderID, fields, "order_id"); err != nil {
		return err
	}
	if mutation.StageID, err = mergePayloadIdentity(mutation.StageID, fields, "stage_id"); err != nil {
		return err
	}
	if mutation.AttemptID, err = mergePayloadIdentity(mutation.AttemptID, fields, "attempt_id"); err != nil {
		return err
	}
	payloadActor, err := firstPayloadString(fields, "actor", "requested_by")
	if err != nil {
		return err
	}
	if mutation.Actor == "" {
		mutation.Actor = payloadActor
	}
	payloadReason, err := payloadString(fields, "reason")
	if err != nil {
		return err
	}
	if mutation.Reason == "" {
		mutation.Reason = payloadReason
	} else if payloadReason != "" && mutation.Reason != payloadReason {
		return errors.New("canonical mutation reason does not match its payload")
	}
	return nil
}

func mergePayloadIdentity(envelopeValue string, fields map[string]json.RawMessage, key string) (string, error) {
	raw, present := fields[key]
	if !present {
		return envelopeValue, nil
	}
	var payloadValue string
	if err := json.Unmarshal(raw, &payloadValue); err != nil {
		return "", fmt.Errorf("canonical mutation %s must be a string", key)
	}
	if payloadValue == "" {
		if envelopeValue != "" {
			return "", fmt.Errorf("canonical mutation %s does not match its payload", key)
		}
		return "", nil
	}
	if strings.TrimSpace(payloadValue) != payloadValue {
		return "", fmt.Errorf("canonical mutation %s must be trimmed", key)
	}
	if envelopeValue != "" && payloadValue != "" && envelopeValue != payloadValue {
		return "", fmt.Errorf("canonical mutation %s does not match its payload", key)
	}
	if envelopeValue != "" {
		return envelopeValue, nil
	}
	return payloadValue, nil
}

func payloadString(fields map[string]json.RawMessage, key string) (string, error) {
	raw, ok := fields[key]
	if !ok {
		return "", nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("canonical mutation %s must be a string", key)
	}
	return strings.TrimSpace(value), nil
}

func firstPayloadString(fields map[string]json.RawMessage, keys ...string) (string, error) {
	for _, key := range keys {
		value, err := payloadString(fields, key)
		if err != nil {
			return "", err
		}
		if value != "" {
			return value, nil
		}
	}
	return "", nil
}

func payloadDigest(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func mutationIDForKey(key string) string {
	sum := sha256.Sum256([]byte("canonical-mutation-key\x00" + strings.TrimSpace(key)))
	return "cm-" + hex.EncodeToString(sum[:])
}

func mutationIDForEvent(eventID ingest.EventID, eventType ingest.EventType, digest string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("canonical-event\x00%d\x00%s\x00%s", eventID, eventType, digest)))
	return "cm-" + hex.EncodeToString(sum[:])
}
