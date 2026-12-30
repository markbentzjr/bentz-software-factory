# Local Devin ACP Turn Lifecycle

- A cancelled Devin turn is canonical `cancelled`, not `complete` or `result`; it must not count as a deliverable. The local controller finishes the interrupted turn and remains steerable for a replacement prompt.
- ACP `idle`/`error` state updates and explicit failed `_cognition.ai/agent_stopped` notifications are terminal even when no prior chunk, running state, or message ID was observed.
- Devin completion events carry `turn_sequence`; stale completions must not close a replacement turn.
- ACP writes are transport-fatal when cancelled or timed out because a partial frame cannot be distinguished from a clean write. Shutdown escalation must run independently of the close RPC.
- The observability mirror never blocks the protocol reader. It drops oldest complete NDJSON lines under pressure, keeps line boundaries intact, and reports the drop count.

See also [[codebase/session-failure-classification-crash-only]], [[architecture/devin-cloud-acp-probe]], [[principles/fix-root-causes]]
