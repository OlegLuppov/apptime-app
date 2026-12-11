import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { unlinkSync } from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { chromium } from "playwright-core";

const frontendUrl = process.env.TEST_FRONTEND_URL || "http://localhost:3000";
const browserPath = process.env.BROWSER_EXECUTABLE_PATH || "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const origin = new URL(frontendUrl).origin;
const liveApiUrl = process.env.TEST_API_URL || "http://localhost:8080";

for (const action of ["edit", "delete"]) {
  test(`поздний список не отменяет ${action === "edit" ? "редактирование" : "удаление"}`, async () => {
    const browser = await chromium.launch({ executablePath: browserPath, headless: true });
    const context = await browser.newContext();
    const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
    let releaseList, releaseDelete;
    const listGate = new Promise((resolve) => { releaseList = resolve; });
    const deleteGate = new Promise((resolve) => { releaseDelete = resolve; });
    let failUpdate = true;
    let failDelete = true;
    try {
      await context.route("http://localhost:8080/auth/**", async (route) => {
        if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
        if (route.request().url().endsWith("/profile")) return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
        return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
      });
      await context.route("http://localhost:8080/monitors**", async (route) => {
        if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
        const pathname = new URL(route.request().url()).pathname;
        if (pathname === "/monitors/list") {
          await listGate;
          return route.fulfill({ status: 200, headers: cors, json: [{ id: 1, url: "https://old.example", interval_seconds: 60 }] });
        }
        if (pathname === "/monitors/1/delete") {
          if (failDelete) { failDelete = false; return route.fulfill({ status: 500, headers: cors }); }
          await deleteGate;
          return route.fulfill({ status: 204, headers: cors });
        }
        if (pathname === "/monitors/1/update") {
          if (failUpdate) { failUpdate = false; return route.fulfill({ status: 500, headers: cors }); }
          return route.fulfill({ status: 200, headers: cors, json: { id: 1, ...route.request().postDataJSON() } });
        }
        return route.fulfill({ status: 201, headers: cors, json: { id: 1, ...route.request().postDataJSON() } });
      });
      const page = await context.newPage();
      if (action === "delete") await page.setViewportSize({ width: 375, height: 812 });
      await page.goto(frontendUrl);
      await page.getByText("Загружаем сайты…").waitFor();
      await page.getByRole("button", { name: /Добавить сайт/ }).click();
      await page.getByLabel("URL сайта").fill("https://old.example");
      await page.getByRole("button", { name: "Создать", exact: true }).click();
      await page.getByText("https://old.example", { exact: true }).waitFor();
      if (action === "edit") {
        await page.getByRole("button", { name: "Редактировать https://old.example" }).click();
        assert.equal(await page.getByLabel("URL сайта").inputValue(), "https://old.example");
        assert.equal(await page.getByLabel("Частота опроса").inputValue(), "1");
        await page.getByLabel("URL сайта").fill("https://new.example");
        await page.getByLabel("Частота опроса").fill("7");
        await page.getByRole("button", { name: "Сохранить", exact: true }).click();
        await page.locator(".monitor-form").getByRole("alert").waitFor();
        await page.getByRole("button", { name: "Сохранить", exact: true }).click();
        await page.getByText("https://new.example", { exact: true }).waitFor();
      } else {
        const deleteButton = page.getByRole("button", { name: "Удалить https://old.example" });
        await deleteButton.click();
        const dialog = page.getByRole("dialog", { name: "Удалить сайт?" });
        await dialog.getByText("https://old.example", { exact: false }).waitFor();
        for (const size of [{ width: 375, height: 812 }, { width: 1280, height: 900 }, { width: 1280, height: 500 }]) {
          await page.setViewportSize(size);
          const bounds = await dialog.boundingBox();
          assert.ok(bounds);
          assert.ok(Math.abs(bounds.x + bounds.width / 2 - size.width / 2) < 2, `dialog is not horizontally centered: ${JSON.stringify(bounds)}`);
          assert.ok(Math.abs(bounds.y + bounds.height / 2 - size.height / 2) < 2, `dialog is not vertically centered: ${JSON.stringify(bounds)}`);
        }
        await page.setViewportSize({ width: 375, height: 812 });
        assert.equal(await dialog.getByRole("button", { name: "Отмена" }).evaluate((element) => element === document.activeElement), true);
        await page.keyboard.press("Escape");
        await dialog.waitFor({ state: "hidden" });
        assert.equal(await deleteButton.evaluate((element) => element === document.activeElement), true);
        await deleteButton.click();
        await dialog.getByRole("button", { name: "Отмена" }).click();
        await deleteButton.click();
        const dialogBounds = await dialog.boundingBox();
        assert.ok(dialogBounds);
        await page.mouse.click(dialogBounds.x + 15, dialogBounds.y + 15);
        assert.equal(await dialog.isVisible(), true);
        await page.mouse.click(5, 5);
        await dialog.waitFor({ state: "hidden" });
        assert.equal(await deleteButton.evaluate((element) => element === document.activeElement), true);
        await deleteButton.click();
        await dialog.getByRole("button", { name: "Удалить сайт" }).click();
        await dialog.getByRole("alert").waitFor();
        await dialog.getByRole("button", { name: "Удалить сайт" }).click();
        await dialog.getByRole("button", { name: "Удаляем…" }).waitFor();
        assert.equal(await dialog.getByRole("button", { name: "Отмена" }).isDisabled(), true);
        await page.keyboard.press("Escape");
        assert.equal(await dialog.isVisible(), true);
        await page.mouse.click(5, 5);
        assert.equal(await dialog.isVisible(), true);
        releaseDelete();
        await page.getByText("Пока нет добавленных сайтов.").waitFor();
      }
      const listResponse = page.waitForResponse((response) => response.url().endsWith("/monitors/list") && response.status() === 200);
      releaseList();
      await listResponse;
      await page.getByText("https://old.example", { exact: true }).waitFor({ state: "hidden" });
      if (action === "edit") await page.getByText("https://new.example", { exact: true }).waitFor();
      else await page.getByText("Пока нет добавленных сайтов.").waitFor();
    } finally { releaseList(); releaseDelete(); await context.close(); await browser.close(); }
  });
}

test("форма доступна при ошибке загрузки списка", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  try {
    await context.route("http://localhost:8080/auth/**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/profile")) return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
    });
    await context.route("http://localhost:8080/monitors**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/list")) return route.fulfill({ status: 500, headers: cors });
      return route.fulfill({ status: 201, headers: cors, json: { id: 1, ...route.request().postDataJSON() } });
    });
    const page = await context.newPage();
    await page.goto(frontendUrl);
    await page.getByRole("alert").getByText("Не удалось загрузить сайты.").waitFor();
    await page.getByRole("button", { name: /Добавить сайт/ }).click();
    await page.getByLabel("URL сайта").fill("https://example.com");
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByText("https://example.com", { exact: true }).waitFor();
    await page.getByRole("alert").getByText("Не удалось загрузить сайты.").waitFor();
  } finally { await context.close(); await browser.close(); }
});

test("поздний ответ списка не скрывает созданную точку", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  let releaseList;
  const listGate = new Promise((resolve) => { releaseList = resolve; });
  try {
    await context.route("http://localhost:8080/auth/**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/profile")) return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
    });
    await context.route("http://localhost:8080/monitors**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/list")) {
        await listGate;
        return route.fulfill({ status: 200, headers: cors, json: [{ id: 2, url: "https://old.example", interval_seconds: 60 }] });
      }
      return route.fulfill({ status: 201, headers: cors, json: { id: 1, ...route.request().postDataJSON() } });
    });
    const page = await context.newPage();
    await page.goto(frontendUrl);
    await page.getByText("Загружаем сайты…").waitFor();
    await page.getByRole("button", { name: /Добавить сайт/ }).click();
    await page.getByLabel("URL сайта").fill("https://new.example");
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByText("https://new.example", { exact: true }).waitFor();
    releaseList();
    await page.getByText("https://old.example", { exact: true }).waitFor();
    assert.equal(await page.getByText("https://new.example", { exact: true }).count(), 1);
  } finally { releaseList(); await context.close(); await browser.close(); }
});

test("поздний ответ создания не дублирует точку из списка", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  let releaseList, releaseCreate;
  const listGate = new Promise((resolve) => { releaseList = resolve; });
  const createGate = new Promise((resolve) => { releaseCreate = resolve; });
  const item = { id: 1, url: "https://new.example", interval_seconds: 60 };
  try {
    await context.route("http://localhost:8080/auth/**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/profile")) return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
    });
    await context.route("http://localhost:8080/monitors**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/list")) { await listGate; return route.fulfill({ status: 200, headers: cors, json: [item] }); }
      releaseList();
      await createGate;
      return route.fulfill({ status: 201, headers: cors, json: item });
    });
    const page = await context.newPage();
    await page.goto(frontendUrl);
    await page.getByRole("button", { name: /Добавить сайт/ }).click();
    await page.getByLabel("URL сайта").fill(item.url);
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByText(item.url, { exact: true }).waitFor();
    releaseCreate();
    await page.getByRole("heading", { name: "Добавить сайт" }).waitFor({ state: "hidden" });
    assert.equal(await page.getByText(item.url, { exact: true }).count(), 1);
  } finally { releaseList(); releaseCreate(); await context.close(); await browser.close(); }
});

test("список загружает следующую страницу по курсору", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  try {
    await context.route("http://localhost:8080/auth/**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/profile")) return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
    });
    await context.route("http://localhost:8080/monitors**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      const before = new URL(route.request().url()).searchParams.get("before");
      const items = before === null ? Array.from({ length: 25 }, (_, i) => ({ id: 30 - i, url: `https://${30 - i}.example`, interval_seconds: 60 })) : [{ id: 5, url: "https://5.example", interval_seconds: 60 }];
      if (before !== null) assert.equal(before, "6");
      return route.fulfill({ status: 200, headers: cors, json: items });
    });
    const page = await context.newPage();
    await page.goto(frontendUrl);
    await page.getByRole("button", { name: "Показать ещё" }).click();
    await page.getByText("https://5.example", { exact: true }).waitFor();
    assert.equal(await page.locator(".monitor-list li").count(), 26);
    assert.equal(await page.getByRole("button", { name: "Показать ещё" }).count(), 0);
  } finally { await context.close(); await browser.close(); }
});

test("создание точки и сохранение после обновления страницы", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  let monitors = [];
  let failCreate = true;
  try {
    await context.route("http://localhost:8080/auth/**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/profile")) return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
    });
    await context.route("http://localhost:8080/monitors**", async (route) => {
      const request = route.request();
      if (request.method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      assert.equal(request.headers().authorization, "Bearer jwt");
      if (request.url().endsWith("/list")) return route.fulfill({ status: 200, headers: cors, json: monitors });
      if (failCreate) return route.fulfill({ status: 500, headers: cors });
      const body = request.postDataJSON();
      assert.deepEqual(body, { url: "https://example.com", interval_seconds: 5 });
      const item = { id: 1, ...body };
      monitors = [item];
      return route.fulfill({ status: 201, headers: cors, json: item });
    });
    const page = await context.newPage();
    await page.goto(frontendUrl);
    await page.getByText("Пока нет добавленных сайтов.").waitFor();
    assert.equal(await page.getByText("Не удалось загрузить сайты.").count(), 0);
    await page.getByRole("button", { name: /Добавить сайт/ }).click();
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByRole("alert").getByText(/Введите корректный URL/).waitFor();
    await page.getByLabel("URL сайта").fill("https://example.com");
    await page.getByLabel("Частота опроса").fill("5");
    await page.getByLabel("Единица времени").selectOption("1");
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByRole("alert").getByText("Что-то пошло не так. Попробуйте ещё раз.").waitFor();
    failCreate = false;
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByText("https://example.com", { exact: true }).waitFor();
    await page.getByText("Интервал: 5 секунд", { exact: true }).waitFor();
    if (process.env.TEST_MONITOR_SCREENSHOT) await page.screenshot({ path: process.env.TEST_MONITOR_SCREENSHOT, fullPage: true });
    await page.reload();
    await page.getByText("https://example.com", { exact: true }).waitFor();
  } finally { await context.close(); await browser.close(); }
});

test("произвольный интервал в секундах, минутах и часах", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  const monitors = [];
  try {
    await context.route("http://localhost:8080/auth/**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/profile")) return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
    });
    await context.route("http://localhost:8080/monitors**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (route.request().url().endsWith("/list")) return route.fulfill({ status: 200, headers: cors, json: monitors });
      const item = { id: monitors.length + 1, ...route.request().postDataJSON() };
      monitors.push(item);
      return route.fulfill({ status: 201, headers: cors, json: item });
    });
    const page = await context.newPage();
    await page.goto(frontendUrl);
    await page.getByText("Пока нет добавленных сайтов.").waitFor();
    for (const [value, unit, seconds, label] of [["7", "1", 7, "7 секунд"], ["10", "60", 600, "10 минут"], ["2", "3600", 7200, "2 часа"]]) {
      await page.getByRole("button", { name: /Добавить сайт/ }).click();
      await page.getByLabel("URL сайта").fill(`https://example${seconds}.com`);
      await page.getByLabel("Частота опроса").fill("0");
      await page.getByRole("button", { name: "Создать", exact: true }).click();
      await page.getByRole("alert").getByText(/Введите целый интервал/).waitFor();
      await page.getByLabel("Частота опроса").fill(value);
      await page.getByLabel("Единица времени").selectOption(unit);
      await page.getByRole("button", { name: "Создать", exact: true }).click();
      await page.getByText(`Интервал: ${label}`, { exact: true }).waitFor();
      assert.equal(monitors.at(-1).interval_seconds, seconds);
    }
    await page.reload();
    await page.getByText("Интервал: 2 часа", { exact: true }).waitFor();
  } finally { await context.close(); await browser.close(); }
});

test("формы и восстановление сессии в двух вкладках", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  let activeRefresh = 0;
  let maximumRefresh = 0;
  let refreshCount = 0;
  let validCookie = "";
  let profileName = "Алиса";
  let profileAvatar = "";
  let avatarUploads = 0;
  let failProfileSave = false;
  const cors = {
    "access-control-allow-origin": origin,
    "access-control-allow-credentials": "true",
    "access-control-allow-methods": "POST",
    "access-control-allow-headers": "Content-Type, Authorization",
  };

  try {
    await context.route("http://localhost:8080/files", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      assert.match(route.request().headers()["content-type"], /multipart\/form-data/);
      avatarUploads++;
      return route.fulfill({ status: 201, headers: cors, json: { url: "/files/1/0123456789abcdef0123456789abcdef", name: "avatar.png", size: 1 } });
    });
    await context.route("http://localhost:8080/auth/**", async (route) => {
      const request = route.request();
      if (request.method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      const path = new URL(request.url()).pathname;
      if (path === "/auth/profile") return route.fulfill({ status: 200, headers: cors, json: { name: profileName, email: "alice@example.com", avatar_url: profileAvatar } });
      if (path === "/auth/profile/avatar/from-file") {
        assert.equal(request.postDataJSON().file_url, "/files/1/0123456789abcdef0123456789abcdef");
        profileAvatar = "/avatars/0123456789abcdef0123456789abcdef.png";
        return route.fulfill({ status: 200, headers: cors, json: { name: profileName, email: "alice@example.com", avatar_url: profileAvatar } });
      }
      if (path === "/auth/profile/update") {
        if (failProfileSave) return route.fulfill({ status: 500, headers: cors });
        profileName = request.postDataJSON().name;
        return route.fulfill({ status: 200, headers: cors, json: { name: profileName, email: "alice@example.com", avatar_url: profileAvatar } });
      }
      if (path === "/auth/refresh/logout") {
        validCookie = "";
        return route.fulfill({ status: 204, headers: { ...cors, "set-cookie": "refresh_token=; Max-Age=0; HttpOnly; Secure; SameSite=None; Path=/auth/refresh" } });
      }
      if (path === "/auth/login") return route.fulfill({ status: 401, headers: cors, json: { error: "invalid credentials" } });
      if (path === "/auth/register") {
        const body = request.postDataJSON();
        if (body.email === "exists@example.com") return route.fulfill({ status: 409, headers: cors, json: { error: "duplicate" } });
        assert.equal(body.name, "Алиса");
        validCookie = "refresh-1";
        return route.fulfill({ status: 201, headers: { ...cors, "set-cookie": `refresh_token=${validCookie}; HttpOnly; Secure; SameSite=None; Path=/auth/refresh` }, json: { access_token: "jwt", expires_in: 86400 } });
      }
      activeRefresh++;
      maximumRefresh = Math.max(maximumRefresh, activeRefresh);
      const cookie = (await request.allHeaders()).cookie || "";
      await new Promise((resolve) => setTimeout(resolve, 80));
      activeRefresh--;
      if (!validCookie || !cookie.includes(`refresh_token=${validCookie}`)) return route.fulfill({ status: 401, headers: cors, json: { error: "unauthorized" } });
      refreshCount++;
      validCookie = `refresh-${refreshCount + 1}`;
      return route.fulfill({ status: 200, headers: { ...cors, "set-cookie": `refresh_token=${validCookie}; HttpOnly; Secure; SameSite=None; Path=/auth/refresh` }, json: { access_token: "jwt-rotated", expires_in: 86400 } });
    });

    const page = await context.newPage();
    await page.goto(`${frontendUrl}/login`);
    await page.getByRole("button", { name: "Войти", exact: true }).click();
    await page.getByText("Введите корректный email.").waitFor();
    await page.getByLabel("Email").fill("alice@example.com");
    await page.getByLabel("Пароль", { exact: true }).fill("wrongpass");
    await page.getByRole("button", { name: "Войти", exact: true }).click();
    await page.getByRole("alert").getByText("Неверный email или пароль.").waitFor();
    await page.getByRole("link", { name: /Создать аккаунт/ }).click();
    await page.getByLabel("Имя").fill("Алиса");
    await page.getByLabel("Email").fill("exists@example.com");
    await page.getByLabel("Пароль", { exact: true }).fill("password1");
    await page.getByRole("button", { name: "Создать аккаунт", exact: true }).click();
    await page.getByRole("alert").getByText("Аккаунт с таким email уже существует.").waitFor();
    await page.getByLabel("Email").fill("alice@example.com");
    await page.getByRole("button", { name: "Создать аккаунт", exact: true }).click();
    await page.getByRole("button", { name: "Меню профиля" }).waitFor();
    const cookie = (await context.cookies()).find((entry) => entry.name === "refresh_token");
    assert.equal(cookie?.httpOnly, true);
    assert.equal(cookie?.secure, true);

    const second = await context.newPage();
    await Promise.all([page.reload(), second.goto(frontendUrl)]);
    await Promise.all([page.getByRole("button", { name: "Меню профиля" }).waitFor(), second.getByRole("button", { name: "Меню профиля" }).waitFor()]);
    assert.equal(maximumRefresh, 1);
    assert.equal(refreshCount, 2);
    const menuBox = await page.getByRole("button", { name: "Меню профиля" }).boundingBox();
    const logoutBox = await page.getByRole("button", { name: "Выйти из аккаунта" }).boundingBox();
    assert.ok(menuBox && logoutBox && logoutBox.x >= menuBox.x + menuBox.width);
    const logoutStyle = await page.getByRole("button", { name: "Выйти из аккаунта" }).evaluate((button) => {
      const style = getComputedStyle(button);
      return { color: style.color, borderWidth: style.borderTopWidth, background: style.backgroundColor };
    });
    assert.deepEqual(logoutStyle, { color: "rgb(168, 73, 60)", borderWidth: "0px", background: "rgba(0, 0, 0, 0)" });
    await page.getByRole("button", { name: "Меню профиля" }).click();
    await page.getByText("alice@example.com", { exact: true }).waitFor();
    await page.getByText("alice@example.com", { exact: true }).click();
    assert.equal(await page.locator(".profile-menu").evaluate((menu) => menu.open), true);
    await page.locator(".dashboard-main").click({ position: { x: 20, y: 20 } });
    assert.equal(await page.locator(".profile-menu").evaluate((menu) => menu.open), false);
    await page.getByRole("button", { name: "Меню профиля" }).click();
    await page.getByText("alice@example.com", { exact: true }).waitFor();
    await page.getByRole("link", { name: /Просмотр и редактирование/ }).click();
    await page.waitForURL("**/profile");
    assert.equal(await page.getByLabel("Email").inputValue(), "alice@example.com");
    assert.equal(await page.getByLabel("Email").getAttribute("readonly"), "");
    assert.deepEqual(await page.locator(".profile-page form input").evaluateAll((inputs) => inputs.map((input) => input.id)), ["profile-avatar", "profile-email", "profile-name"]);
    await page.getByLabel("Имя").fill(" ");
    await page.getByRole("button", { name: /Сохранить изменения/ }).click();
    await page.getByText("Введите имя длиной до 100 символов.").waitFor();
    await page.getByLabel("Имя").fill("Новое имя");
    failProfileSave = true;
    await page.getByRole("button", { name: /Сохранить изменения/ }).click();
    await page.getByRole("alert").getByText("Что-то пошло не так. Попробуйте ещё раз.").waitFor();
    failProfileSave = false;
    await page.getByRole("button", { name: /Сохранить изменения/ }).click();
    await page.getByText("Изменения сохранены.").waitFor();
    await page.getByLabel("Загрузить аватар").setInputFiles({ name: "avatar.png", mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aQAAAABJRU5ErkJggg==", "base64") });
    assert.equal(avatarUploads, 0);
    assert.match(await page.locator(".profile-avatar-large img").getAttribute("src"), /^blob:/);
    await page.getByRole("button", { name: /Сохранить изменения/ }).click();
    await page.getByText("Изменения сохранены.").waitFor();
    assert.equal(avatarUploads, 1);
    assert.match(await page.locator(".profile-avatar-large img").getAttribute("src"), /\/avatars\//);
    await page.reload();
    await page.getByLabel("Имя").waitFor();
    assert.equal(await page.getByLabel("Имя").inputValue(), "Новое имя");
    await page.getByRole("link", { name: /На главную/ }).click();
    await page.getByRole("button", { name: "Меню профиля" }).click();
    await page.getByText("Новое имя", { exact: true }).first().waitFor();
    assert.match(await page.locator(".profile-menu .profile-avatar img").getAttribute("src"), /\/avatars\//);
    await page.getByRole("button", { name: /Выйти из аккаунта/ }).click();
    await page.waitForURL("**/login");
    await page.getByRole("button", { name: "Войти", exact: true }).waitFor();
    await second.getByRole("link", { name: /Войти/ }).waitFor();
    assert.equal((await context.cookies()).some((entry) => entry.name === "refresh_token"), false);
    await page.reload();
    await page.getByRole("button", { name: "Войти", exact: true }).waitFor();
  } finally {
    await context.close();
    await browser.close();
  }
});

test("форма регистрации на узком экране", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  try {
    const context = await browser.newContext({ viewport: { width: 390, height: 844 } });
    await context.route("http://localhost:8080/auth/refresh", (route) => route.fulfill({
      status: 401,
      headers: { "access-control-allow-origin": origin, "access-control-allow-credentials": "true" },
    }));
    const page = await context.newPage();
    await page.goto(`${frontendUrl}/register`);
    await page.getByLabel("Имя").waitFor();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
    if (process.env.TEST_MOBILE_SCREENSHOT) await page.screenshot({ path: process.env.TEST_MOBILE_SCREENSHOT, fullPage: true });
    await context.close();
  } finally { await browser.close(); }
});

test("выход на узком экране сообщает об ошибке", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext({ viewport: { width: 390, height: 844 } });
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  try {
    await context.route("http://localhost:8080/auth/**", async (route) => {
      const request = route.request();
      if (request.method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      const path = new URL(request.url()).pathname;
      if (path === "/auth/profile") return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      if (path === "/auth/refresh/logout") return route.fulfill({ status: 500, headers: cors });
      return route.fulfill({ status: 200, headers: cors, json: { access_token: "jwt", expires_in: 86400 } });
    });
    const page = await context.newPage();
    await page.goto(frontendUrl);
    await page.getByRole("button", { name: "Меню профиля" }).click();
    await page.getByText("alice@example.com", { exact: true }).waitFor();
    await page.getByRole("button", { name: "Меню профиля" }).click();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
    await page.getByRole("button", { name: /Выйти из аккаунта/ }).click();
    await page.getByRole("alert").getByText("Что-то пошло не так. Попробуйте ещё раз.").waitFor();
    assert.equal(new URL(page.url()).pathname, "/");
  } finally { await context.close(); await browser.close(); }
});

for (const scenario of [
  { name: "вход", path: "/login", valid: true },
  { name: "регистрация", path: "/register", valid: true },
  { name: "отозванная сессия", path: "/login", valid: false },
]) {
  test(`${scenario.name}: выход в другой вкладке во время авторизации`, { timeout: 30000 }, async () => {
    const browser = await chromium.launch({ executablePath: browserPath, headless: true });
    const context = await browser.newContext();
    const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
    let releaseLogout, releaseLogin, notifyLogoutStarted;
    const logoutGate = new Promise((resolve) => { releaseLogout = resolve; });
    const loginGate = new Promise((resolve) => { releaseLogin = resolve; });
    const logoutStarted = new Promise((resolve) => { notifyLogoutStarted = resolve; });
    let authorizations = [];
    try {
      await context.route("http://localhost:8080/monitors**", (route) => route.fulfill({ status: route.request().method() === "OPTIONS" ? 204 : 200, headers: cors, ...(route.request().method() === "OPTIONS" ? {} : { json: [] }) }));
      await context.route("http://localhost:8080/auth/**", async (route) => {
        const request = route.request();
        if (request.method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
        const path = new URL(request.url()).pathname;
        if (path === "/auth/profile") {
          authorizations.push(request.headers().authorization);
          return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
        }
        if (path === "/auth/refresh/logout") {
          notifyLogoutStarted();
          await logoutGate;
          return route.fulfill({ status: 204, headers: { ...cors, "set-cookie": "refresh_token=; Max-Age=0; HttpOnly; Secure; SameSite=None; Path=/auth/refresh" } });
        }
        if (path === "/auth/login" || path === "/auth/register") {
          const email = request.postDataJSON().email;
          if (email === "second@example.com") await loginGate;
          return route.fulfill({ status: 200, headers: { ...cors, "set-cookie": `refresh_token=${email === "second@example.com" ? "second" : "first"}; HttpOnly; Secure; SameSite=None; Path=/auth/refresh` }, json: { access_token: email === "second@example.com" ? "second-jwt" : "first-jwt", expires_in: 86400 } });
        }
        const cookie = (await request.allHeaders()).cookie || "";
        if (!cookie.includes("refresh_token=second") || !scenario.valid) return route.fulfill({ status: 401, headers: cors });
        return route.fulfill({ status: 200, headers: { ...cors, "set-cookie": "refresh_token=rotated; HttpOnly; Secure; SameSite=None; Path=/auth/refresh" }, json: { access_token: "rotated-jwt", expires_in: 86400 } });
      });
      const first = await context.newPage();
      const second = await context.newPage();
      await Promise.all([first.goto(`${frontendUrl}/login`), second.goto(`${frontendUrl}${scenario.path}`)]);
      await first.getByLabel("Email").fill("first@example.com");
      await first.getByLabel("Пароль", { exact: true }).fill("password1");
      await first.getByRole("button", { name: "Войти", exact: true }).click();
      await first.getByRole("button", { name: "Меню профиля" }).waitFor();
      await second.getByLabel("Email").fill("second@example.com");
      await second.getByLabel("Пароль", { exact: true }).fill("password1");
      if (scenario.path === "/register") await second.getByLabel("Имя").fill("Алиса");
      await second.evaluate(() => {
        window.__logoutSeen = new Promise((resolve) => {
          const channel = new BroadcastChannel("apptime-auth");
          channel.onmessage = (event) => { if (event.data === "logout") { channel.close(); resolve(); } };
        });
      });
      await first.getByRole("button", { name: /Выйти из аккаунта/ }).click();
      await logoutStarted;
      await second.getByRole("button", { name: scenario.path === "/register" ? "Создать аккаунт" : "Войти", exact: true }).click();
      releaseLogout();
      await second.evaluate(() => window.__logoutSeen);
      releaseLogin();
      if (scenario.valid) {
        await second.getByRole("button", { name: "Меню профиля" }).waitFor();
        await second.getByRole("button", { name: "Меню профиля" }).click();
        await second.getByText("alice@example.com", { exact: true }).waitFor();
        assert.equal(authorizations.at(-1), "Bearer rotated-jwt");
        assert.equal((await context.cookies()).find((entry) => entry.name === "refresh_token")?.value, "rotated");
      } else {
        await second.getByRole("alert").getByText("Сессия изменилась в другой вкладке. Попробуйте ещё раз.").waitFor();
        assert.equal(new URL(second.url()).pathname, scenario.path);
      }
    } finally { releaseLogout(); releaseLogin(); await context.close(); await browser.close(); }
  });
}

test("JWT обновляется до истечения срока", async () => {
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  const context = await browser.newContext();
  let loggedIn = false;
  let refreshes = 0;
  let monitorAuthorization = "";
  const cors = { "access-control-allow-origin": origin, "access-control-allow-credentials": "true", "access-control-allow-methods": "POST", "access-control-allow-headers": "Content-Type, Authorization" };
  try {
    await context.route("http://localhost:8080/monitors**", async (route) => {
      if (route.request().method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (new URL(route.request().url()).pathname.endsWith("/list")) return route.fulfill({ status: 200, headers: cors, json: [] });
      monitorAuthorization = route.request().headers().authorization || "";
      return route.fulfill({ status: 201, headers: cors, json: { id: 1, ...route.request().postDataJSON() } });
    });
    await context.route("http://localhost:8080/auth/**", async (route) => {
      const request = route.request();
      if (request.method() === "OPTIONS") return route.fulfill({ status: 204, headers: cors });
      if (new URL(request.url()).pathname === "/auth/profile") return route.fulfill({ status: 200, headers: cors, json: { name: "Алиса", email: "alice@example.com" } });
      if (new URL(request.url()).pathname === "/auth/login") {
        loggedIn = true;
        return route.fulfill({ status: 200, headers: { ...cors, "set-cookie": "refresh_token=initial; HttpOnly; Secure; SameSite=None; Path=/auth/refresh" }, json: { access_token: "jwt", expires_in: 61 } });
      }
      if (!loggedIn) return route.fulfill({ status: 401, headers: cors });
      refreshes++;
      return route.fulfill({ status: 200, headers: { ...cors, "set-cookie": "refresh_token=rotated; HttpOnly; Secure; SameSite=None; Path=/auth/refresh" }, json: { access_token: "new-jwt", expires_in: 86400 } });
    });
    const page = await context.newPage();
    await page.goto(`${frontendUrl}/login`);
    await page.getByLabel("Email").fill("alice@example.com");
    await page.getByLabel("Пароль", { exact: true }).fill("password1");
    const renewal = page.waitForResponse((response) => response.url().endsWith("/auth/refresh") && response.status() === 200);
    await page.getByRole("button", { name: "Войти", exact: true }).click();
    await renewal;
    assert.equal(refreshes, 1);
    await page.getByRole("button", { name: "Меню профиля" }).waitFor();
    await page.getByRole("button", { name: /Добавить сайт/ }).click();
    await page.getByLabel("URL сайта").fill("https://example.com");
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByText("https://example.com", { exact: true }).waitFor();
    assert.equal(monitorAuthorization, "Bearer new-jwt");
  } finally { await context.close(); await browser.close(); }
});

test("регистрация и вход через реальный backend", { skip: process.env.TEST_LIVE !== "1" }, async () => {
  const email = `frontend-e2e-${randomUUID()}@example.invalid`;
  const password = "browser-test-password";
  const browser = await chromium.launch({ executablePath: browserPath, headless: true });
  let created = false;
  let avatarFile = "";
  let uploadedFile = "";
  try {
    const context = await browser.newContext();
    const page = await context.newPage();
    await page.goto(`${frontendUrl}/register`);
    await page.getByLabel("Имя").fill("Тестовый пользователь");
    await page.getByLabel("Email").fill(email);
    await page.getByLabel("Пароль", { exact: true }).fill(password);
    if (process.env.TEST_SCREENSHOT) await page.screenshot({ path: process.env.TEST_SCREENSHOT, fullPage: true });
    const registration = page.waitForResponse((response) => response.url() === `${liveApiUrl}/auth/register` && response.request().method() === "POST");
    await page.getByRole("button", { name: "Создать аккаунт", exact: true }).click();
    const response = await registration;
    created = response.status() === 201;
    assert.equal(response.status(), 201);
    await page.getByRole("button", { name: "Меню профиля" }).waitFor();
    const cookie = (await context.cookies()).find((entry) => entry.name === "refresh_token");
    assert.equal(cookie?.httpOnly, true);
    assert.equal(cookie?.secure, true);
    assert.equal(cookie?.path, "/auth/refresh");

    await page.getByRole("button", { name: /Добавить сайт/ }).click();
    await page.getByLabel("URL сайта").fill("https://monitor-test.example");
    await page.getByRole("button", { name: "Создать", exact: true }).click();
    await page.getByText("https://monitor-test.example", { exact: true }).waitFor();
    await page.getByRole("button", { name: "Удалить https://monitor-test.example" }).click();
    const deletion = page.waitForResponse((result) => /\/monitors\/\d+\/delete$/.test(result.url()) && result.request().method() === "POST");
    await page.getByRole("dialog", { name: "Удалить сайт?" }).getByRole("button", { name: "Удалить сайт" }).click();
    assert.equal((await deletion).status(), 204);
    await page.getByText("Пока нет добавленных сайтов.").waitFor();
    await page.reload();
    await page.getByText("Пока нет добавленных сайтов.").waitFor();

    await page.getByRole("button", { name: "Меню профиля" }).click();
    await page.getByRole("link", { name: /Просмотр и редактирование/ }).click();
    const png = await page.evaluate(() => {
      const canvas = document.createElement("canvas");
      canvas.width = canvas.height = 2;
      return canvas.toDataURL("image/png").split(",")[1];
    });
    await page.getByLabel("Загрузить аватар").setInputFiles({ name: "avatar.png", mimeType: "image/png", buffer: Buffer.from(png, "base64") });
    const upload = page.waitForResponse((result) => result.url() === `${liveApiUrl}/files` && result.request().method() === "POST");
    const avatarUpdate = page.waitForResponse((result) => result.url() === `${liveApiUrl}/auth/profile/avatar/from-file` && result.request().method() === "POST");
    await page.getByRole("button", { name: /Сохранить изменения/ }).click();
    const uploaded = await upload;
    assert.equal(uploaded.status(), 201);
    const { url: fileUrl } = await uploaded.json();
    assert.match(fileUrl, /^\/files\/[1-9][0-9]*\/[a-f0-9]{32}$/);
    uploadedFile = path.resolve("..", "backend", "uploads", fileUrl.slice(1));
    const savedAvatar = await avatarUpdate;
    assert.equal(savedAvatar.status(), 200);
    const { avatar_url: avatarUrl } = await savedAvatar.json();
    assert.match(avatarUrl, /^\/avatars\/[a-f0-9]{32}\.png$/);
    avatarFile = path.resolve("..", "backend", "uploads", "avatars", path.basename(avatarUrl));
    await page.getByText("Изменения сохранены.").waitFor();
    await page.waitForFunction(() => document.querySelector(".profile-avatar-large img")?.naturalWidth > 0);
    await page.reload();
    await page.getByLabel("Имя").waitFor();
    await page.waitForFunction(() => document.querySelector(".profile-avatar-large img")?.naturalWidth > 0);
    await page.getByLabel("Имя").fill("Обновлено");
    const update = page.waitForResponse((result) => result.url() === `${liveApiUrl}/auth/profile/update` && result.request().method() === "POST");
    await page.getByRole("button", { name: /Сохранить изменения/ }).click();
    assert.equal((await update).status(), 200);
    await page.getByText("Изменения сохранены.").waitFor();
    await page.reload();
    await page.getByLabel("Имя").waitFor();
    assert.equal(await page.getByLabel("Имя").inputValue(), "Обновлено");
    await page.getByLabel("Имя").fill("Олег Л");
    const spaceUpdate = page.waitForResponse((result) => result.url() === `${liveApiUrl}/auth/profile/update` && result.request().method() === "POST");
    await page.getByRole("button", { name: /Сохранить изменения/ }).click();
    assert.equal((await spaceUpdate).status(), 200);
    await page.getByText("Изменения сохранены.").waitFor();
    await page.reload();
    await page.getByLabel("Имя").waitFor();
    assert.equal(await page.getByLabel("Имя").inputValue(), "Олег Л");
    await page.getByRole("link", { name: /На главную/ }).click();
    await page.getByRole("button", { name: "Меню профиля" }).waitFor();
    await page.getByText("Олег Л", { exact: true }).first().waitFor();
    await page.waitForFunction(() => document.querySelector(".profile-menu .profile-avatar img")?.naturalWidth > 0);

    const second = await context.newPage();
    await Promise.all([page.reload(), second.goto(frontendUrl)]);
    await Promise.all([page.getByRole("button", { name: "Меню профиля" }).waitFor(), second.getByRole("button", { name: "Меню профиля" }).waitFor()]);
    await context.close();

    const loginContext = await browser.newContext();
    const loginPage = await loginContext.newPage();
    await loginPage.goto(`${frontendUrl}/login`);
    await loginPage.getByLabel("Email").fill(email);
    await loginPage.getByLabel("Пароль", { exact: true }).fill(password);
    await loginPage.getByRole("button", { name: "Войти", exact: true }).click();
    await loginPage.getByRole("button", { name: "Меню профиля" }).waitFor();
    await loginPage.getByRole("button", { name: "Меню профиля" }).click();
    await loginPage.getByText(email, { exact: true }).waitFor();
    await loginPage.getByRole("button", { name: /Выйти из аккаунта/ }).click();
    await loginPage.waitForURL("**/login");
    await loginPage.reload();
    await loginPage.getByRole("button", { name: "Войти", exact: true }).waitFor();
    await loginContext.close();
  } finally {
    await browser.close();
    if (created) {
      execFileSync("docker", ["compose", "exec", "-T", "postgres", "psql", "-v", "ON_ERROR_STOP=1", "-U", "apptime", "-d", "apptime", "-c", `DELETE FROM users WHERE email = '${email}'`], { stdio: "pipe" });
    }
    if (avatarFile) {
      try { unlinkSync(avatarFile); } catch (error) { if (error.code !== "ENOENT") throw error; }
    }
    if (uploadedFile) {
      for (const filename of [uploadedFile, `${uploadedFile}.json`]) {
        try { unlinkSync(filename); } catch (error) { if (error.code !== "ENOENT") throw error; }
      }
    }
  }
});
