"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import Link from "next/link";
import Image from "next/image";
import { useRouter } from "next/navigation";
import { useAuth } from "@/components/auth-provider";
import { Brand } from "@/components/brand";
import { AuthError, avatarUrl, createMonitor, errorMessage, formatMonitorInterval, getMonitors, getProfile, mergeMonitors, monitorPageSize, validMonitorUrl, type Monitor, type Profile, type Tokens } from "@/lib/auth-api";

export function Dashboard({ tokens }: { tokens: Tokens }) {
  const { signOut } = useAuth();
  const router = useRouter();
  const [profile, setProfile] = useState<Profile | null>(null);
  const [profileError, setProfileError] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [leaving, setLeaving] = useState(false);
  const [logoutError, setLogoutError] = useState("");
  const profileMenu = useRef<HTMLDetailsElement>(null);
  const [monitors, setMonitors] = useState<Monitor[] | null>(null);
  const [monitorError, setMonitorError] = useState("");
  const [monitorAttempt, setMonitorAttempt] = useState(0);
  const [monitorCursor, setMonitorCursor] = useState<number | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [moreError, setMoreError] = useState("");
  const [showForm, setShowForm] = useState(false);
  const [url, setUrl] = useState("");
  const [interval, setInterval] = useState("1");
  const [intervalUnit, setIntervalUnit] = useState(60);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");

  useEffect(() => {
    let active = true;
    void getMonitors(tokens.accessToken).then(
      (result) => { if (active) { setMonitors((current) => mergeMonitors(current || [], result)); setMonitorCursor(result.length === monitorPageSize ? result[result.length - 1].id : null); setMonitorError(""); } },
      () => { if (active) setMonitorError("Не удалось загрузить сайты."); },
    );
    return () => { active = false; };
  }, [tokens.accessToken, monitorAttempt]);

  async function loadMore() {
    if (loadingMore || monitorCursor === null) return;
    setLoadingMore(true);
    setMoreError("");
    try {
      const result = await getMonitors(tokens.accessToken, monitorCursor);
      setMonitors((current) => mergeMonitors(current || [], result));
      setMonitorCursor(result.length === monitorPageSize ? result[result.length - 1].id : null);
    } catch { setMoreError("Не удалось загрузить остальные сайты."); }
    finally { setLoadingMore(false); }
  }

  async function handleCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (saving) return;
    setFormError("");
    if (!validMonitorUrl(url)) { setFormError("Введите корректный URL с http:// или https:// длиной до 2048 байт."); return; }
    const seconds = Number(interval) * intervalUnit;
    if (!/^\d+$/.test(interval) || !Number.isSafeInteger(seconds) || seconds < 1 || seconds > 2147483647) {
      setFormError("Введите целый интервал больше нуля (не более 2147483647 секунд).");
      return;
    }
    setSaving(true);
    try {
      const created = await createMonitor(tokens.accessToken, url.trim(), seconds);
      setMonitors((current) => mergeMonitors(current || [], [created]));
      setUrl("");
      setInterval("1");
      setIntervalUnit(60);
      setShowForm(false);
    } catch (error) {
      setFormError(error instanceof AuthError && error.status === 409 ? "Достигнут лимит в 100 сайтов." : error instanceof AuthError && error.status === 429 ? "Слишком много сайтов за минуту. Попробуйте позже." : errorMessage(error, "session"));
    }
    finally { setSaving(false); }
  }

  useEffect(() => {
    let active = true;
    void getProfile(tokens.accessToken).then(
      (result) => { if (active) { setProfile(result); setProfileError(false); } },
      () => { if (active) setProfileError(true); },
    );
    return () => { active = false; };
  }, [tokens.accessToken, attempt]);

  useEffect(() => {
    function closeProfileOnOutsideClick(event: MouseEvent) {
      const menu = profileMenu.current;
      if (menu?.open && event.target instanceof Node && !menu.contains(event.target)) menu.open = false;
    }

    document.addEventListener("click", closeProfileOnOutsideClick);
    return () => document.removeEventListener("click", closeProfileOnOutsideClick);
  }, []);

  async function handleLogout() {
    if (leaving) return;
    setLeaving(true);
    setLogoutError("");
    try {
      await signOut();
      router.replace("/login");
    } catch (error) {
      setLogoutError(errorMessage(error, "session"));
      setLeaving(false);
    }
  }

  return (
    <div className="dashboard-shell">
      <header className="dashboard-header">
        <Brand />
        <div className="profile-actions">
          <details className="profile-menu" ref={profileMenu}>
            <summary role="button" aria-label="Меню профиля"><span className="profile-avatar" aria-hidden="true">{profile && avatarUrl(profile.avatarUrl) ? <Image src={avatarUrl(profile.avatarUrl)} alt="" width={39} height={39} unoptimized /> : profile?.name.charAt(0).toUpperCase() || "•"}</span><span className="profile-summary">{profile?.name || "Профиль"}</span><span aria-hidden="true">⌄</span></summary>
            <div className="profile-popover">
              <div className="profile-heading">ВАШ ПРОФИЛЬ</div>
              {profile ? <><strong className="profile-name">{profile.name}</strong><span className="profile-email">{profile.email}</span></> : profileError ? <><span className="profile-email">Не удалось загрузить профиль.</span><button className="profile-retry" type="button" onClick={() => { setProfileError(false); setAttempt((value) => value + 1); }}>Повторить</button></> : <span className="profile-email">Загружаем профиль…</span>}
              <Link className="profile-edit-link" href="/profile">Просмотр и редактирование →</Link>
            </div>
          </details>
          <button className="profile-logout" type="button" aria-label="Выйти из аккаунта" onClick={handleLogout} disabled={leaving}>{leaving ? "Выходим…" : "Выйти"}</button>
          {logoutError && <p className="profile-error" role="alert">{logoutError}</p>}
        </div>
      </header>
      <main className="dashboard-main">
        <div className="monitor-heading"><div><p className="eyebrow"><span className="eyebrow-dot" /> ВАШИ САЙТЫ</p><h1>Точки мониторинга</h1><p>Добавьте сайты и выберите частоту опроса.</p></div><button className="button button-primary" type="button" onClick={() => { setShowForm(true); setFormError(""); }}>Добавить сайт <span>＋</span></button></div>
        {showForm && <form className="monitor-form" onSubmit={handleCreate} noValidate>
          <h2>Добавить сайт</h2>
          <div className="field"><label htmlFor="monitor-url">URL сайта</label><input id="monitor-url" type="url" placeholder="https://example.com" value={url} onChange={(event) => setUrl(event.target.value)} disabled={saving} autoFocus /></div>
          <div className="monitor-interval-fields"><div className="field"><label htmlFor="monitor-interval">Частота опроса</label><input id="monitor-interval" type="number" min="1" step="1" value={interval} onChange={(event) => setInterval(event.target.value)} disabled={saving} /></div><div className="field"><label htmlFor="monitor-unit">Единица времени</label><select id="monitor-unit" value={intervalUnit} onChange={(event) => setIntervalUnit(Number(event.target.value))} disabled={saving}><option value={1}>Секунды</option><option value={60}>Минуты</option><option value={3600}>Часы</option></select></div></div>
          {formError && <p className="form-error" role="alert">{formError}</p>}
          <div className="monitor-form-actions"><button className="button button-primary" disabled={saving} type="submit">{saving ? "Создаём…" : "Создать"}</button><button className="monitor-cancel" type="button" disabled={saving} onClick={() => setShowForm(false)}>Отмена</button></div>
        </form>}
        {monitorError && <p role="alert">{monitorError} <button className="inline-button" onClick={() => { setMonitorError(""); setMonitorAttempt((value) => value + 1); }}>Повторить</button></p>}
        {monitors === null ? !monitorError && <p className="monitor-empty">Загружаем сайты…</p> : monitors.length === 0 ? !monitorError && <p className="monitor-empty">Пока нет добавленных сайтов.</p> : <ul className="monitor-list">{monitors.map((monitor) => <li key={monitor.id}><div><strong>{monitor.url}</strong><p>{formatMonitorInterval(monitor.interval_seconds)}</p></div><span>Создана</span></li>)}</ul>}
        {moreError && <p role="alert">{moreError}</p>}
        {monitorCursor !== null && <button className="inline-button" type="button" disabled={loadingMore} onClick={() => void loadMore()}>{loadingMore ? "Загружаем…" : "Показать ещё"}</button>}
      </main>
      <footer className="home-footer"><span>© Apptime</span></footer>
    </div>
  );
}
