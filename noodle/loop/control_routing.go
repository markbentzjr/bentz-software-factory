package loop

import (
	"fmt"
	"strings"

	"github.com/poteto/noodle/config"
)

func (l *Loop) controlSetModelAssignment(role, model string) error {
	if !strings.EqualFold(strings.TrimSpace(l.config.Routing.Defaults.Provider), "devin") {
		return fmt.Errorf("model assignments require Devin routing")
	}

	assignments, err := l.config.Routing.Assignments.WithModel(role, model)
	if err != nil {
		return err
	}
	l.applyModelAssignments(assignments)
	return nil
}

// controlReloadModelAssignments re-reads the persisted assignments file. The
// server writes it before queueing this command, so the file is the source of
// truth for add/remove/enable/disable and routing changes.
func (l *Loop) controlReloadModelAssignments() error {
	if !strings.EqualFold(strings.TrimSpace(l.config.Routing.Defaults.Provider), "devin") {
		return fmt.Errorf("model assignments require Devin routing")
	}
	assignments, err := config.LoadModelAssignments(l.runtimeDir, l.config.Routing.Defaults)
	if err != nil {
		return err
	}
	l.applyModelAssignments(assignments)
	return nil
}

func (l *Loop) applyModelAssignments(assignments config.ModelAssignments) {
	l.config.Routing.Assignments = assignments
	if updater, ok := l.deps.Mise.(interface {
		SetModelAssignments(config.ModelAssignments)
	}); ok {
		updater.SetModelAssignments(assignments)
	}
}
