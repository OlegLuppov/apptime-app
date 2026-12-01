const { spawn, spawnSync } = require("node:child_process");
const { randomBytes } = require("node:crypto");
const fs = require("node:fs");
const net = require("node:net");
const path = require("node:path");

const root = path.resolve(__dirname, "..");
const windows = process.platform === "win32";
const children = [];
let stopping = false;

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { cwd: root, stdio: "inherit", ...options });
  if (result.error) throw new Error(`Не удалось запустить ${command}: ${result.error.message}`);
  if (result.status !== 0) throw new Error(`${command} завершился с кодом ${result.status ?? "неизвестно"}`);
}

function portFromEnv(name, fallback) {
  const value = process.env[name] || fallback;
  const port = Number(value);
  if (!/^\d+$/.test(String(value)) || !Number.isInteger(port) || port < 1 || port > 65535) {
    throw new Error(`${name} должен содержать номер порта от 1 до 65535`);
  }
  return port;
}

function probePort(port, host) {
  return new Promise((resolve) => {
    const socket = net.createConnection({ port, host });
    socket.setTimeout(1000);
    socket.once("connect", () => { socket.destroy(); resolve(true); });
    socket.once("error", () => { socket.destroy(); resolve(false); });
    socket.once("timeout", () => { socket.destroy(); resolve(false); });
  });
}

async function checkPort(port, label) {
  if (await probePort(port, "127.0.0.1") || await probePort(port, "::1")) {
    throw new Error(`Порт ${port} (${label}) уже занят`);
  }
  // Windows may allow wildcard binds alongside a more specific listener.
  if (windows) return;
  await checkBind(port, label);
}

function checkBind(port, label) {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.once("error", (error) => {
      reject(new Error(`Порт ${port} (${label}) недоступен: ${error.message}`));
    });
    server.listen({ port, host: "0.0.0.0", exclusive: true }, () => server.close(resolve));
  });
}

function jwtSecret() {
  if (process.env.JWT_SECRET) {
    if (Buffer.byteLength(process.env.JWT_SECRET) < 32) throw new Error("JWT_SECRET должен содержать не менее 32 байт");
    return process.env.JWT_SECRET;
  }
  const file = path.join(root, ".dev-jwt-secret");
  try {
    fs.writeFileSync(file, randomBytes(32).toString("hex") + "\n", { encoding: "utf8", mode: 0o600, flag: "wx" });
  } catch (error) {
    if (error.code !== "EEXIST") throw error;
  }
  const secret = fs.readFileSync(file, "utf8").trim();
  if (Buffer.byteLength(secret) < 32) throw new Error("Файл .dev-jwt-secret должен содержать не менее 32 байт");
  return secret;
}

function stopChild(child) {
  if (!child.pid || child.exitCode !== null || child.signalCode !== null) return;
  if (windows) {
    const result = spawnSync("taskkill", ["/PID", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
    if (result.error || result.status !== 0) {
      try { child.kill(); } catch { /* Cleanup is best effort; the process may have already exited. */ }
    }
  } else {
    try { process.kill(-child.pid, "SIGTERM"); } catch { /* Cleanup is best effort; the process may have already exited. */ }
  }
}

function stop(exitCode) {
  if (stopping) return;
  stopping = true;
  if (children.length) console.log("\nОстанавливаем frontend и backend; PostgreSQL остаётся запущенным.");
  for (const child of children) stopChild(child);
  process.exit(exitCode);
}

function start(label, command, args, cwd, env) {
  const child = spawn(command, args, { cwd, env, stdio: "inherit", detached: !windows, windowsHide: true });
  children.push(child);
  child.on("error", (error) => {
    console.error(`Не удалось запустить ${label}: ${error.message}`);
    stop(1);
  });
  child.on("exit", (code, signal) => {
    if (!stopping) {
      console.error(`${label} завершился (${signal || code}); останавливаем остальные приложения.`);
      stop(code || 1);
    }
  });
}

async function main() {
  const frontendPort = portFromEnv("DEV_FRONTEND_PORT", "3000");
  const backendPort = portFromEnv("DEV_BACKEND_PORT", "8080");
  const postgresPort = portFromEnv("POSTGRES_PORT", "55432");
  if (frontendPort === backendPort) throw new Error("Порты frontend и backend должны различаться");
  await checkPort(frontendPort, "frontend");
  await checkPort(backendPort, "backend");

  const secret = jwtSecret();
  console.log("Запускаем PostgreSQL и ожидаем готовности…");
  run("docker", ["compose", "up", "-d", "--wait", "--wait-timeout", "90"]);

  const frontendDir = path.join(root, "frontend");
  const nextExecutable = path.join(frontendDir, "node_modules", ".bin", windows ? "next.cmd" : "next");
  if (!fs.existsSync(nextExecutable)) {
    console.log("Устанавливаем зависимости frontend…");
    if (windows) run("cmd.exe", ["/d", "/s", "/c", "npm.cmd ci"], { cwd: frontendDir });
    else run("npm", ["ci"], { cwd: frontendDir });
  }

  const env = {
    ...process.env,
    DATABASE_URL: process.env.DATABASE_URL || `postgres://apptime:apptime_dev@localhost:${postgresPort}/apptime?sslmode=disable`,
    JWT_SECRET: secret,
    FRONTEND_ORIGIN: process.env.FRONTEND_ORIGIN || `http://localhost:${frontendPort}`,
    SERVER_ADDR: `127.0.0.1:${backendPort}`,
    NEXT_PUBLIC_API_URL: process.env.NEXT_PUBLIC_API_URL || `http://localhost:${backendPort}`,
    PORT: String(frontendPort),
  };
  process.on("SIGINT", () => stop(0));
  process.on("SIGTERM", () => stop(0));
  console.log(`Frontend: http://localhost:${frontendPort}`);
  console.log(`Backend:  http://localhost:${backendPort}`);
  console.log("Для остановки приложений нажмите Ctrl+C.");
  start("Backend", "go", ["run", "./cmd/server"], path.join(root, "backend"), env);
  start("Frontend", process.execPath, [path.join(frontendDir, "node_modules", "next", "dist", "bin", "next"), "dev"], frontendDir, env);
}

main().catch((error) => {
  console.error(`Ошибка запуска: ${error.message}`);
  stop(1);
});
