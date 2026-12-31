package loop

import (
	"fmt"
	"strings"

	"github.com/poteto/noodle/config"
)

func (l *Loop) controlSetDefaultModel(model string) error {
	if !strings.EqualFold(strings.TrimSpace(l.config.Routing.Defaults.Provider), "devin") {
		return fmt.Errorf("set-default-model requires Devin routing")
	}

	policy, err := config.DevinRoutingPolicy(model)
	if err != nil {
		return err
	}
	l.config.Routing.Defaults = policy
	return nil
}
