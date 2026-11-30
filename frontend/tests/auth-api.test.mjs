import assert from "node:assert/strict";
import { test } from "node:test";
import { AuthError, downloadFile, errorMessage, formatMonitorInterval, getMonitors, getProfile, login, mergeMonitors, refresh, register, updateProfile, uploadAvatar, uploadFile, validMonitorUrl, validateCredentials } from "../src/lib/auth-api.ts";

test("URL и объединение точек учитывают байты и повторяющиеся ID", () => {
  const prefix = "https://example.com/";
  assert.equal(validMonitorUrl(prefix + "я".repeat(1014)), true);
  assert.equal(validMonitorUrl(prefix + "я".repeat(1015)), false);
  assert.equal(validMonitorUrl("https:example.com"), false);
  assert.equal(validMonitorUrl("https://user:pass@example.com"), false);
  const item = { id: 1, url: prefix, interval_seconds: 60 };
  assert.deepEqual(mergeMonitors([item], [item]), [item]);
});

test("пустой список и произвольные интервалы точек", async () => {
  const previousFetch = globalThis.fetch;
  try {
    globalThis.fetch = async () => Response.json([]);
    assert.deepEqual(await getMonitors("jwt"), []);
    globalThis.fetch = async (url) => { assert.equal(url, "http://localhost:8080/monitors/list?before=42"); return Response.json([]); };
    assert.deepEqual(await getMonitors("jwt", 42), []);
    globalThis.fetch = async () => Response.json([{ id: 1, url: "https://example.com", interval_seconds: 420 }]);
    assert.equal((await getMonitors("jwt"))[0].interval_seconds, 420);
    for (const [seconds, expected] of [[7, "Интервал: 7 секунд"], [60, "Интервал: 1 минута"], [600, "Интервал: 10 минут"], [7200, "Интервал: 2 часа"], [11, "Интервал: 11 секунд"], [21, "Интервал: 21 секунда"]]) {
      assert.equal(formatMonitorInterval(seconds), expected);
    }
  } finally { globalThis.fetch = previousFetch; }
});

test("универсальная загрузка и применение аватара", async () => {
  const previousFetch = globalThis.fetch;
  const calls = [];
  const fileUrl = "/files/1/0123456789abcdef0123456789abcdef";
  try {
    globalThis.fetch = async (url, options) => {
      calls.push({ url, options });
      if (url.endsWith("/files")) return Response.json({ url: fileUrl, name: "document.pdf", size: 3 }, { status: 201 });
      if (url.endsWith(fileUrl)) return new Response("abc");
      return Response.json({ name: "Alice", email: "alice@example.com", avatar_url: "/avatars/0123456789abcdef0123456789abcdef.png" });
    };
    const file = new File(["abc"], "document.pdf", { type: "application/pdf" });
    assert.deepEqual(await uploadFile("jwt", file), { url: fileUrl, name: "document.pdf", size: 3 });
    assert.equal(calls[0].options.body.get("file").name, "document.pdf");
    assert.equal(calls[0].options.headers.Authorization, "Bearer jwt");
    assert.equal(await (await downloadFile("jwt", fileUrl)).text(), "abc");
    assert.equal(calls[1].options.headers.Authorization, "Bearer jwt");
    await uploadAvatar("jwt", "Alice", file);
    assert.equal(calls[3].url, "http://localhost:8080/auth/profile/avatar/from-file");
    assert.deepEqual(JSON.parse(calls[3].options.body), { name: "Alice", file_url: fileUrl });
    await assert.rejects(downloadFile("jwt", "https://example.com/steal-token"), (error) => error instanceof AuthError && error.status === 400);
  } finally { globalThis.fetch = previousFetch; }
});

test("профиль загружается и имя отправляется с токеном", async () => {
  const previousFetch = globalThis.fetch;
  try {
    const calls = [];
    globalThis.fetch = async (url, options) => {
      calls.push({ url, options });
      return new Response(JSON.stringify({ name: calls.length === 1 ? "Алиса" : "Новое имя", email: "alice@example.com" }), { status: 200 });
    };
    assert.equal((await getProfile("jwt")).name, "Алиса");
    assert.equal((await updateProfile("jwt", "Новое имя")).name, "Новое имя");
    assert.equal(calls[1].url, "http://localhost:8080/auth/profile/update");
    assert.equal(calls[1].options.headers.Authorization, "Bearer jwt");
    assert.deepEqual(JSON.parse(calls[1].options.body), { name: "Новое имя" });
    globalThis.fetch = async () => new Response("", { status: 401 });
    await assert.rejects(updateProfile("invalid", "Name"), (error) => error instanceof AuthError && error.status === 401);
  } finally { globalThis.fetch = previousFetch; }
});

test("проверка полей учитывает длину пароля в байтах", () => {
  assert.deepEqual(validateCredentials("register", { email: "alice@example.com", name: "Алиса", password: "password" }), {});
  assert.deepEqual(validateCredentials("register", { email: "bad", name: " ", password: "123" }), {
    email: "Введите корректный email.", name: "Введите имя длиной до 100 символов.", password: "Пароль должен содержать от 8 до 72 байт.",
  });
  assert.ok(validateCredentials("register", { email: "a@b", name: "Alice", password: "я".repeat(37) }).password);
  assert.equal(validateCredentials("login", { email: "a@b", name: "", password: "password" }).name, undefined);
});

test("регистрация и вход передают данные и cookie, а ошибки понятны пользователю", async () => {
  const previousFetch = globalThis.fetch;
  const calls = [];
  try {
    globalThis.fetch = async (url, options) => {
      calls.push({ url, options });
      return new Response(JSON.stringify({ access_token: "jwt", expires_in: 86400 }), { status: 200 });
    };
    const tokens = await register({ email: "alice@example.com", name: "Alice", password: "password1" });
    assert.equal(tokens.accessToken, "jwt");
    assert.ok(tokens.expiresAt > Date.now() + 86_000_000);
    assert.equal(calls[0].url, "http://localhost:8080/auth/register");
    assert.equal(calls[0].options.credentials, "include");
    assert.equal(JSON.parse(calls[0].options.body).name, "Alice");
    await login({ email: "alice@example.com", password: "password1" });
    assert.equal(calls[1].url, "http://localhost:8080/auth/login");
    globalThis.fetch = async () => new Response("", { status: 409 });
    await assert.rejects(register({ email: "alice@example.com", name: "Alice", password: "password1" }), (error) => errorMessage(error, "register").includes("уже существует"));
    globalThis.fetch = async () => new Response("", { status: 401 });
    await assert.rejects(login({ email: "alice@example.com", password: "bad" }), (error) => errorMessage(error, "login").includes("Неверный"));
    globalThis.fetch = async () => { throw new TypeError("offline"); };
    await assert.rejects(login({ email: "alice@example.com", password: "password1" }), (error) => error instanceof AuthError && error.status === null);
  } finally { globalThis.fetch = previousFetch; }
});

test("восстановление сессии объединяет одновременные запросы и использует Web Locks", async () => {
  const previousFetch = globalThis.fetch;
  const navigatorDescriptor = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  let calls = 0;
  let locks = 0;
  try {
    Object.defineProperty(globalThis, "navigator", { configurable: true, value: { locks: { request: async (_name, callback) => { locks++; return callback(); } } } });
    globalThis.fetch = async (_url, options) => {
      calls++;
      assert.equal(options.credentials, "include");
      await new Promise((resolve) => setTimeout(resolve, 10));
      return new Response(JSON.stringify({ access_token: "rotated-jwt", expires_in: 86400 }), { status: 200 });
    };
    const [first, second] = await Promise.all([refresh(), refresh()]);
    assert.equal(calls, 1);
    assert.equal(locks, 1);
    assert.equal(first.accessToken, "rotated-jwt");
    assert.deepEqual(first, second);
    globalThis.fetch = async () => new Response("", { status: 401 });
    assert.equal(await refresh(), null);
    globalThis.fetch = async () => new Response("invalid", { status: 200 });
    await assert.rejects(refresh(), (error) => error instanceof AuthError && error.status === 500);
  } finally {
    globalThis.fetch = previousFetch;
    if (navigatorDescriptor) Object.defineProperty(globalThis, "navigator", navigatorDescriptor);
    else delete globalThis.navigator;
  }
});
