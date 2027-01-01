package main

import (
	"fmt"
	"os"

	"github.com/poteto/noodle/dispatcher"
	"github.com/spf13/cobra"
)

// newAgentGateCmd is the PreToolUse hook entrypoint Devin sessions invoke to
// enforce a profile's spawned-subagent cap. It exits 0 when the spawn is
// allowed and 2 to block it, per the Devin hooks contract.
func newAgentGateCmd() *cobra.Command {
	var statePath string
	var maxSubagents int
	cmd := &cobra.Command{
		Use:    "subagent-gate",
		Short:  "Gate spawned-subagent calls against a per-session cap (hook entrypoint)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			allowed, reason, err := dispatcher.RunSubagentGate(os.Stdin, statePath, maxSubagents)
			if err != nil {
				// Fail closed: a broken counter must not silently lift the cap.
				fmt.Fprintln(os.Stderr, "subagent-gate: "+err.Error())
				os.Exit(2)
			}
			if !allowed {
				fmt.Fprintln(os.Stderr, reason)
				os.Exit(2)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&statePath, "state", "", "subagent counter file inside the session directory")
	cmd.Flags().IntVar(&maxSubagents, "max", 0, "maximum spawned subagents allowed this session")
	return cmd
}
