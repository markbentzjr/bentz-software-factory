# Model Routing

Use `routing.defaults` from `.noodle/mise.json` for both provider and model unless a task explicitly requires a different provider. Do not choose Claude or Codex merely because older examples use them; they may not be installed in the current project.

For the Bentz Software Factory runtime, the configured default is Devin local ACP with `swe-2-flash-medium`. Use that default for scheduling, implementation, quality, and reflection. The factory is intended to run continuously, so choose the lowest-cost capable model and preserve the free model whenever possible.

- Do not use `swe-2-1-max` for routine autonomous factory work unless the user explicitly steers a task to it.
- `swe-2-flash-medium-priority` is the bounded fallback when a session explicitly failed because the free model rate limit was reached and the work cannot reasonably wait. Do not use it preemptively for every order.
- `gpt-6-luna-medium` may be used sparingly for deep design or review judgment when the fast model is demonstrably insufficient. Do not use it for bulk implementation, reflection, or mechanical edits.

When recent events or failure metadata contain a free-model rate-limit error:

1. Treat it as backend availability, not evidence about implementation quality.
2. Do not immediately re-emit the same failed stage on `swe-2-flash-medium`.
3. Prefer waiting when the work can wait. The loop backs off and requeues the foundational `schedule` order itself; do not manually schedule another scheduler.
4. For user work that cannot reasonably wait, requeue only the affected order or stage with `swe-2-flash-medium-priority`, preserving its ID and stage structure.
5. Return to `swe-2-flash-medium` for subsequent unaffected work once the rate-limit window has passed.

If a project intentionally configures multiple working providers, cross-provider review is useful but optional. Provider diversity never overrides the need to use an installed, authenticated provider.
