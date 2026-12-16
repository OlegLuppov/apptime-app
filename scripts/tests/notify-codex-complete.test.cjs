const assert = require("node:assert/strict");
const { test } = require("node:test");
const { notify } = require("../notify-codex-complete.cjs");

test("uses the Windows notification API on Windows", () => {
  const calls = [];
  notify("win32", (...args) => calls.push(args));
  assert.equal(calls.length, 1);
  const [command, args] = calls[0];
  assert.equal(command, "powershell.exe");
  assert.deepEqual(args.slice(0, 3), ["-NoProfile", "-NonInteractive", "-EncodedCommand"]);
  const script = Buffer.from(args[3], "base64").toString("utf16le");
  assert.match(script, /ToastNotificationManager/);
  assert.match(script, /Task completed/);
});

test("uses Notification Center on macOS", () => {
  const calls = [];
  notify("darwin", (...args) => calls.push(args));
  assert.equal(calls.length, 1);
  assert.equal(calls[0][0], "osascript");
  assert.match(calls[0][1][1], /display notification "Task completed" with title "Codex"/);
});

test("does nothing on other platforms", () => {
  notify("linux", () => assert.fail("unexpected notification command"));
});
