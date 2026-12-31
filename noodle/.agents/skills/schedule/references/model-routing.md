# Model Routing

Use `routing.defaults` from `.noodle/mise.json` for provider, model, and the ordered `fallbacks` list unless a task explicitly requires a different provider. Do not choose Claude or Codex merely because older examples use them; they may not be installed in the current project.

For the Bentz Software Factory runtime, the configured default is Devin local ACP with `swe-2-1-medium` (medium thinking). Use that default for scheduling, implementation, quality, and reflection.

Configured rate-limit fallback order:

1. `swe-2-medium`
2. `gpt-6-luna-medium`

The loop groups both SWE models into one capacity pool and GPT-6 Luna into another. Each pool is capped at two concurrent sessions. Check `routing.model_pools` in `mise.json` before scheduling or requeueing work; do not send more work to a pool at its cap or while it is cooling down.

On an explicit Devin rate-limit failure, use the first model in the configured priority order whose pool is not cooling down. The loop records the provider reset time and will not dispatch that pool again until then. When every configured pool is cooling down, leave work pending until the earliest reset rather than repeatedly retrying.
For a new stage without an explicit model, Noodle assigns the first model in priority order whose pool has capacity. Once dispatched, that model is persisted on the stage; never change it implicitly afterward.

For other tasks, respect an explicitly assigned stage model. If a rate-limited stage needs requeueing, preserve its ID and stage structure and use the next configured fallback model. Do not use `gpt-6-luna-medium` as a routine first choice or use a Max-tier model unless the user explicitly steers a task to it.

When recent events or failure metadata contain a model rate-limit error:

1. Treat it as backend availability, not evidence about implementation quality.
2. Let the loop advance the scheduler fallback chain; do not manually create another scheduler order.
3. Do not repeatedly requeue an order after the configured fallback chain is exhausted.

If a project intentionally configures multiple working providers, cross-provider review is useful but optional. Provider diversity never overrides the need to use an installed, authenticated provider.
