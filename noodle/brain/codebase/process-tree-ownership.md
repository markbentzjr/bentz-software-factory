# Agent process trees belong to sessions

- `dispatcher.ProcessHandle` owns each provider's root process and all descendants.
- Windows starts the root suspended, assigns it to a Job Object with `KILL_ON_JOB_CLOSE`, then resumes it. Session completion waits for descendants to exit. If Noodle exits unexpectedly, the OS terminates them when the job handle closes.
- Unix and macOS start each session in a process group whose ID matches the root PID. Session completion and startup recovery stop that group, including children whose leader already exited.
- Unix PID-based shutdown signals the recorded process group directly; it does not require the root PID to remain alive.
- Recovered Windows sessions use `taskkill /T` while the root PID is live. New sessions use Job Objects so child processes cannot outlive Noodle.
- Persist process metadata before sending the first provider prompt. Recovery marks running sessions without a PID record exited and stops recorded processes whose session metadata is missing.
- A Kyron Android Emulator and its QEMU children remained in an invalid worktree after the agent session exited. Their current directory kept Windows from renaming the worktree.
- Worktree setup failures remain order-local as a fallback. Persist the failed stage and notify the scheduler when the OS still refuses quarantine.
