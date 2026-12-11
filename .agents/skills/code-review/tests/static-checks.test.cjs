"use strict";

const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");

const script = path.resolve(__dirname, "../scripts/static-checks.cjs");

function fixture(run) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "apptime-review-"));
  try {
    fs.mkdirSync(path.join(root, "frontend"));
    run(root);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
}

function invoke(root, ...args) {
  return spawnSync(process.execPath, [script, ...args], { cwd: root, encoding: "utf8" });
}

function mockTool(root, relative, source) {
  const target = path.join(root, "frontend", "node_modules", relative);
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.writeFileSync(target, source);
}

test("requires an explicit project", () => fixture((root) => {
  assert.equal(invoke(root).status, 2);
  assert.equal(invoke(root, "--frontend", "--unknown").status, 2);
}));

test("reports missing frontend tools as unsuccessful", () => fixture((root) => {
  const result = invoke(root, "--frontend");
  assert.equal(result.status, 1);
  assert.match(result.stderr, /Unavailable: Frontend ESLint/);
  assert.match(result.stderr, /Unavailable: Frontend TypeScript/);
  assert.match(result.stdout, /0\/2 checks passed/);
}));

test("runs both frontend checks even when one fails", () => fixture((root) => {
  mockTool(root, "eslint/bin/eslint.js", "process.exit(4);");
  mockTool(root, "typescript/bin/tsc", "console.log(JSON.stringify(process.argv.slice(2)));");
  const result = invoke(root, "--frontend");
  assert.equal(result.status, 1);
  assert.match(result.stdout, /FAIL: Frontend ESLint/);
  assert.match(result.stdout, /PASS: Frontend TypeScript/);
  assert.match(result.stdout, /\[\"--noEmit\",\"--incremental\",\"false\"\]/);
  assert.match(result.stdout, /1\/2 checks passed/);
}));

test("succeeds only when selected frontend checks succeed", () => fixture((root) => {
  mockTool(root, "eslint/bin/eslint.js", "process.exit(0);");
  mockTool(root, "typescript/bin/tsc", "process.exit(0);");
  const result = invoke(root, "--frontend");
  assert.equal(result.status, 0);
  assert.match(result.stdout, /2\/2 checks passed/);
  assert.doesNotMatch(result.stdout, /Go vet/);
}));
