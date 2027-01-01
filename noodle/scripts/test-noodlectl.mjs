import { spawnSync } from "node:child_process";

const candidates =
  process.platform === "win32"
    ? [
        ["py", ["-3"]],
        ["python", []],
      ]
    : [
        ["python3", []],
        ["python", []],
      ];

for (const [executable, prefixArgs] of candidates) {
  const result = spawnSync(
    executable,
    [...prefixArgs, "-m", "unittest", "discover", "-s", "scripts", "-p", "test_noodlectl.py"],
    { stdio: "inherit" },
  );
  if (result.error?.code === "ENOENT") {
    continue;
  }
  if (result.error) {
    console.error(`Could not run launcher tests with ${executable}: ${result.error.message}`);
    process.exit(1);
  }
  process.exit(result.status ?? 1);
}

console.error("Python 3 was not found; launcher tests cannot run.");
process.exit(1);
