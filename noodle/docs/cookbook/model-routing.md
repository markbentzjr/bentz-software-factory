# Model Routing

Not every task needs the same model. Formatting a file is a waste of Opus. Designing an architecture is a bad fit for a small, fast model. Noodle's routing system lets you match models to tasks.

## Defaults

Set the provider-wide default in `.noodle.toml`:

```toml
[routing.defaults]
provider = "devin"
model = "swe-2-1-medium"
```

For Devin, choose the primary model separately for the Scheduler and AI 1-4 on the Models page. Each role gets its own fallback order, derived from the available Devin models, and Noodle saves the assignments in `.noodle/model-assignments.json`.

New Devin stages without an explicit model bind to a free AI slot. Noodle persists the selected role and model at dispatch; active work remains pinned when settings change. Explicit stage models remain pinned. The Scheduler uses its own route.

Both SWE models share one capacity pool and GPT-6 Luna uses another. Each pool is capped at two concurrent sessions. A role can fall back to another available pool when its primary is rate-limited; when all models in that role's route are cooling down, the role waits for the earliest provider reset. Other roles continue when capacity is available.

Pool limits apply to sessions launched by this Noodle project. They cannot account for sessions using the same Devin account elsewhere. Set `[concurrency].max_concurrency = 4` to use both two-session pools at once.
If Devin's error omits a reset time, Noodle uses a 15-minute estimated cooldown and labels it as an estimate in the dashboard.

## Stage-level override

The scheduler can set `provider` and `model` directly per stage:

```json
{
  "orders": [
    {
      "id": "todo-5",
      "title": "Refactor utils to use new date library",
      "stages": [
        {
          "skill": "execute",
          "status": "pending",
          "provider": "codex",
          "model": "gpt-5.4"
        },
        {
          "skill": "test",
          "status": "pending",
          "provider": "claude",
          "model": "claude-sonnet-4-6"
        },
        {
          "skill": "review",
          "status": "pending",
          "provider": "claude",
          "model": "claude-opus-4-6",
          "prompt": "Review the refactor for correctness and edge cases"
        }
      ]
    }
  ]
}
```

This is an explicit pin and bypasses automatic AI-slot assignment for that stage.
