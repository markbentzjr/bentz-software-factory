# Windows atomic rename sharing

On Windows, replacing a file with `os.Rename` fails with `Access is denied` while another process holds the destination open, even for a short read. This is common in the factory because agents and the loop concurrently read runtime JSON files. `internal/filex.WriteFileAtomic` retries permission-denied renames for up to three seconds on Windows; do not replace it with non-atomic direct writes. If a rename still fails after the retry window, treat it as a real sharing or locking problem rather than ignoring it.
