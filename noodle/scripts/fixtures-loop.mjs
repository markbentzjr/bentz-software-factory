#!/usr/bin/env node

import { spawnSync } from "node:child_process";
import process from "node:process";

const mode = process.argv[2];
if (mode !== "check" && mode !== "record") {
  console.error("usage: node ./scripts/fixtures-loop.mjs <check|record>");
  process.exit(2);
}

const hashCommand = mode === "record" ? "sync" : "check";
const env = { ...process.env, NOODLE_LOOP_FIXTURE_MODE: mode };

function run(command, args) {
  const result = spawnSync(command, args, { stdio: "inherit", env });
  if (result.error) {
    console.error(result.error.message);
    process.exit(1);
  }
  if (result.status !== 0) {
    process.exit(result.status ?? 1);
  }
}

run("go", ["test", "./loop", "-run", "TestLoopDirectoryFixtures", "-count=1"]);
run("go", ["run", "./scripts/fixturehash", hashCommand, "--root", "loop/testdata"]);
