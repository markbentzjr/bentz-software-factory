# Windows loop test portability

- Build expected file paths with `filepath.Join` rather than hard-coded Unix paths.
- Use `encoding/json` for fixtures that contain filesystem paths so Windows backslashes are escaped.
- Tests that override `HOME` should also set `USERPROFILE` when exercising `os.UserHomeDir` on Windows.
- To force a runtime write failure portably, point the runtime directory at a regular file instead of relying on POSIX permissions.
- Permission-bit tests that require POSIX behavior should skip on Windows.
- Use a Node wrapper to set environment variables for package scripts instead of POSIX inline assignments.
