package loop

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/poteto/noodle/config"
)

const (
	scheduleRetryBaseDelay       = 2 * time.Minute
	scheduleRetryMaxDelay        = 30 * time.Minute
	scheduleRetryAttemptsKey     = "schedule_retry_attempts"
	scheduleRetryNotBeforeKey    = "schedule_retry_not_before"
	scheduleRetryExhaustedKey    = "schedule_retry_exhausted"
	failureReasonExtraKey        = "failure_reason"
	failureTimestampExtraKey     = "failure_at"
	failureKindExtraKey          = "failure_kind"
	worktreePreservationExtraKey = "worktree_preservation"
	failureKindCancellation      = "cancellation"
	failureKindMergeRecovery     = "merge_recovery"
)

func isScheduleStage(stage Stage) bool {
	return strings.EqualFold(strings.TrimSpace(stage.TaskKey), scheduleOrderID)
}

func isScheduleOrder(order Order) bool {
	return strings.EqualFold(strings.TrimSpace(order.ID), scheduleOrderID)
}

func isScheduleBootstrapOrder(order Order) bool {
	return strings.EqualFold(strings.TrimSpace(order.ID), scheduleBootstrapOrderID)
}

func hasNonScheduleOrders(orders OrdersFile) bool {
	for _, order := range orders.Orders {
		if !isScheduleOrder(order) {
			return true
		}
	}
	return false
}

func hasScheduleOrder(orders OrdersFile) bool {
	for _, order := range orders.Orders {
		if isScheduleOrder(order) {
			return true
		}
	}
	return false
}

func hasScheduleBootstrapOrder(orders OrdersFile) bool {
	for _, order := range orders.Orders {
		if isScheduleBootstrapOrder(order) {
			return true
		}
	}
	return false
}

func (l *Loop) hasTaskType(taskKey string) bool {
	_, ok := l.registry.ByKey(strings.TrimSpace(taskKey))
	return ok
}

func prependOrder(orders *OrdersFile, order Order) {
	orders.Orders = append([]Order{order}, orders.Orders...)
}

func (l *Loop) hasActiveScheduleCook() bool {
	for _, cook := range l.cooks.activeCooksByOrder {
		if isScheduleStage(cook.stage) {
			return true
		}
	}
	return false
}

func (l *Loop) requeueDueFailedSchedule(orders *OrdersFile) error {
	if orders == nil {
		return nil
	}
	now := timeNowUTC(l.deps.Now)
	changed := false
	for i := range orders.Orders {
		order := &orders.Orders[i]
		if order.Status != OrderStatusFailed {
			continue
		}
		scheduleOrder := isScheduleOrder(*order)

		failedIndex := -1
		for stageIndex := range order.Stages {
			status := order.Stages[stageIndex].Status
			if status == StageStatusFailed || status == StageStatusCancelled {
				failedIndex = stageIndex
				break
			}
		}
		if failedIndex < 0 {
			continue
		}

		stage := &order.Stages[failedIndex]
		rateLimited := isModelRateLimitFailure(extraString(stage.Extra, failureReasonExtraKey))
		if !scheduleOrder && !rateLimited {
			continue
		}
		if scheduleOrder && extraBool(stage.Extra, scheduleRetryExhaustedKey) && !rateLimited {
			continue
		}
		if rateLimited {
			delete(stage.Extra, scheduleRetryExhaustedKey)
		}
		attempts := extraInt(stage.Extra, scheduleRetryAttemptsKey)
		if attempts <= 0 {
			attempts = 1
		}
		retryAtRaw := extraString(stage.Extra, scheduleRetryNotBeforeKey)
		if retryAtRaw == "" {
			setStageExtraValue(stage, scheduleRetryAttemptsKey, attempts)
			retryAt := now.Add(scheduleRetryDelay(attempts))
			if rateLimited {
				retryAt = now
			}
			setStageExtraValue(stage, scheduleRetryNotBeforeKey, retryAt.Format(time.RFC3339Nano))
			changed = true
			continue
		}
		retryAt, err := time.Parse(time.RFC3339Nano, retryAtRaw)
		if err != nil {
			setStageExtraValue(stage, scheduleRetryAttemptsKey, attempts)
			setStageExtraValue(stage, scheduleRetryNotBeforeKey, now.Add(scheduleRetryDelay(attempts)).Format(time.RFC3339Nano))
			changed = true
			continue
		}
		if now.Before(retryAt) {
			continue
		}

		if rateLimited {
			currentModel := strings.TrimSpace(stage.Model)
			if currentModel == "" {
				currentModel = strings.TrimSpace(l.config.Routing.Defaults.Model)
			}
			role := extraString(stage.Extra, modelRoleExtraKey)
			if role == "" {
				if scheduleOrder {
					role = config.ModelRoleScheduler
				} else {
					role = config.ModelRoleAI1
				}
			}
			var nextModel string
			if strings.EqualFold(strings.TrimSpace(l.config.Routing.Defaults.Provider), "devin") {
				nextModel = l.rateLimitRecoveryModelForRole(role, currentModel, now)
			} else {
				assignment := l.modelAssignmentForRole(role)
				nextModel = nextFallbackModel(currentModel, assignment.Model, assignment.FallbackModels)
			}
			if nextModel == "" {
				if strings.EqualFold(strings.TrimSpace(l.config.Routing.Defaults.Provider), "devin") &&
					l.hasRecordedModelPoolLimit(currentModel) {
					retryAt := earliestModelPoolCooldown(l.modelPoolCooldowns(), now)
					if retryAt.IsZero() {
						retryAt = now.Add(modelRateLimitFallbackWait)
					}
					setStageExtraValue(stage, scheduleRetryNotBeforeKey, retryAt.Format(time.RFC3339Nano))
					changed = true
					continue
				}
				setStageExtraValue(stage, scheduleRetryExhaustedKey, true)
				changed = true
				continue
			}
			stage.Model = nextModel
			delete(stage.Extra, scheduleRetryExhaustedKey)
		}

		order.Status = OrderStatusActive
		stage.Status = StageStatusPending
		delete(stage.Extra, scheduleRetryNotBeforeKey)
		changed = true
	}
	if !changed {
		return nil
	}
	return l.writeOrdersState(*orders)
}

func isModelRateLimitFailure(reason string) bool {
	reason = strings.ToLower(strings.TrimSpace(reason))
	return strings.Contains(reason, "rate limit") ||
		strings.Contains(reason, "rate-limit") ||
		strings.Contains(reason, "429")
}

func nextFallbackModel(current, primary string, fallbacks []string) string {
	nextIndex := 0
	current = strings.TrimSpace(current)
	if current != "" && !strings.EqualFold(current, strings.TrimSpace(primary)) {
		for index, fallback := range fallbacks {
			if strings.EqualFold(current, strings.TrimSpace(fallback)) {
				nextIndex = index + 1
				break
			}
		}
	}
	if nextIndex >= len(fallbacks) {
		return ""
	}
	return strings.TrimSpace(fallbacks[nextIndex])
}

func scheduleRetryDelay(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	delay := scheduleRetryBaseDelay
	for i := 1; i < attempts; i++ {
		if delay >= scheduleRetryMaxDelay/2 {
			return scheduleRetryMaxDelay
		}
		delay *= 2
	}
	if delay > scheduleRetryMaxDelay {
		return scheduleRetryMaxDelay
	}
	return delay
}

func extraInt(extra map[string]json.RawMessage, key string) int {
	if extra == nil {
		return 0
	}
	raw, ok := extra[key]
	if !ok {
		return 0
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0
	}
	return value
}

func extraBool(extra map[string]json.RawMessage, key string) bool {
	if extra == nil {
		return false
	}
	raw, ok := extra[key]
	if !ok {
		return false
	}
	var value bool
	return json.Unmarshal(raw, &value) == nil && value
}

func setStageExtraValue(stage *Stage, key string, value any) {
	if stage == nil {
		return
	}
	if stage.Extra == nil {
		stage.Extra = make(map[string]json.RawMessage)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	stage.Extra[key] = data
}

func (l *Loop) persistStageFailureMetadata(cook *cookHandle, reason string) error {
	if err := l.writeStageFailureMetadata(cook, reason); err != nil {
		return fmt.Errorf("persist stage failure metadata: %w", err)
	}
	return nil
}

func (l *Loop) writeStageFailureMetadata(cook *cookHandle, reason string) error {
	if cook == nil {
		return nil
	}
	orderID := strings.TrimSpace(cook.orderID)
	if orderID == "" || cook.stageIndex < 0 {
		return nil
	}
	node, ok := l.canonical.Orders[orderID]
	if !ok || cook.stageIndex >= len(node.Stages) {
		return fmt.Errorf("canonical stage %d for order %q is missing during failure metadata persistence", cook.stageIndex, orderID)
	}

	now := timeNowUTC(l.deps.Now)
	stage := node.Stages[cook.stageIndex]
	if stage.Extra == nil {
		stage.Extra = make(map[string]json.RawMessage)
	}
	writeRawJSONValue(stage.Extra, failureReasonExtraKey, strings.TrimSpace(reason))
	writeRawJSONValue(stage.Extra, failureTimestampExtraKey, now.Format(time.RFC3339Nano))
	if strings.TrimSpace(cook.failureKind) != "" {
		writeRawJSONValue(stage.Extra, failureKindExtraKey, strings.TrimSpace(cook.failureKind))
	}
	if cook.preservation != nil {
		writeRawJSONValue(stage.Extra, worktreePreservationExtraKey, cook.preservation)
	}
	if isScheduleOrder(Order{ID: orderID}) && isScheduleStage(Stage{TaskKey: stage.TaskKey}) {
		attempts := extraInt(stage.Extra, scheduleRetryAttemptsKey) + 1
		writeRawJSONValue(stage.Extra, scheduleRetryAttemptsKey, attempts)
		retryAt := now.Add(scheduleRetryDelay(attempts))
		if isModelRateLimitFailure(reason) {
			retryAt = now
		}
		writeRawJSONValue(stage.Extra, scheduleRetryNotBeforeKey, retryAt.Format(time.RFC3339Nano))
	}
	node.Stages[cook.stageIndex] = stage
	node.UpdatedAt = now
	l.canonical.Orders[orderID] = node

	if err := l.persistCanonicalCheckpoint(); err != nil {
		return err
	}
	if err := l.writeProjectionState(); err != nil {
		return err
	}
	return l.loadOrdersState()
}

func writeRawJSONValue(extra map[string]json.RawMessage, key string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	extra[key] = data
}
