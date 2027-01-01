import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import noodlectl


class ManagedProcessTests(unittest.TestCase):
    def test_live_lock_pid_wins_over_stale_launcher_pid(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            root = Path(temp_dir)
            runtime_dir = root / ".noodle"
            runtime_dir.mkdir()
            lock_path = runtime_dir / "noodle.lock"
            launcher_pid_path = runtime_dir / "launcher.pid"
            lock_path.write_text("43832\n", encoding="utf-8")
            launcher_pid_path.write_text("51188\n", encoding="utf-8")

            with (
                patch.multiple(
                    noodlectl,
                    ROOT=root,
                    LOCK_PATH=lock_path,
                    LAUNCHER_PID_PATH=launcher_pid_path,
                ),
                patch.object(noodlectl, "process_running", side_effect=lambda pid: pid == 43832) as running,
            ):
                self.assertEqual(noodlectl.read_managed_pid(), 43832)
                running.assert_called_once_with(43832)

    def test_launcher_pid_is_used_when_live_lock_pid_is_stale(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            root = Path(temp_dir)
            runtime_dir = root / ".noodle"
            runtime_dir.mkdir()
            lock_path = runtime_dir / "noodle.lock"
            launcher_pid_path = runtime_dir / "launcher.pid"
            lock_path.write_text("43832\n", encoding="utf-8")
            launcher_pid_path.write_text("51188\n", encoding="utf-8")

            with (
                patch.multiple(
                    noodlectl,
                    ROOT=root,
                    LOCK_PATH=lock_path,
                    LAUNCHER_PID_PATH=launcher_pid_path,
                ),
                patch.object(noodlectl, "process_running", side_effect=lambda pid: pid == 51188),
                patch.object(noodlectl, "listening_process_pid", return_value=None),
            ):
                self.assertEqual(noodlectl.read_managed_pid(), 51188)

    def test_process_identity_requires_this_project_and_start_command(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            root = Path(temp_dir)
            with patch.object(noodlectl, "ROOT", root):
                command = f'"C:/tools/noodle.exe" start --project-dir "{root.as_posix()}"'
                self.assertTrue(noodlectl.is_managed_noodle_command(command))
                self.assertFalse(
                    noodlectl.is_managed_noodle_command(
                        '"C:/tools/noodle.exe" start --project-dir "C:/other/project"'
                    )
                )
                self.assertFalse(
                    noodlectl.is_managed_noodle_command(
                        f'"C:/tools/noodle.exe" status --project-dir "{root.as_posix()}"'
                    )
                )


if __name__ == "__main__":
    unittest.main()
