# Devin per-role model routing

- The Models page assigns a primary model independently to `scheduler` and `ai-1` through `ai-4`. Assignments and fallback lists persist in `.noodle/model-assignments.json`.
- Each role stores its own ordered fallback list. The selected primary is excluded, while the other configured models remain eligible fallbacks.
- Keep the inherited-model marker on a new stage until dispatch chooses its role. Dispatch assigns the first free AI slot; schedule stages use the separate scheduler role.
- Rate-limit recovery follows the failed stage's assigned role. When every model pool in that role's fallback chain is cooling down, preserve completed stages and wait for the earliest reset.
- Changing a role assignment must update both loop config and the live Mise builder so future scheduler briefs use the new assignments.

See also [[runtime-routing-owned-by-orders]], [[principles/subtract-before-you-add]]
