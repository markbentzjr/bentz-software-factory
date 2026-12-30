# Local Devin ACP Turn Lifecycle

- A cancelled Devin turn is canonical `cancelled`, not `complete` or `result`; it must not count as a deliverable. The local controller finishes the interrupted turn and remains steerable for a replacement prompt.
- ACP `idle` success/cancellation completions require an active turn so startup or post-turn bookkeeping cannot prematurely close a session. Terminal `error` state updates and explicit failed `_cognition.ai/agent_stopped` notifications remain terminal even when no foreground activity was observed.
- Devin completion events carry `turn_sequence`; stale completions must not close a replacement turn.
- ACP writes are serialized and bounded. A write timeout is transport-fatal; caller cancellation returns to the caller without poisoning the transport, while the in-flight frame is allowed to finish so later frames cannot interleave. Shutdown escalation must run independently of the close RPC.
- The observability mirror never blocks the protocol reader. It drops oldest complete NDJSON lines under pressure, keeps line boundaries intact, and reports the drop count.

See also [[codebase/session-failure-classification-crash-only]], [[architecture/devin-cloud-acp-probe]], [[principles/fix-root-causes]]
