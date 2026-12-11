#!/usr/bin/env node
"use strict";

const { spawnSync } = require("node:child_process");
const { existsSync } = require("node:fs");
const path = require("node:path");

const args = process.argv.slice(2);
if (!args.length || args.some((arg) => !["--backend", "--frontend"].includes(arg))) {
  console.error("Usage: node static-checks.cjs --backend and/or --frontend (run from repository root)");
  process.exit(2);
}

const root = process.cwd();
const checks = [];
const goEnv = { ...process.env, GOPROXY: "off", GOTOOLCHAIN: "local" };

function run(name, command, commandArgs, cwd, env = process.env, failOnOutput = false) {
  console.log(`\n== ${name} ==`);
  const result = spawnSync(command, commandArgs, { cwd, env, encoding: "utf8", maxBuffer: 16 * 1024 * 1024 });
  if (result.stdout) process.stdout.write(result.stdout);
  if (result.stderr) process.stderr.write(result.stderr);
  const ok = !result.error && result.status === 0 && !(failOnOutput && result.stdout.trim());
  if (result.error) console.error(`Unavailable: ${result.error.message}`);
  if (result.signal) console.error(`Interrupted: ${result.signal}`);
  console.log(`${ok ? "PASS" : "FAIL"}: ${name}`);
  checks.push({ name, ok });
}

if (args.includes("--backend")) {
  const backend = path.join(root, "backend");
  run("Go formatting (gofmt -l)", "gofmt", ["-l", "."], backend, goEnv, true);
  run("Go vet", "go", ["vet", "./..."], backend, goEnv);
}

if (args.includes("--frontend")) {
  const frontend = path.join(root, "frontend");
  const eslint = path.join(frontend, "node_modules", "eslint", "bin", "eslint.js");
  const tsc = path.join(frontend, "node_modules", "typescript", "bin", "tsc");
  for (const [name, executable, commandArgs] of [
    ["Frontend ESLint", eslint, ["."]],
    ["Frontend TypeScript", tsc, ["--noEmit", "--incremental", "false"]],
  ]) {
    if (!existsSync(executable)) {
      console.error(`\nUnavailable: ${name} (${executable}); dependencies are not installed`);
      checks.push({ name, ok: false });
      continue;
    }
    run(name, process.execPath, [executable, ...commandArgs], frontend);
  }
}

console.log(`\nSummary: ${checks.filter((check) => check.ok).length}/${checks.length} checks passed. Results cover the current working tree, not a Git commit.`);
if (checks.some((check) => !check.ok)) process.exitCode = 1;
