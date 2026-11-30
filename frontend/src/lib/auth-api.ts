import axios from "axios";

export type Tokens = {
  accessToken: string;
  expiresAt: number;
};

export type Credentials = {
  email: string;
  password: string;
};

export type Registration = Credentials & { name: string };
export type Profile = { name: string; email: string; avatarUrl: string };
export type UploadedFile = { url: string; name: string; size: number };
export type Monitor = { id: number; url: string; interval_seconds: number };
export const monitorPageSize = 25;

export function mergeMonitors(...groups: Monitor[][]): Monitor[] {
  const byId = new Map<number, Monitor>();
  for (const group of groups) for (const item of group) byId.set(item.id, item);
  return [...byId.values()].sort((a, b) => b.id - a.id);
}

export function validMonitorUrl(value: string): boolean {
  const trimmed = value.trim();
  if (!/^https?:\/\//.test(trimmed) || new TextEncoder().encode(trimmed).length > 2048) return false;
  try {
    const parsed = new URL(trimmed);
    return ["http:", "https:"].includes(parsed.protocol) && !parsed.username && !parsed.password;
  } catch { return false; }
}

export class AuthError extends Error {
  status: number | null;

  constructor(status: number | null) {
    super(status === null ? "Network error" : `Authentication failed: ${status}`);
    this.name = "AuthError";
    this.status = status;
  }
}

export class SessionChangedError extends Error {}

const apiUrl = (process.env.NEXT_PUBLIC_API_URL || "http://localhost:8080").replace(/\/$/, "");

// Access tokens stay in memory and are attached only to authenticated API calls.
let accessToken: string | null = null;
export function setAccessToken(token: string | null): void { accessToken = token; }

export const sessionClient = axios.create({ baseURL: apiUrl, withCredentials: true, allowAbsoluteUrls: false });
export const authenticatedClient = axios.create({ baseURL: apiUrl, allowAbsoluteUrls: false });

authenticatedClient.interceptors.request.use((config) => {
  if (!accessToken) throw new AuthError(401);
  config.headers.set("Authorization", `Bearer ${accessToken}`);
  return config;
});

for (const client of [sessionClient, authenticatedClient]) {
  client.interceptors.response.use(undefined, (error: unknown) => {
    if (error instanceof AuthError) return Promise.reject(error);
    return Promise.reject(new AuthError(axios.isAxiosError(error) ? error.response?.status ?? null : null));
  });
}

function isMonitor(value: unknown): value is Monitor {
  if (!value || typeof value !== "object") return false;
  const item = value as Record<string, unknown>;
  return Number.isSafeInteger(item.id) && (item.id as number) > 0 && typeof item.url === "string" && Number.isSafeInteger(item.interval_seconds) && (item.interval_seconds as number) > 0 && (item.interval_seconds as number) <= 2147483647;
}

export function formatMonitorInterval(seconds: number): string {
  const unit = seconds % 3600 === 0 ? 3600 : seconds % 60 === 0 ? 60 : 1;
  const value = seconds / unit;
  const words = unit === 3600 ? ["час", "часа", "часов"] : unit === 60 ? ["минута", "минуты", "минут"] : ["секунда", "секунды", "секунд"];
  const lastTwo = value % 100;
  const form = lastTwo >= 11 && lastTwo <= 14 ? 2 : value % 10 === 1 ? 0 : value % 10 >= 2 && value % 10 <= 4 ? 1 : 2;
  return `Интервал: ${value} ${words[form]}`;
}

async function monitorRequest(path: string, payload?: { url: string; interval_seconds: number }): Promise<unknown> {
  const response = await authenticatedClient.post<unknown>(path, payload);
  return response.data;
}

export async function getMonitors(before?: number): Promise<Monitor[]> {
  const data = await monitorRequest(`/monitors/list${before ? `?before=${before}` : ""}`);
  if (!Array.isArray(data) || !data.every(isMonitor)) throw new AuthError(500);
  return data;
}

export async function createMonitor(url: string, interval: number): Promise<Monitor> {
  const data = await monitorRequest("/monitors", { url, interval_seconds: interval });
  if (!isMonitor(data)) throw new AuthError(500);
  return data;
}
const lockName = `apptime-auth:${apiUrl}`;
let pendingRefresh: Promise<Tokens | null> | null = null;

async function withAuthLock<T>(operation: () => Promise<T>): Promise<T> {
  if (typeof navigator !== "undefined" && navigator.locks) {
    return navigator.locks.request(lockName, operation);
  }
  return operation();
}

async function request(path: string, body?: Credentials | Registration): Promise<Tokens> {
  const { data } = await sessionClient.post<unknown>(path, body);
  if (
    !data || typeof data !== "object" ||
    !("access_token" in data) || typeof data.access_token !== "string" || !data.access_token ||
    !("expires_in" in data) || typeof data.expires_in !== "number" || !Number.isFinite(data.expires_in) || data.expires_in <= 0
  ) throw new AuthError(500);

  return { accessToken: data.access_token, expiresAt: Date.now() + data.expires_in * 1000 };
}

export function register(credentials: Registration): Promise<Tokens> {
  return withAuthLock(() => request("/auth/register", credentials));
}

export function login(credentials: Credentials): Promise<Tokens> {
  return withAuthLock(() => request("/auth/login", credentials));
}

export function refresh(): Promise<Tokens | null> {
  if (!pendingRefresh) {
    pendingRefresh = withAuthLock(async () => {
      try {
        return await request("/auth/refresh");
      } catch (error) {
        if (error instanceof AuthError && error.status === 401) return null;
        throw error;
      }
    }).finally(() => { pendingRefresh = null; });
  }
  return pendingRefresh;
}

export function logout(): Promise<void> {
  return withAuthLock(async () => {
    await sessionClient.post("/auth/refresh/logout");
  });
}

export async function getProfile(): Promise<Profile> {
  return profileRequest("/auth/profile");
}

export async function updateProfile(name: string): Promise<Profile> {
  return profileRequest("/auth/profile/update", { name });
}

export function avatarUrl(path: string): string {
  return /^\/avatars\/[a-f0-9]{32}\.(png|jpg)$/.test(path) ? apiUrl + path : "";
}

const filePathPattern = /^\/files\/[1-9][0-9]{0,18}\/[a-f0-9]{32}$/;

export async function uploadFile(file: File): Promise<UploadedFile> {
  const body = new FormData();
  body.append("file", file);
  const { data } = await authenticatedClient.post<unknown>("/files", body);
  if (!data || typeof data !== "object" || !("url" in data) || typeof data.url !== "string" || !filePathPattern.test(data.url) || !("name" in data) || typeof data.name !== "string" || !("size" in data) || typeof data.size !== "number" || !Number.isSafeInteger(data.size) || data.size < 0) throw new AuthError(500);
  return { url: data.url, name: data.name, size: data.size };
}

export async function downloadFile(path: string): Promise<Blob> {
  if (!filePathPattern.test(path)) throw new AuthError(400);
  const response = await authenticatedClient.get<Blob>(path, { responseType: "blob" });
  return response.data;
}

export async function uploadAvatar(name: string, file: File): Promise<Profile> {
  const uploaded = await uploadFile(file);
  return profileRequest("/auth/profile/avatar/from-file", { name, file_url: uploaded.url });
}

async function profileRequest(path: string, payload?: { name: string; file_url?: string }): Promise<Profile> {
  const { data } = await authenticatedClient.post<unknown>(path, payload);
  if (!data || typeof data !== "object" || !("name" in data) || typeof data.name !== "string" || !("email" in data) || typeof data.email !== "string") throw new AuthError(500);
  return { name: data.name, email: data.email, avatarUrl: "avatar_url" in data && typeof data.avatar_url === "string" ? data.avatar_url : "" };
}

export function errorMessage(error: unknown, mode: "login" | "register" | "session"): string {
  if (error instanceof SessionChangedError) return "Сессия изменилась в другой вкладке. Попробуйте ещё раз.";
  if (error instanceof AuthError) {
    if (error.status === null) return "Не удалось связаться с сервером. Проверьте подключение и попробуйте снова.";
    if (error.status === 409 && mode === "register") return "Аккаунт с таким email уже существует.";
    if (error.status === 401 && mode === "login") return "Неверный email или пароль.";
    if (error.status === 413) return "Файл слишком большой. Проверьте допустимый размер.";
    if (error.status === 400) return "Проверьте введённые данные и попробуйте снова.";
  }
  return "Что-то пошло не так. Попробуйте ещё раз.";
}

export function validateCredentials(mode: "login" | "register", values: Registration): Partial<Record<keyof Registration, string>> {
  const errors: Partial<Record<keyof Registration, string>> = {};
  if (!values.email.trim() || !/^[^\s@]+@[^\s@]+$/.test(values.email.trim()) || new TextEncoder().encode(values.email.trim()).length > 254) errors.email = "Введите корректный email.";
  if (mode === "register" && (!values.name.trim() || Array.from(values.name.trim()).length > 100)) errors.name = "Введите имя длиной до 100 символов.";
  const bytes = new TextEncoder().encode(values.password).length;
  if (bytes < 8 || bytes > 72) errors.password = "Пароль должен содержать от 8 до 72 байт.";
  return errors;
}
