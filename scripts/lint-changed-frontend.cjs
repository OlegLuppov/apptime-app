const fs = require("node:fs");
const path = require("node:path");

const repoRoot = path.resolve(__dirname, "..");
const frontendRoot = path.join(repoRoot, "frontend");
const lintableExtension = /\.(?:[cm]?[jt]s|[jt]sx)$/i;

function changedPaths(input) {
  if (typeof input === "string") {
    return patchPaths(input);
  }
  if (!input || typeof input !== "object") {
    return [];
  }

  const paths = [];
  for (const key of ["file_path", "path"]) {
    if (typeof input[key] === "string") paths.push(input[key]);
  }
  for (const key of ["patch", "input", "command"]) {
    if (typeof input[key] === "string") paths.push(...patchPaths(input[key]));
  }
  return paths;
}

function patchPaths(patch) {
  const files = [];
  for (const line of patch.split(/\r?\n/)) {
    const match = /^\*\*\* (?:Add File|Update File|Move to): (.+)$/.exec(line);
    if (match) files.push(match[1]);
  }
  return files;
}

async function main() {
  const event = JSON.parse(fs.readFileSync(0, "utf8"));
  const cwd = typeof event.cwd === "string" ? event.cwd : repoRoot;
  const files = [...new Set(changedPaths(event.tool_input).map((file) => path.resolve(cwd, file)))].filter((file) => {
    const relative = path.relative(frontendRoot, file);
    return relative && !relative.startsWith(`..${path.sep}`) && relative !== ".." && !path.isAbsolute(relative)
      && lintableExtension.test(file) && fs.existsSync(file) && fs.statSync(file).isFile();
  });
  if (files.length === 0) return;

  const { ESLint } = require(path.join(frontendRoot, "node_modules", "eslint"));
  const eslint = new ESLint({ cwd: frontendRoot, globInputPaths: false });
  const checked = [];
  for (const file of files) {
    if (!(await eslint.isPathIgnored(file))) checked.push(file);
  }
  if (checked.length === 0) return;

  const results = await eslint.lintFiles(checked);
  const formatter = await eslint.loadFormatter();
  const output = formatter.format(results);
  if (results.some((result) => result.errorCount > 0)) {
    process.stderr.write(output);
    process.exitCode = 2;
  } else if (output) {
    process.stdout.write(JSON.stringify({ hookSpecificOutput: { hookEventName: "PostToolUse", additionalContext: output } }));
  }
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 2;
});
