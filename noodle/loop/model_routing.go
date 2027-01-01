package loop

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/dispatch"
	"github.com/poteto/noodle/internal/orderx"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/mise"
)

func (l *Loop) planCycleSpawns(orders OrdersFile, brief mise.Brief, capacity int) ([]dispatchCandidate, error) {
	if !l.canonicalLoaded {
		if err := l.loadOrBootstrapCanonical(); err != nil {
			return nil, err
		}
	}
	if l.mergeQueue != nil {
		if l.mergeQueue.Pending()+l.mergeQueue.InFlight() > mergeBackpressureLimit {
			return nil, nil
		}
	}

	blockedOrders := make(map[string]string, len(l.cooks.pendingReview)+len(brief.Tickets))
	for targetID := range activeTicketTargetSet(brief) {
		blockedOrders[targetID] = "ticketed"
	}
	for targetID := range l.cooks.pendingReview {
		blockedOrders[targetID] = "pending_review"
	}

	busyIndex := l.canonical.OrderBusyIndex()
	workerBusyCount := l.busyWorkerOrderCount(busyIndex)
	planningBusyCount := len(busyIndex)
	planningCapacity := capacity + planningBusyCount + len(l.canonical.Orders) + 1
	plan := dispatch.PlanDispatches(l.canonical, planningCapacity, blockedOrders)
	if len(plan.Candidates) == 0 {
		return nil, nil
	}

	orderMap := make(map[string]Order, len(orders.Orders))
	for _, order := range orders.Orders {
		orderMap[order.ID] = order
	}

	candidates := make([]dispatchCandidate, 0, len(plan.Candidates))
	devinRouting := strings.EqualFold(strings.TrimSpace(l.config.Routing.Defaults.Provider), "devin")
	usedAgentRoles := make(map[string]struct{})
	enabledAgentRoles := []string{}
	if devinRouting {
		usedAgentRoles = l.activeAgentModelRoles()
		enabledAgentRoles = l.config.Routing.Assignments.EnabledAgentRoles()
	}
	for _, candidate := range plan.Candidates {
		order, ok := orderMap[candidate.OrderID]
		if !ok {
			return nil, fmt.Errorf("canonical dispatch candidate %q missing from orders state", candidate.OrderID)
		}
		if candidate.StageIndex < 0 || candidate.StageIndex >= len(order.Stages) {
			return nil, fmt.Errorf("canonical dispatch candidate %q stage %d missing from orders state", candidate.OrderID, candidate.StageIndex)
		}
		stage := order.Stages[candidate.StageIndex]
		stage.Provider = nonEmpty(stage.Provider, l.config.Routing.Defaults.Provider)
		devinStage := devinRouting && strings.EqualFold(strings.TrimSpace(stage.Provider), "devin")
		modelInherited := strings.TrimSpace(stage.Model) == "" ||
			extraBool(stage.Extra, orderx.StageModelInheritedExtraKey)
		role := ""
		if devinStage {
			role = extraString(stage.Extra, modelRoleExtraKey)
			if isScheduleStage(stage) {
				role = config.ModelRoleScheduler
			} else {
				if !agentRoleEnabled(role, enabledAgentRoles) {
					role = ""
				}
				if role == "" {
					role = firstFreeAgentModelRole(usedAgentRoles, enabledAgentRoles)
				}
			}
		}
		if devinStage && role != config.ModelRoleScheduler {
			if role == "" {
				continue
			}
			if _, occupied := usedAgentRoles[role]; occupied {
				continue
			}
			usedAgentRoles[role] = struct{}{}
		}
		stage.Extra = cloneStageExtra(stage.Extra)
		if modelInherited {
			delete(stage.Extra, orderx.StageModelInheritedExtraKey)
		}
		if role != "" {
			setStageExtraValue(&stage, modelRoleExtraKey, role)
		}
		assignment := l.modelAssignmentForRole(role)
		if modelInherited {
			if devinStage {
				stage.Model = assignment.Model
			} else {
				stage.Model = l.config.Routing.Defaults.Model
			}
		} else {
			stage.Model = nonEmpty(stage.Model, l.config.Routing.Defaults.Model)
		}
		priority := append([]string{assignment.Model}, assignment.FallbackModels...)
		candidates = append(candidates, dispatchCandidate{
			OrderID:        candidate.OrderID,
			StageIndex:     candidate.StageIndex,
			Stage:          stage,
			ModelInherited: modelInherited,
			PersistRouting: true,
			ModelRole:      role,
			ModelPriority:  priority,
			MaxSubagents:   assignment.MaxSubagents,
		})
	}
	available := capacity - workerBusyCount
	if available < 0 {
		available = 0
	}
	activePools := make(map[string]int)
	for _, pool := range l.modelPoolStatuses() {
		activePools[pool.Key] = pool.Active
	}
	candidates = filterModelPoolCandidates(
		candidates,
		available,
		activePools,
		l.modelPoolCooldowns(),
		config.DevinModelPools(),
		append([]string{l.config.Routing.Defaults.Model}, l.config.Routing.Defaults.FallbackModels...),
		timeNowUTC(l.deps.Now),
	)
	return candidates, nil
}

// busyWorkerOrderCount counts active execution sessions that consume the
// user-selected worker-agent concurrency budget. Scheduler sessions keep
// their own role and do not consume a worker slot.
func (l *Loop) busyWorkerOrderCount(busyIndex map[string]int) int {
	count := 0
	for orderID, stageIndex := range busyIndex {
		if _, stageNode, ok := l.canonical.LookupStage(orderID, stageIndex); ok {
			if isScheduleStage(Stage{TaskKey: stageNode.TaskKey}) {
				continue
			}
		}
		count++
	}
	return count
}
func (l *Loop) activeAgentModelRoles() map[string]struct{} {
	used := make(map[string]struct{}, len(config.AgentModelRoles))
	seenOrders := make(map[string]struct{}, len(l.cooks.activeCooksByOrder)+len(l.cooks.adoptedTargets))
	unassigned := 0
	reserve := func(orderID string, stage Stage) {
		if orderID != "" {
			seenOrders[orderID] = struct{}{}
		}
		provider := nonEmpty(stage.Provider, l.config.Routing.Defaults.Provider)
		if !strings.EqualFold(strings.TrimSpace(provider), "devin") || isScheduleStage(stage) {
			return
		}
		role := extraString(stage.Extra, modelRoleExtraKey)
		if config.IsAgentModelRole(role) {
			used[role] = struct{}{}
			return
		}
		unassigned++
	}

	for orderID, cook := range l.cooks.activeCooksByOrder {
		if cook != nil {
			reserve(orderID, cook.stage)
		}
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
			if stage.Status == state.StageRunning || stage.Status == state.StageDispatching {
				reserve(orderID, Stage{TaskKey: stage.TaskKey, Provider: stage.Provider, Extra: stage.Extra})
				break
			}
		}
	}
	enabledRoles := l.config.Routing.Assignments.EnabledAgentRoles()
	for i := 0; i < unassigned; i++ {
		role := firstFreeAgentModelRole(used, enabledRoles)
		if role == "" {
			break
		}
		used[role] = struct{}{}
	}
	return used
}

// firstFreeAgentModelRole picks the first enabled, unoccupied agent role.
func firstFreeAgentModelRole(used map[string]struct{}, enabledRoles []string) string {
	for _, role := range enabledRoles {
		if _, occupied := used[role]; !occupied {
			return role
		}
	}
	return ""
}

func agentRoleEnabled(role string, enabledRoles []string) bool {
	for _, enabled := range enabledRoles {
		if role == enabled {
			return true
		}
	}
	return false
}

func cloneStageExtra(extra map[string]json.RawMessage) map[string]json.RawMessage {
	if len(extra) == 0 {
		return nil
	}
	cloned := make(map[string]json.RawMessage, len(extra))
	for key, value := range extra {
		cloned[key] = append(json.RawMessage(nil), value...)
	}
	return cloned
}
