const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");
const { test } = require("node:test");

const root = path.resolve(__dirname, "../..");
const frontend = path.join(root, "frontend");
const hook = path.join(root, "scripts/lint-changed-frontend.cjs");

test("lint hook checks only files from the edit event", () => {
  const dir = fs.mkdtempSync(path.join(frontend, "hook-test-"));
  try {
    const good = path.join(dir, "good.js");
    const bad = path.join(dir, "bad[1].js");
    fs.writeFileSync(good, "export const value = 1;\n");
    fs.writeFileSync(bad, "const broken = ;\n");

    function run(tool_input) {
      return spawnSync(process.execPath, [hook], {
        cwd: root,
        input: JSON.stringify({ cwd: root, tool_input }),
        encoding: "utf8",
      });
    }

    const goodResult = run({ file_path: good });
    assert.equal(goodResult.status, 0, goodResult.stderr);
    assert.doesNotMatch(goodResult.stdout, /Parsing error/);

    const badResult = run({ patch: `*** Begin Patch\n*** Update File: ${path.relative(root, bad)}\n*** End Patch` });
    assert.equal(badResult.status, 2, badResult.stderr);
    assert.match(badResult.stderr, /Parsing error/);
    assert.match(badResult.stderr, /bad\[1\]\.js/);

    const commandResult = run({ command: `*** Begin Patch\n*** Update File: ${path.relative(root, bad)}\n*** End Patch` });
    assert.equal(commandResult.status, 2, commandResult.stderr);
    assert.match(commandResult.stderr, /Parsing error/);
    assert.match(commandResult.stderr, /bad\[1\]\.js/);

    const unrelatedResult = run({ input: "*** Begin Patch\n*** Update File: backend/server.go\n*** Delete File: frontend/deleted.js\n*** End Patch" });
    assert.equal(unrelatedResult.status, 0, unrelatedResult.stderr);
    assert.equal(unrelatedResult.stdout, "");

    const movedResult = run({ input: `*** Begin Patch\n*** Update File: missing.js\n*** Move to: ${path.relative(root, bad)}\n*** End Patch` });
    assert.equal(movedResult.status, 2, movedResult.stderr);
    assert.match(movedResult.stderr, /Parsing error/);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
