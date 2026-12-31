package loop

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	scheduleRetryBaseDelay    = 2 * time.Minute
	scheduleRetryMaxDelay     = 30 * time.Minute
	scheduleRetryAttemptsKey  = "schedule_retry_attempts"
	scheduleRetryNotBeforeKey = "schedule_retry_not_before"
	failureReasonExtraKey     = "failure_reason"
	failureTimestampExtraKey  = "failure_at"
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
		if !isScheduleOrder(*order) || order.Status != OrderStatusFailed {
			continue
		}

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
		attempts := extraInt(stage.Extra, scheduleRetryAttemptsKey)
		if attempts <= 0 {
			attempts = 1
		}
		retryAtRaw := extraString(stage.Extra, scheduleRetryNotBeforeKey)
		if retryAtRaw == "" {
			setStageExtraValue(stage, scheduleRetryAttemptsKey, attempts)
			setStageExtraValue(stage, scheduleRetryNotBeforeKey, now.Add(scheduleRetryDelay(attempts)).Format(time.RFC3339Nano))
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

		order.Status = OrderStatusActive
		resetStages(&order.Stages)
		for stageIndex := range order.Stages {
			if !isScheduleStage(order.Stages[stageIndex]) {
				continue
			}
			if provider := strings.TrimSpace(l.config.Routing.Defaults.Provider); provider != "" {
				order.Stages[stageIndex].Provider = provider
			}
			if model := strings.TrimSpace(l.config.Routing.Defaults.Model); model != "" {
				order.Stages[stageIndex].Model = model
			}
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return l.writeOrdersState(*orders)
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

func (l *Loop) persistStageFailureMetadata(cook *cookHandle, reason string) {
	if err := l.writeStageFailureMetadata(cook, reason); err != nil && l.logger != nil {
		l.logger.Warn("persist stage failure metadata failed", "order", cook.orderID, "stage", cook.stageIndex, "error", err)
	}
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
		return nil
	}

	now := timeNowUTC(l.deps.Now)
	stage := node.Stages[cook.stageIndex]
	if stage.Extra == nil {
		stage.Extra = make(map[string]json.RawMessage)
	}
	writeRawJSONValue(stage.Extra, failureReasonExtraKey, strings.TrimSpace(reason))
	writeRawJSONValue(stage.Extra, failureTimestampExtraKey, now.Format(time.RFC3339Nano))
	if isScheduleOrder(Order{ID: orderID}) && isScheduleStage(Stage{TaskKey: stage.TaskKey}) {
		attempts := extraInt(stage.Extra, scheduleRetryAttemptsKey) + 1
		writeRawJSONValue(stage.Extra, scheduleRetryAttemptsKey, attempts)
		writeRawJSONValue(stage.Extra, scheduleRetryNotBeforeKey, now.Add(scheduleRetryDelay(attempts)).Format(time.RFC3339Nano))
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
