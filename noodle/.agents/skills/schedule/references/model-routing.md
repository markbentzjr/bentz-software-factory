# Model Routing

Use `routing.defaults` from `.noodle/mise.json` for both provider and model unless a task explicitly requires a different provider. Do not choose Claude or Codex merely because older examples use them; they may not be installed in the current project.

For the Bentz Software Factory runtime, the configured default is Devin local ACP with `swe-2-1`. Use that default for scheduling, implementation, quality, and reflection. Escalate within Devin model variants only when the task clearly needs deeper reasoning and the variant is available to the signed-in account.

If a project intentionally configures multiple working providers, cross-provider review is useful but optional. Provider diversity never overrides the need to use an installed, authenticated provider.
