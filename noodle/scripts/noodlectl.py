#!/usr/bin/env python3
"""Windows helper behind noodle.bat for starting and stopping Noodle."""

from __future__ import annotations

import csv
import ctypes
import os
import re
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path

TOOL_ROOT = Path(__file__).resolve().parents[1]
ROOT = Path(os.environ.get("NOODLE_PROJECT_DIR", str(TOOL_ROOT.parent))).resolve()
LOCK_PATH = ROOT / ".noodle" / "noodle.lock"
LAUNCHER_PID_PATH = ROOT / ".noodle" / "launcher.pid"
LAUNCHER_LOG_PATH = ROOT / ".noodle" / "noodle-launcher.log"
STOP_TIMEOUT_SECONDS = 20


class LauncherError(Exception):
    pass


def windows_process_env() -> dict[str, str]:
    env = os.environ.copy()
    path_additions = [
        Path("C:/Program Files/Git/usr/bin"),
        Path("C:/Program Files/Git/bin"),
        Path("C:/Program Files/GitHub CLI"),
    ]
    existing = [str(path) for path in path_additions if path.is_dir()]
    if existing:
        env["PATH"] = os.pathsep.join(existing + [env.get("PATH", "")])
    return env


def noodle_executable() -> str:
    candidates = [TOOL_ROOT / "bin" / "noodle", TOOL_ROOT / "bin" / "noodle.exe"]
    path_binary = shutil.which("noodle")
    if path_binary:
        candidates.append(Path(path_binary))

    for candidate in candidates:
        if candidate.is_file():
            return str(candidate)

    raise LauncherError(
        "noodle binary was not found. Build it with `pnpm build` or install noodle onto PATH."
    )


def configured_port() -> int:
    config_path = ROOT / ".noodle.toml"
    try:
        lines = config_path.read_text(encoding="utf-8").splitlines()
    except OSError:
        return 3000

    in_server = False
    for line in lines:
        stripped = line.strip()
        if stripped.startswith("["):
            in_server = stripped == "[server]"
            continue
        if in_server:
            match = re.match(r"port\s*=\s*(\d+)", stripped)
            if match:
                return int(match.group(1))
    return 3000


def read_pid_file(path: Path) -> int | None:
    try:
        first_line = path.read_text(encoding="utf-8").splitlines()[0].strip()
    except (OSError, IndexError):
        return None
    try:
        pid = int(first_line)
    except ValueError:
        return None
    return pid if pid > 0 else None


def read_managed_pid() -> int | None:
    candidates = dict.fromkeys(
        pid for pid in (read_pid_file(LOCK_PATH), read_pid_file(LAUNCHER_PID_PATH)) if pid is not None
    )
    for pid in candidates:
        if process_running(pid):
            return pid

    listener_pid = listening_process_pid()
    if listener_pid is not None and process_running(listener_pid):
        return listener_pid
    return None


def process_image_running(pid: int | None) -> bool:
    if pid is None:
        return False
    try:
        result = subprocess.run(
            ["tasklist", "/FI", f"PID eq {pid}", "/FO", "CSV", "/NH"],
            capture_output=True,
            text=True,
            errors="replace",
            timeout=5,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired):
        return False

    first_line = result.stdout.splitlines()[0] if result.stdout.splitlines() else ""
    try:
        row = next(csv.reader([first_line]))
    except (csv.Error, StopIteration):
        return False
    if len(row) < 2:
        return False
    try:
        row_pid = int(row[1])
    except ValueError:
        return False
    return row[0].lower() in {"noodle", "noodle.exe"} and row_pid == pid


def powershell_output(script: str) -> str | None:
    executable = shutil.which("powershell.exe") or shutil.which("powershell") or "powershell.exe"
    try:
        result = subprocess.run(
            [executable, "-NoProfile", "-NonInteractive", "-Command", script],
            capture_output=True,
            text=True,
            errors="replace",
            timeout=5,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired):
        return None
    if result.returncode != 0:
        return None
    return result.stdout.strip()


def process_command_line(pid: int) -> str | None:
    script = (
        f"$process = Get-CimInstance Win32_Process -Filter 'ProcessId = {pid}'; "
        "if ($process) { [Console]::Write($process.CommandLine) }"
    )
    return powershell_output(script)


def is_managed_noodle_command(command_line: str) -> bool:
    normalized_command = command_line.replace("/", "\\").casefold()
    normalized_root = str(ROOT).replace("/", "\\").rstrip("\\").casefold()
    has_start_command = re.search(r"(?:^|\s)start(?:\s|$)", normalized_command) is not None
    return has_start_command and normalized_root in normalized_command


def process_running(pid: int | None) -> bool:
    if not process_image_running(pid) or pid is None:
        return False
    command_line = process_command_line(pid)
    return command_line is not None and is_managed_noodle_command(command_line)


def listening_process_pid() -> int | None:
    script = (
        f"Get-NetTCPConnection -State Listen -LocalPort {configured_port()} "
        "-ErrorAction SilentlyContinue | "
        "Select-Object -ExpandProperty OwningProcess -Unique"
    )
    output = powershell_output(script)
    if not output:
        return None
    for line in output.splitlines():
        try:
            return int(line.strip())
        except ValueError:
            continue
    return None


def wait_until_stopped(pid: int, timeout_seconds: float) -> bool:
    deadline = time.monotonic() + timeout_seconds
    while time.monotonic() < deadline:
        if not process_image_running(pid):
            return True
        time.sleep(0.25)
    return not process_image_running(pid)


def send_ctrl_break(pid: int) -> None:
    if os.name != "nt":
        raise LauncherError("graceful stop is only implemented on Windows")

    kernel32 = ctypes.windll.kernel32
    kernel32.FreeConsole()
    if not kernel32.AttachConsole(pid):
        raise ctypes.WinError()

    try:
        # CTRL_BREAK ignores the NULL-handler opt-out, which only covers CTRL+C.
        handler_type = ctypes.WINFUNCTYPE(ctypes.c_int, ctypes.c_ulong)

        def ignore_control_event(control_type: int) -> bool:
            return control_type in {signal.CTRL_C_EVENT, signal.CTRL_BREAK_EVENT}

        handler = handler_type(ignore_control_event)
        if not kernel32.SetConsoleCtrlHandler(handler, True):
            raise ctypes.WinError()
        os.kill(pid, signal.CTRL_BREAK_EVENT)
        time.sleep(0.25)
    finally:
        kernel32.FreeConsole()


def start() -> int:
    pid = read_managed_pid()
    if process_running(pid):
        print(f"Noodle is already running (PID {pid}).")
        print(f"Web UI: http://localhost:{configured_port()}")
        return 0

    try:
        executable = noodle_executable()
    except LauncherError as exc:
        print(exc)
        return 1

    creation_flags = subprocess.CREATE_NEW_CONSOLE | subprocess.CREATE_NEW_PROCESS_GROUP
    startupinfo = subprocess.STARTUPINFO()
    startupinfo.dwFlags |= subprocess.STARTF_USESHOWWINDOW
    startupinfo.wShowWindow = 0
    command = [executable, "--project-dir", str(ROOT), "start"]
    try:
        LAUNCHER_LOG_PATH.parent.mkdir(parents=True, exist_ok=True)
        with LAUNCHER_LOG_PATH.open("wb") as log:
            process = subprocess.Popen(
                command,
                cwd=ROOT,
                creationflags=creation_flags,
                startupinfo=startupinfo,
                stdin=subprocess.DEVNULL,
                stdout=log,
                stderr=subprocess.STDOUT,
                close_fds=True,
                env=windows_process_env(),
            )
    except OSError as exc:
        print(f"Noodle did not start: {exc}")
        return 1

    time.sleep(1)
    if process.poll() is not None:
        LAUNCHER_PID_PATH.unlink(missing_ok=True)
        print(f"Noodle exited during startup with code {process.returncode}.")
        return 1

    lock_pid = read_pid_file(LOCK_PATH)
    LAUNCHER_PID_PATH.write_text(str(lock_pid or process.pid) + "\n", encoding="utf-8")
    print(f"Noodle started (PID {process.pid}) in the background.")
    print(f"Log: {LAUNCHER_LOG_PATH}")
    print(f"Web UI: http://localhost:{configured_port()}")
    print("Run `noodle.bat stop` to stop it.")
    return 0


def stop() -> int:
    pid = read_managed_pid()
    if not process_running(pid):
        LAUNCHER_PID_PATH.unlink(missing_ok=True)
        print("Noodle is not running.")
        return 0

    assert pid is not None
    signalled = False
    print(f"Stopping Noodle (PID {pid})...")
    try:
        send_ctrl_break(pid)
        signalled = True
    except (OSError, LauncherError) as exc:
        print(f"Graceful stop signal failed: {exc}")

    wait_seconds = STOP_TIMEOUT_SECONDS if signalled else 2
    if wait_until_stopped(pid, wait_seconds):
        LAUNCHER_PID_PATH.unlink(missing_ok=True)
        print("Noodle stopped.")
        return 0

    print("Graceful stop did not finish; forcing the process tree to stop.")
    result = subprocess.run(
        ["taskkill", "/PID", str(pid), "/T", "/F"],
        capture_output=True,
        text=True,
        errors="replace",
        check=False,
    )
    if result.returncode == 0 or not process_running(pid):
        LAUNCHER_PID_PATH.unlink(missing_ok=True)
        print("Noodle stopped.")
        return 0

    message = (result.stderr or result.stdout).strip()
    print(f"Noodle did not stop: {message}")
    return 1


def status() -> int:
    pid = read_managed_pid()
    if process_running(pid):
        print(f"Noodle is running (PID {pid}).")
        print(f"Web UI: http://localhost:{configured_port()}")
        print(f"Log: {LAUNCHER_LOG_PATH}")
    else:
        print("Noodle is not running.")
    return 0


def open_ui() -> int:
    url = f"http://localhost:{configured_port()}"
    print(f"Opening {url}")
    os.startfile(url)  # type: ignore[attr-defined]
    return 0


def restart() -> int:
    stop_result = stop()
    if stop_result != 0:
        return stop_result
    return start()


def pause_after_action() -> None:
    try:
        input("Press Enter to continue...")
    except EOFError:
        pass


def menu() -> int:
    while True:
        print()
        status()
        print()
        print("1. Start Noodle")
        print("2. Stop Noodle")
        print("3. Restart Noodle")
        print("4. Open web UI")
        print("5. Exit")
        try:
            choice = input("Choose an option: ").strip().lower()
        except EOFError:
            print()
            return 0

        if choice in {"1", "start"}:
            start()
            pause_after_action()
        elif choice in {"2", "stop"}:
            stop()
            pause_after_action()
        elif choice in {"3", "restart"}:
            restart()
            pause_after_action()
        elif choice in {"4", "ui", "open"}:
            open_ui()
            pause_after_action()
        elif choice in {"5", "exit", "quit", "q"}:
            return 0
        else:
            print("Choose 1, 2, 3, 4, or 5.")


def usage() -> str:
    return """Usage: noodle.bat [start|stop|restart|status|ui]

Without arguments, opens an interactive menu.
"""


def main(argv: list[str]) -> int:
    if not argv:
        return menu()

    action = argv[0].lower()
    if action in {"-h", "--help", "help"}:
        print(usage())
        return 0
    if len(argv) != 1:
        print(usage())
        return 2

    actions = {
        "start": start,
        "stop": stop,
        "restart": restart,
        "status": status,
        "ui": open_ui,
    }
    command = actions.get(action)
    if command is None:
        print(usage())
        return 2
    return command()


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
