# Prove It Works

**Principle:** Every task output must be verified by checking the real thing directly — not by inferring from proxies, self-reports, or "it compiles."

## Why

Unverified work has unknown correctness. Indirect verification (file mtimes, output freshness, agent self-reports, cached screenshots) feels cheaper than direct observation, but acting on a wrong inference costs far more than checking the source.

## Pattern

After completing any task, ask: **"How do I prove this actually works?"**

### Check the real thing, not a proxy
- **Check process liveness directly** (PID, process table), not indirectly (tmux pane status, file mtime).
- **Read the actual value**, not a cached or derived representation.
- **When verification fails, suspect the observation method** before suspecting the system.

### Code / Features
1. Build it (necessary but not sufficient)
2. Run it and exercise the actual feature path
3. Check the full chain: does data flow from input to output?
4. For integrations (IPC, sockets), test the full communication path end-to-end

### Skills / Scripts / Tools
1. Spawn a subagent to actually use the skill end-to-end
2. Run scripts with real inputs and verify output
3. Test error paths: bad input, missing files, timeouts

### General
- If you can run it, run it
- Prefer automated verification over manual inspection

### External data semantics

- Prove externally sourced semantics against source-native artifacts end to end: captured input, normalized output, and negative invariants (fields that must stay blank or untranslated).
- For source-scope/restriction corrections, define the object being scoped (agency operations, public portal/database, or pack artifact) and map each acceptance-critical claim to exact authoritative URL(s) with access or verification dates. When different pages establish different claims, cite each one and reconcile apparent contradictions instead of cherry-picking.
- Synthetic regression tests lock the behavior, but cannot alone prove a live external source interpretation.
- Audit evidence must be durable and reviewable. A local temporary script or cache can supplement committed tests, fixtures, or CI artifacts; it cannot be the sole proof.
- When the authoritative source is unavailable or uncommitted, tests prove the reconstruction's behavior, not its fidelity to the missing source. Isolate the reconstruction, disclose provenance and exclusions, and state the residual review risk.

### Delegation: trust artifacts, not self-reports

When verifying delegated work, inspect the actual output artifact (`git diff --stat`, file contents, runtime behavior) — never the delegate's summary of what they claim to have done. Agents report what they intended, not always what happened. Scope violations and silent failures are invisible in self-reports but obvious in artifacts.

## Relationship to Other Principles

[[principles/fix-root-causes]] extends this to debugging — check the real cause, not the proxied symptom.

See also [[principles/foundational-thinking]]
