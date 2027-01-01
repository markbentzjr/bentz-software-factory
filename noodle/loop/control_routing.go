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
	l.config.Routing.Assignments = assignments
	if updater, ok := l.deps.Mise.(interface {
		SetModelAssignments(config.ModelAssignments)
	}); ok {
		updater.SetModelAssignments(assignments)
	}
	return nil
}
