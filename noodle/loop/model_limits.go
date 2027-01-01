package loop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/filex"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/mise"
)

const (
	modelLimitStateFilename    = "model-limits.json"
	modelLimitStateVersion     = 1
	modelRateLimitSafetyMargin = 5 * time.Second
	modelRateLimitFallbackWait = 15 * time.Minute
	modelRoleExtraKey          = "model_role"
)

var (
	rateLimitRelativeReset = regexp.MustCompile(`(?i)\breset(?:s)?\s+in\s+(\d+)\s+(seconds?|minutes?|hours?)\b`)
	rateLimitClockReset    = regexp.MustCompile(`(?i)\b(?:at|until)\s+(\d{1,2}):(\d{2})\s*UTC\b`)
)

type modelLimitState struct {
	Version int                         `json:"version"`
	Pools   map[string]modelLimitRecord `json:"pools"`
}

type modelLimitRecord struct {
	CooldownUntil time.Time `json:"cooldown_until"`
	Estimated     bool      `json:"cooldown_estimated"`
	LastRateLimit time.Time `json:"last_rate_limit_at"`
	LastError     string    `json:"last_error"`
}

func readModelLimitState(path string) (modelLimitState, error) {
	state := modelLimitState{
		Version: modelLimitStateVersion,
		Pools:   map[string]modelLimitRecord{},
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return state, nil
		}
		return state, fmt.Errorf("read model limit state: %w", err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return modelLimitState{}, fmt.Errorf("parse model limit state: %w", err)
	}
	if state.Version != modelLimitStateVersion {
		return modelLimitState{}, fmt.Errorf("unsupported model limit state version %d", state.Version)
	}
	if state.Pools == nil {
		state.Pools = map[string]modelLimitRecord{}
	}
	return state, nil
}

func (l *Loop) recordModelRateLimit(provider, model, reason string) {
	if !strings.EqualFold(strings.TrimSpace(provider), "devin") ||
		!strings.Contains(strings.ToLower(reason), "model") ||
		!isModelRateLimitFailure(reason) {
		return
	}
	poolKey := config.DevinModelPoolFor(model)
	if poolKey == "" {
		return
	}

	now := timeNowUTC(l.deps.Now)
	cooldownUntil, ok := parseRateLimitReset(reason, now)
	if !ok {
		cooldownUntil = now.Add(modelRateLimitFallbackWait)
	}
	if l.modelLimits.Pools == nil {
		l.modelLimits.Pools = map[string]modelLimitRecord{}
	}
	record := l.modelLimits.Pools[poolKey]
	if cooldownUntil.After(record.CooldownUntil) {
		record.CooldownUntil = cooldownUntil
		record.Estimated = !ok
	}
	record.LastRateLimit = now
	record.LastError = compactFailureDetail(reason)
	l.modelLimits.Pools[poolKey] = record

	data, err := json.MarshalIndent(l.modelLimits, "", "  ")
	if err == nil {
		err = filex.WriteFileAtomic(filepath.Join(l.runtimeDir, modelLimitStateFilename), data)
	}
	if err != nil && l.logger != nil {
		l.logger.Warn("persist model rate limit failed", "pool", poolKey, "error", err)
	}
}

func parseRateLimitReset(reason string, now time.Time) (time.Time, bool) {
	if matches := rateLimitRelativeReset.FindStringSubmatch(reason); len(matches) == 3 {
		value, err := strconv.Atoi(matches[1])
		if err == nil && value >= 0 {
			var unit time.Duration
			switch strings.ToLower(matches[2]) {
			case "second", "seconds":
				unit = time.Second
			case "minute", "minutes":
				unit = time.Minute
			case "hour", "hours":
				unit = time.Hour
			}
			if unit > 0 {
				return now.Add(time.Duration(value)*unit + modelRateLimitSafetyMargin), true
			}
		}
	}

	if matches := rateLimitClockReset.FindStringSubmatch(reason); len(matches) == 3 {
		hour, hourErr := strconv.Atoi(matches[1])
		minute, minuteErr := strconv.Atoi(matches[2])
		if hourErr == nil && minuteErr == nil && hour >= 0 && hour < 24 && minute >= 0 && minute < 60 {
			reset := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, time.UTC)
			if !reset.After(now) {
				reset = reset.Add(24 * time.Hour)
			}
			return reset.Add(modelRateLimitSafetyMargin), true
		}
	}
	return time.Time{}, false
}

func (l *Loop) modelPoolCooldowns() map[string]time.Time {
	cooldowns := make(map[string]time.Time, len(l.modelLimits.Pools))
	for key, record := range l.modelLimits.Pools {
		if record.CooldownUntil.After(timeNowUTC(l.deps.Now)) {
			cooldowns[key] = record.CooldownUntil
		}
	}
	return cooldowns
}

func firstAvailableModel(priority []string, cooldowns map[string]time.Time, now time.Time) string {
	for _, model := range priority {
		poolKey := config.DevinModelPoolFor(model)
		if until := cooldowns[poolKey]; poolKey != "" && now.Before(until) {
			continue
		}
		return strings.TrimSpace(model)
	}
	return ""
}

func (l *Loop) rateLimitRecoveryModel(current string, now time.Time) string {
	return l.rateLimitRecoveryModelForRole(config.ModelRoleScheduler, current, now)
}

func (l *Loop) rateLimitRecoveryModelForRole(role, current string, now time.Time) string {
	if !l.hasRecordedModelPoolLimit(current) {
		assignment := l.modelAssignmentForRole(role)
		return nextFallbackModel(current, assignment.Model, assignment.FallbackModels)
	}
	assignment := l.modelAssignmentForRole(role)
	priority := append([]string{assignment.Model}, assignment.FallbackModels...)
	return firstAvailableModel(priority, l.modelPoolCooldowns(), now)
}

// modelAssignmentForRole returns the effective assignment for a role, with
// use_defaults profiles resolved against the routing defaults.
func (l *Loop) modelAssignmentForRole(role string) config.ModelAssignment {
	policy := l.config.Routing.Defaults
	if assignment, ok := l.config.Routing.Assignments.ForRole(role); ok {
		return assignment.Resolve(policy)
	}
	return config.ModelAssignment{
		Role:           role,
		Model:          policy.Model,
		FallbackModels: append([]string(nil), policy.FallbackModels...),
	}
}

func (l *Loop) hasRecordedModelPoolLimit(model string) bool {
	poolKey := config.DevinModelPoolFor(model)
	if poolKey == "" {
		return false
	}
	_, ok := l.modelLimits.Pools[poolKey]
	return ok
}

func earliestModelPoolCooldown(cooldowns map[string]time.Time, now time.Time) time.Time {
	var earliest time.Time
	for _, until := range cooldowns {
		if !until.After(now) {
			continue
		}
		if earliest.IsZero() || until.Before(earliest) {
			earliest = until
		}
	}
	return earliest
}

func filterModelPoolCandidates(
	candidates []dispatchCandidate,
	maxCount int,
	active map[string]int,
	cooldowns map[string]time.Time,
	pools []config.ModelPoolDefinition,
	priority []string,
	now time.Time,
) []dispatchCandidate {
	if len(candidates) == 0 {
		return nil
	}
	if maxCount < 0 {
		maxCount = 0
	}

	limits := make(map[string]int, len(pools))
	for _, pool := range pools {
		limits[pool.Key] = pool.MaxConcurrent
	}
	used := make(map[string]int, len(active))
	for key, count := range active {
		used[key] = count
	}

	selected := make([]dispatchCandidate, 0, len(candidates))
	workerCount := 0
	selectCandidate := func(candidate dispatchCandidate, isWorker bool) {
		selected = append(selected, candidate)
		if isWorker {
			workerCount++
		}
	}
	for _, candidate := range candidates {
		isWorker := !isScheduleStage(candidate.Stage)
		if isWorker && workerCount == maxCount {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(candidate.Stage.Provider), "devin") {
			selectCandidate(candidate, isWorker)
			continue
		}
		if candidate.ModelInherited {
			candidatePriority := candidate.ModelPriority
			if len(candidatePriority) == 0 {
				candidatePriority = priority
			}
			model := firstAvailableModelWithCapacity(candidatePriority, used, cooldowns, limits, now)
			if model == "" {
				continue
			}
			candidate.Stage.Model = model
			if poolKey := config.DevinModelPoolFor(model); limits[poolKey] > 0 {
				used[poolKey]++
			}
			selectCandidate(candidate, isWorker)
			continue
		}
		poolKey := config.DevinModelPoolFor(candidate.Stage.Model)
		limit, hasLimit := limits[poolKey]
		if !hasLimit {
			selectCandidate(candidate, isWorker)
			continue
		}
		if now.Before(cooldowns[poolKey]) || used[poolKey] >= limit {
			continue
		}
		used[poolKey]++
		selectCandidate(candidate, isWorker)
	}
	return selected
}

func firstAvailableModelWithCapacity(
	priority []string,
	used map[string]int,
	cooldowns map[string]time.Time,
	limits map[string]int,
	now time.Time,
) string {
	for _, model := range priority {
		poolKey := config.DevinModelPoolFor(model)
		limit, hasLimit := limits[poolKey]
		if hasLimit && (now.Before(cooldowns[poolKey]) || used[poolKey] >= limit) {
			continue
		}
		return strings.TrimSpace(model)
	}
	return ""
}

func (l *Loop) modelPoolStatuses() []mise.ModelPoolStatus {
	if !strings.EqualFold(strings.TrimSpace(l.config.Routing.Defaults.Provider), "devin") {
		return nil
	}
	now := timeNowUTC(l.deps.Now)
	active := l.activeModelPoolCounts()
	pools := config.DevinModelPools()
	statuses := make([]mise.ModelPoolStatus, 0, len(pools))
	for _, pool := range pools {
		status := mise.ModelPoolStatus{
			Key:           pool.Key,
			Label:         pool.Label,
			Models:        append([]string(nil), pool.Models...),
			MaxConcurrent: pool.MaxConcurrent,
			Active:        active[pool.Key],
		}
		if record, ok := l.modelLimits.Pools[pool.Key]; ok {
			if !record.CooldownUntil.IsZero() {
				cooldownUntil := record.CooldownUntil
				status.CooldownUntil = &cooldownUntil
			}
			if !record.LastRateLimit.IsZero() {
				lastRateLimitAt := record.LastRateLimit
				status.LastRateLimitAt = &lastRateLimitAt
			}
			status.LastError = record.LastError
			status.CoolingDown = record.CooldownUntil.After(now)
			status.CooldownEstimated = record.Estimated
		}
		statuses = append(statuses, status)
	}
	return statuses
}

func (l *Loop) activeModelPoolCounts() map[string]int {
	counts := make(map[string]int)
	seenOrders := make(map[string]struct{})
	count := func(orderID, provider, model string) {
		poolKey := config.DevinModelPoolFor(model)
		if strings.EqualFold(strings.TrimSpace(provider), "devin") && poolKey != "" {
			counts[poolKey]++
		}
		if orderID != "" {
			seenOrders[orderID] = struct{}{}
		}
	}

	for orderID, cook := range l.cooks.activeCooksByOrder {
		if cook != nil {
			count(orderID, nonEmpty(cook.stage.Provider, l.config.Routing.Defaults.Provider), cook.stage.Model)
		}
	}
	if cook := l.bootstrapInFlight; cook != nil {
		count("", nonEmpty(cook.stage.Provider, l.config.Routing.Defaults.Provider), nonEmpty(cook.stage.Model, l.config.Routing.Defaults.Model))
	}
	for orderID := range l.cooks.adoptedTargets {
		if _, seen := seenOrders[orderID]; seen {
			continue
		}
		order, ok := l.canonical.Orders[orderID]
		if !ok {
			continue
		}
		for _, stage := range order.Stages {
			if stage.Status != state.StageRunning && stage.Status != state.StageDispatching {
				continue
			}
			count(orderID, nonEmpty(stage.Provider, l.config.Routing.Defaults.Provider), nonEmpty(stage.Model, l.config.Routing.Defaults.Model))
			break
		}
	}
	return counts
}
