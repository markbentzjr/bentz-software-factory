# Agent sessions use the local Noodle binary

Agent sessions call bare `noodle` for schemas, control commands, and adapter operations. A separately installed `noodle.exe` on the host PATH can shadow the factory checkout's binary and emit false configuration warnings (for example, claiming the Devin provider is unsupported). Dispatch therefore prepends the running `os.Executable()` directory to the child PATH and exposes it as `NOODLE_BIN`.

On Windows the canonical `pnpm build` output is the extensionless `bin/noodle`; older `bin/noodle.exe` files may exist and become stale. Launcher logic must prefer the canonical output and accept both `noodle` and `noodle.exe` process names.
