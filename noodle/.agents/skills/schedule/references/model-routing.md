# Model Routing

Use `routing.defaults` from `.noodle/mise.json` for both provider and model unless a task explicitly requires a different provider. Do not choose Claude or Codex merely because older examples use them; they may not be installed in the current project.

For the Bentz Software Factory runtime, the configured default is Devin local ACP with `swe-2-1-max`. Use that default for scheduling, implementation, quality, and reflection. Do not select paid lightning or priority variants without explicit user direction.

If a project intentionally configures multiple working providers, cross-provider review is useful but optional. Provider diversity never overrides the need to use an installed, authenticated provider.
