import assert from "node:assert/strict";
import { test } from "node:test";
import axios from "axios";
import { AuthError, authenticatedClient, createMonitor, deleteMonitor, downloadFile, errorMessage, formatMonitorInterval, getMonitorFavicon, getMonitorHistory, getMonitors, getProfile, login, logout, mergeMonitors, refresh, register, sessionClient, setAccessToken, updateMonitor, updateProfile, uploadAvatar, uploadFile, validMonitorUrl, validateCredentials } from "../src/lib/auth-api.ts";

function mockClients(handler) {
  const previousSession = sessionClient.defaults.adapter;
  const previousAuthenticated = authenticatedClient.defaults.adapter;
  const adapter = async (config) => {
    const { data, status = 200 } = await handler(config);
    const response = { data, status, statusText: "", headers: {}, config };
    if (status >= 400) throw new axios.AxiosError("request failed", "ERR_BAD_REQUEST", config, null, response);
    return response;
  };
  sessionClient.defaults.adapter = adapter;
  authenticatedClient.defaults.adapter = adapter;
  return () => {
    sessionClient.defaults.adapter = previousSession;
    authenticatedClient.defaults.adapter = previousAuthenticated;
    setAccessToken(null);
  };
}

test("URL и объединение точек учитывают байты и повторяющиеся ID", () => {
  const prefix = "https://example.com/";
  assert.equal(validMonitorUrl(prefix + "я".repeat(1014)), true);
  assert.equal(validMonitorUrl(prefix + "я".repeat(1015)), false);
  assert.equal(validMonitorUrl("https:example.com"), false);
  assert.equal(validMonitorUrl("https://user:pass@example.com"), false);
  const item = { id: 1, url: prefix, interval_seconds: 60 };
  assert.deepEqual(mergeMonitors([item], [item]), [item]);
});

test("защищённые запросы используют актуальный токен и не отправляются после очистки", async () => {
  const calls = [];
  const restore = mockClients((config) => {
    calls.push(config);
    return { data: config.url === "/auth/profile" ? { name: "Alice", email: "alice@example.com" } : [] };
  });
  try {
    setAccessToken("first");
    await getProfile();
    setAccessToken("second");
    await getMonitors(42);
    assert.equal(calls[0].headers.get("Authorization"), "Bearer first");
    assert.equal(calls[1].headers.get("Authorization"), "Bearer second");
    assert.equal(calls[1].url, "/monitors/list?before=42");
    assert.equal(calls[1].baseURL, "http://localhost:8080");
    setAccessToken(null);
    await assert.rejects(getProfile(), (error) => error instanceof AuthError && error.status === 401);
    assert.equal(calls.length, 2);
  } finally { restore(); }
});

test("список, создание и произвольные интервалы точек", async () => {
  const restore = mockClients((config) => ({ data: config.url === "/monitors" ? { id: 2, ...JSON.parse(config.data) } : [{ id: 1, url: "https://example.com", interval_seconds: 420 }] }));
  try {
    setAccessToken("jwt");
    assert.equal((await getMonitors())[0].interval_seconds, 420);
    assert.equal((await createMonitor("https://example.com", 60)).interval_seconds, 60);
    for (const [seconds, expected] of [[7, "Интервал: 7 секунд"], [60, "Интервал: 1 минута"], [600, "Интервал: 10 минут"], [7200, "Интервал: 2 часа"], [11, "Интервал: 11 секунд"], [21, "Интервал: 21 секунда"]]) {
      assert.equal(formatMonitorInterval(seconds), expected);
    }
  } finally { restore(); }
});

test("редактирование и удаление используют защищённые запросы", async () => {
  const calls = [];
  const restore = mockClients((config) => {
    calls.push(config);
    return config.url.endsWith("/update") ? { data: { id: 7, ...JSON.parse(config.data) } } : { status: 204 };
  });
  try {
    setAccessToken("jwt");
    assert.deepEqual(await updateMonitor(7, "https://new.example", 420), { id: 7, url: "https://new.example", interval_seconds: 420 });
    await deleteMonitor(7);
    assert.deepEqual(calls.map((call) => call.url), ["/monitors/7/update", "/monitors/7/delete"]);
    assert.ok(calls.every((call) => call.headers.get("Authorization") === "Bearer jwt"));
  } finally { restore(); }
});

test("иконка запрашивается отдельно и отсутствие PNG не мешает списку", async () => {
  const calls = [];
  const png = new Blob(["png"], { type: "image/png" });
  const restore = mockClients((config) => {
    calls.push(config);
    const { url } = JSON.parse(config.data);
    if (url.includes("missing")) return { status: 204 };
    if (url.includes("wrong")) return { data: new Blob(["other"], { type: "text/html" }) };
    return { data: png };
  });
  try {
    setAccessToken("jwt");
    const controller = new AbortController();
    assert.equal(await getMonitorFavicon("https://example.com", controller.signal), png);
    assert.equal(await getMonitorFavicon("https://missing.example", controller.signal), null);
    assert.equal(await getMonitorFavicon("https://wrong.example", controller.signal), null);
    assert.equal(calls[0].url, "/monitors/favicon");
    assert.equal(calls[0].headers.get("Authorization"), "Bearer jwt");
    assert.equal(calls[0].responseType, "blob");
    assert.equal(calls[0].signal, controller.signal);
  } finally { restore(); }
});

test("универсальная загрузка и применение аватара", async () => {
  const calls = [];
  const fileUrl = "/files/1/0123456789abcdef0123456789abcdef";
  const restore = mockClients((config) => {
    calls.push(config);
    if (config.url === "/files") return { data: { url: fileUrl, name: "document.pdf", size: 3 }, status: 201 };
    if (config.url === fileUrl) return { data: new Blob(["abc"]) };
    return { data: { name: "Alice", email: "alice@example.com", avatar_url: "/avatars/0123456789abcdef0123456789abcdef.png" } };
  });
  try {
    setAccessToken("jwt");
    const file = new File(["abc"], "document.pdf", { type: "application/pdf" });
    assert.deepEqual(await uploadFile(file), { url: fileUrl, name: "document.pdf", size: 3 });
    assert.equal(calls[0].data.get("file").name, "document.pdf");
    assert.equal(calls[0].headers.get("Authorization"), "Bearer jwt");
    assert.equal(await (await downloadFile(fileUrl)).text(), "abc");
    assert.equal(calls[1].responseType, "blob");
    await uploadAvatar("Alice", file);
    assert.equal(calls[3].url, "/auth/profile/avatar/from-file");
    assert.deepEqual(JSON.parse(calls[3].data), { name: "Alice", file_url: fileUrl });
    await assert.rejects(downloadFile("https://example.com/steal-token"), (error) => error instanceof AuthError && error.status === 400);
  } finally { restore(); }
});

test("профиль загружается и сохраняется, ошибки сохраняют HTTP-статус", async () => {
  const calls = [];
  const restore = mockClients((config) => {
    calls.push(config);
    if (config.data && JSON.parse(config.data).name === "Bad") return { status: 401 };
    return { data: { name: calls.length === 1 ? "Алиса" : "Новое имя", email: "alice@example.com" } };
  });
  try {
    setAccessToken("jwt");
    assert.equal((await getProfile()).name, "Алиса");
    assert.equal((await updateProfile("Новое имя")).name, "Новое имя");
    assert.equal(calls[1].url, "/auth/profile/update");
    assert.deepEqual(JSON.parse(calls[1].data), { name: "Новое имя" });
    await assert.rejects(updateProfile("Bad"), (error) => error instanceof AuthError && error.status === 401);
  } finally { restore(); }
});

test("проверка полей учитывает длину пароля в байтах", () => {
  assert.deepEqual(validateCredentials("register", { email: "alice@example.com", name: "Алиса", password: "password" }), {});
  assert.deepEqual(validateCredentials("register", { email: "bad", name: " ", password: "123" }), {
    email: "Введите корректный email.", name: "Введите имя длиной до 100 символов.", password: "Пароль должен содержать от 8 до 72 байт.",
  });
  assert.ok(validateCredentials("register", { email: "a@b", name: "Alice", password: "я".repeat(37) }).password);
});

test("авторизация использует cookie без заголовка токена и обрабатывает ошибки", async () => {
  const calls = [];
  const restore = mockClients((config) => {
    calls.push(config);
    if (config.url === "/auth/refresh/logout") return { status: 204 };
    if (config.url === "/auth/login") return { status: 401 };
    if (JSON.parse(config.data).email === "exists@example.com") return { status: 409 };
    return { data: { access_token: "jwt", expires_in: 86400 }, status: 201 };
  });
  try {
    setAccessToken("old-jwt");
    const tokens = await register({ email: "alice@example.com", name: "Alice", password: "password1" });
    assert.equal(tokens.accessToken, "jwt");
    assert.ok(tokens.expiresAt > Date.now() + 86_000_000);
    assert.equal(calls[0].url, "/auth/register");
    assert.equal(calls[0].withCredentials, true);
    assert.equal(calls[0].headers.has("Authorization"), false);
    await assert.rejects(register({ email: "exists@example.com", name: "Alice", password: "password1" }), (error) => errorMessage(error, "register").includes("уже существует"));
    await assert.rejects(login({ email: "alice@example.com", password: "bad" }), (error) => errorMessage(error, "login").includes("Неверный"));
    await logout();
    assert.equal(calls.at(-1).withCredentials, true);
    assert.equal(calls.at(-1).headers.has("Authorization"), false);
  } finally { restore(); }
});

test("восстановление сессии объединяет одновременные запросы и использует Web Locks", async () => {
  const navigatorDescriptor = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  let calls = 0;
  let locks = 0;
  const restore = mockClients(async (config) => {
    calls++;
    assert.equal(config.withCredentials, true);
    await new Promise((resolve) => setTimeout(resolve, 10));
    return { data: { access_token: "rotated-jwt", expires_in: 86400 } };
  });
  try {
    Object.defineProperty(globalThis, "navigator", { configurable: true, value: { locks: { request: async (_name, callback) => { locks++; return callback(); } } } });
    const [first, second] = await Promise.all([refresh(), refresh()]);
    assert.equal(calls, 1);
    assert.equal(locks, 1);
    assert.equal(first.accessToken, "rotated-jwt");
    assert.deepEqual(first, second);
    sessionClient.defaults.adapter = async (config) => { throw new axios.AxiosError("unauthorized", "ERR_BAD_REQUEST", config, null, { config, status: 401, statusText: "", headers: {}, data: null }); };
    assert.equal(await refresh(), null);
    sessionClient.defaults.adapter = async () => { throw new axios.AxiosError("offline", "ERR_NETWORK"); };
    await assert.rejects(refresh(), (error) => error instanceof AuthError && error.status === null);
  } finally {
    restore();
    if (navigatorDescriptor) Object.defineProperty(globalThis, "navigator", navigatorDescriptor);
    else delete globalThis.navigator;
  }
});


test("история проверяет счётчики, периоды и принадлежность ID", async () => {
  const monitor = { id: 1, url: "https://example.com", interval_seconds: 5, version: 1 };
  const now = new Date().toISOString();
  let item = { monitor, total: 0, successful: 0, percentage: null, points: [{ bucket_start: now, total: 0, successful: 0, percentage: null }] };
  const calls = [];
  const restore = mockClients((config) => { calls.push(config); return { data: { period: "24h", from: now, to: now, step_seconds: 300, items: [item] } }; });
  try {
    setAccessToken("jwt");
    const data = await getMonitorHistory([1], "24h");
    assert.equal(data.items[0].percentage, null);
    assert.deepEqual(JSON.parse(calls[0].data), { monitor_ids: [1], period: "24h" });
    item = { ...item, total: 1, successful: 2, percentage: 200 };
    await assert.rejects(getMonitorHistory([1], "24h"), AuthError);
    item = { ...item, total: 1, successful: 1, percentage: 100, monitor: { ...monitor, id: 2 } };
    await assert.rejects(getMonitorHistory([1], "24h"), AuthError);
  } finally { restore(); }
});
