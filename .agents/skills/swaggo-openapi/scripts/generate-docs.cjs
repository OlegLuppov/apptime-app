const { spawnSync } = require("node:child_process");
const path = require("node:path");

const backendDir = path.resolve(__dirname, "../../../../backend");

function run(command, args) {
  const result = spawnSync(command, args, { cwd: backendDir, stdio: "inherit" });
  if (result.error) {
    console.error(`Failed to start ${command}: ${result.error.message}`);
    process.exit(1);
  }
  if (result.status !== 0) {
    console.error(`${command} failed${result.signal ? ` (signal ${result.signal})` : ""}`);
    process.exit(result.status || 1);
  }
}

run("go", ["generate", "./cmd/server"]);

const redocArgs = ["--yes", "@redocly/cli@1.34.5", "build-docs", "docs/swagger.yaml", "--output", "docs/redoc.html"];
if (process.platform === "win32") {
  run(process.env.ComSpec || "cmd.exe", ["/d", "/s", "/c", ["npx.cmd", ...redocArgs].join(" ")]);
} else {
  run("npx", redocArgs);
}
