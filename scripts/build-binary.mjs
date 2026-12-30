#!/usr/bin/env node

import { execFileSync } from "node:child_process";
import { mkdirSync, rmSync } from "node:fs";
import path from "node:path";
import process from "node:process";

const isWindows = process.platform === "win32";
const output = path.join("bin", isWindows ? "noodle.exe" : "noodle");

mkdirSync(path.dirname(output), { recursive: true });

try {
  execFileSync("go", ["build", "-o", output, "."], { stdio: "inherit" });
} catch {
  console.error("go build failed");
  process.exit(1);
}

if (isWindows) {
  try {
    rmSync(path.join("bin", "noodle"), { force: true });
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    console.error(`could not remove legacy bin/noodle: ${message}`);
    process.exit(1);
  }
}
