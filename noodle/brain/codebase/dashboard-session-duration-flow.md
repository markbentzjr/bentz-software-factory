# Dashboard Session Duration Flow

- `internal/snapshot.LoadSnapshot` computes active-session duration at snapshot time. Recent history already stores `mise.HistoryItem.DurationS`; copy it into `Session.DurationSeconds` when building the snapshot.
- `server.snapshotForHash` masks duration and activity timestamps so elapsed time alone does not trigger WebSocket broadcasts. Clone `Sessions` and `Active` before masking, or the outgoing snapshot is mutated too.
- The WebSocket sends snapshots on meaningful state changes, not every second. The dashboard should advance active durations locally from `snapshot.updated_at` rather than adding per-second server broadcasts.
