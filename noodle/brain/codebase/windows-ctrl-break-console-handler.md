# Windows CTRL_BREAK Console Handler

- `SetConsoleCtrlHandler(NULL, TRUE)` only makes a process ignore CTRL+C. It does not protect the process from CTRL_BREAK.
- When a Python helper attaches to a target console to call `GenerateConsoleCtrlEvent` or `os.kill(..., signal.CTRL_BREAK_EVENT)`, install a real ctypes handler that returns true for CTRL+C and CTRL_BREAK before sending the signal.
- Register the handler after `AttachConsole`. Console attachment resets the handler table.
- Keep the ctypes callback object alive until after the signal and settling delay, or Python can collect it while Windows still holds the pointer.

See also [[codebase/windows-cross-build-needs-os-specific-process-control]], [[principles/fix-root-causes]]
