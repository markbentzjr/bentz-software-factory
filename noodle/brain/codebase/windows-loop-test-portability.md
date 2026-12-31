# Windows Loop Test Portability

- Do not concatenate `filepath.Join` output into JSON string literals in tests. Windows paths contain backslashes, and sequences like `\U` make invalid JSON escapes. Encode test JSON with `encoding/json`.
- `os.UserHomeDir` on Windows uses `USERPROFILE` or `HOMEDRIVE`/`HOMEPATH`, not `HOME`. Tests that isolate the home directory must set `USERPROFILE` as well as `HOME`.
- `chmod 0444` on a directory is not reliable write-failure injection on Windows. Use a filesystem shape that fails on every platform, such as a regular file where runtime code expects a directory.

See also [[principles/fix-root-causes]]
