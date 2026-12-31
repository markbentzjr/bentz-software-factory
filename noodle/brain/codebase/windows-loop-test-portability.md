# Windows Loop Test Portability

# Windows loop test portability

- Build expected file paths with `filepath.Join` rather than hard-coded Unix paths.
- Do not concatenate `filepath.Join` output into JSON string literals. Windows backslashes can form invalid JSON escapes such as `\U`; encode fixtures with `encoding/json`.
- Tests that isolate `os.UserHomeDir` must set `USERPROFILE` as well as `HOME` on Windows.
- To force runtime write failures portably, point the runtime directory at a regular file instead of relying on POSIX permissions.
- Permission-bit tests that require POSIX behavior should skip on Windows.
- Use a Node wrapper to set environment variables for package scripts instead of POSIX inline assignments.

See also [[principles/fix-root-causes]]
