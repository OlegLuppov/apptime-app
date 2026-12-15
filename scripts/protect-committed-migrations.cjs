const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");

const root = path.resolve(__dirname, "..");

function editPaths(input) {
  if (typeof input === "string") return patchPaths(input);
  if (!input || typeof input !== "object") return [];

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
  return patch.split(/\r?\n/).flatMap((line) => {
    const match = /^\*\*\* (?:Add File|Update File|Delete File|Move to): (.+)$/.exec(line);
    return match ? [match[1]] : [];
  });
}

function deny(reason) {
  process.stdout.write(JSON.stringify({ hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: reason } }));
}

function appendedCreateTable(input, file) {
  const patch = typeof input === "string" ? input : input?.patch ?? input?.input ?? input?.command;
  if (typeof patch !== "string" || patchPaths(patch).length !== 1) return null;
  const lines = patch.split(/\r?\n/);
  const hunks = lines.filter((line) => /^@@(?: |$)/.test(line));
  if (hunks.length !== 1 || !lines.some((line) => line.startsWith("*** Update File: "))) return null;
  const body = lines.slice(lines.findIndex((line) => /^@@(?: |$)/.test(line)) + 1);
  const context = [];
  const added = [];
  let adding = false;
  for (const line of body) {
    if (line === "*** End Patch" || line === "*** End of File") continue;
    if (line.startsWith("+")) {
      adding = true;
      added.push(line.slice(1));
    } else if (line.startsWith(" ") && !adding) {
      context.push(line.slice(1));
    } else {
      return null;
    }
  }
  const previous = context.join("\n").trimEnd();
  const original = fs.readFileSync(file, "utf8").replace(/\r\n/g, "\n").trimEnd();
  if (!previous || !previous.endsWith(";") || previous.split("\n").at(-1).includes("--") || !original.endsWith(previous)) return null;
  const sql = added.join("\n").trim();
  if (!/^CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?[a-z_][a-z_0-9.]*\s*\([^;'"`$]*\)\s*;$/is.test(sql) || /--|\/\*/.test(sql)) return null;
  return `${sql}\n`;
}

function createFollowup(committed, sql) {
  const dir = path.join(root, "backend", "migrations");
  const names = [...fs.readdirSync(dir), ...committed.map((file) => path.basename(file))];
  let version = Math.max(0, ...names.map((name) => Number(/^(\d+)_.*\.sql$/i.exec(name)?.[1] || 0))) + 1;
  while (true) {
    const name = `${String(version).padStart(3, "0")}_followup.sql`;
    try {
      fs.writeFileSync(path.join(dir, name), sql, { flag: "wx" });
      return `backend/migrations/${name}`;
    } catch (error) {
      if (error.code !== "EEXIST") throw error;
      version++;
    }
  }
}

try {
  const event = JSON.parse(fs.readFileSync(0, "utf8"));
  const cwd = typeof event.cwd === "string" ? event.cwd : root;
  const paths = editPaths(event.tool_input).map((file) => path.relative(root, path.resolve(cwd, file)).replaceAll("\\", "/"));
  if (paths.length > 0) {
    const output = execFileSync("git", ["-c", `safe.directory=${root.replaceAll("\\", "/")}`, "ls-tree", "-r", "-z", "--name-only", "HEAD", "--", "backend/migrations"], { cwd: root, encoding: "utf8" });
    const normalize = (file) => process.platform === "win32" ? file.toLowerCase() : file;
    const committed = new Set(output.split("\0").filter((file) => /\.sql$/i.test(file)).map(normalize));
    const protectedPath = paths.find((file) => committed.has(normalize(file)));
    if (protectedPath) {
      const sql = appendedCreateTable(event.tool_input, path.join(root, protectedPath));
      if (sql) {
        const followup = createFollowup(output.split("\0").filter(Boolean), sql);
        deny(`Cannot change committed migration ${protectedPath}. Created ${followup} with the added CREATE TABLE. Verify it implements the request, register it in backend/migrations/migrate.go and compose.yaml, and follow docs/guides/migrations.md.`);
      } else {
        deny(`Cannot change committed migration ${protectedPath}. Create a new migration containing the requested schema or data changes, register it in backend/migrations/migrate.go and compose.yaml, and follow docs/guides/migrations.md. Do not copy changes inside an existing statement without converting them to a migration for existing databases.`);
      }
    }
  }
} catch (error) {
  deny(`Cannot protect committed migrations: ${error.message}`);
}
