# Model Routing

Use `routing.assignments` in `.noodle/mise.json` as the source of truth for Devin roles:

- `scheduler` selects the model for scheduling and scheduler recovery.
- `ai-1` through `ai-4` select independent worker routes.
- Each route includes its own primary `model` and ordered `fallbacks`.

Do not copy a role's model onto a new Devin stage. Leave the stage model unset so Noodle assigns a free AI slot and applies that slot's route. Noodle persists the selected role and model at dispatch; active work keeps that assignment if settings change later. Explicit stage models remain pinned.

The scheduler itself uses the configured `scheduler` route. `routing.defaults` remains the provider-wide default and is not a substitute for the per-role assignments.

`routing.model_pools` reports project-wide capacity and cooldown state. Current Devin pools:

- SWE (`swe-2-1-medium`, `swe-2-medium`): at most two concurrent sessions.
- GPT-6 Luna (`gpt-6-luna-medium`): at most two concurrent sessions.

Noodle applies pool caps across the scheduler and worker roles. A rate-limited pool pauses until its provider reset time, or an estimated cooldown if no reset time was supplied. A role may continue through its own fallback order when an alternate pool is available; when all models in that role's route are cooling down, it waits for the earliest reset. Other roles using available capacity continue independently.

Do not manually requeue an order because of a model rate limit. Noodle records the cooldown, selects that role's next available fallback, and resumes the failed stage without resetting completed stages.
