# Model Routing

Not every task needs the same model. Formatting a file is a waste of Opus. Designing an architecture is a bad fit for a small, fast model. Noodle's routing system lets you match models to tasks.

## Defaults

Set your default model and ordered rate-limit fallbacks in `.noodle.toml`:

```toml
[routing.defaults]
provider = "devin"
model = "swe-2-1-medium"
fallbacks = ["swe-2-medium", "gpt-6-luna-medium"]
```

Every stage inherits the default unless the stage explicitly sets `provider` and `model` in `orders.json`.
For Devin, Noodle treats both SWE models as one capacity pool and GPT-6 Luna as another. Each pool is capped at two concurrent sessions. On a rate-limit failure, the scheduler uses the first configured model whose pool is available. If every configured pool is cooling down, Noodle waits for the earliest provider reset, then returns to the configured priority.

Pool limits apply to sessions launched by this Noodle project. They cannot account for sessions using the same Devin account elsewhere. Set `[concurrency].max_concurrency = 4` to use both two-session pools at once.
If Devin's error omits a reset time, Noodle uses a 15-minute estimated cooldown and labels it as an estimate in the dashboard.
Stages without an explicit model use the first priority model with capacity at dispatch. Once assigned, the model is persisted on the stage and remains pinned.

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

This gives the scheduler full control, and allows you to define your own criteria for routing tasks to the right model.
