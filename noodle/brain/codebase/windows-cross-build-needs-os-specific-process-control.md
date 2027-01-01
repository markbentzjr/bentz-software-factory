# Windows Cross-Build Needs OS-Specific Process Control

- Shared process-management code cannot reference Unix-only syscall APIs (`SysProcAttr.Setpgid`, `Getpgid`, `Kill`) in files compiled for all targets.
- GoReleaser cross-compiling for `windows/*` fails at compile time if those symbols exist in common files.
- Keep process-group signaling in `//go:build !windows` files and provide Windows-specific fallbacks in `//go:build windows` files.
- For PID liveness on Windows, use `OpenProcess` and `GetExitCodeProcess`.
- Put process sessions in a Job Object with `KILL_ON_JOB_CLOSE` so descendants stop with the session or Noodle process. Start the root suspended and assign it before resuming.
- For recovered sessions without an in-memory Job Object, use `taskkill /T` to stop the recorded process tree.
