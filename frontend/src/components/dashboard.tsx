"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import Link from "next/link";
import Image from "next/image";
import { useRouter } from "next/navigation";
import { useAuth } from "@/components/auth-provider";
import { Brand } from "@/components/brand";
import { MonitorHistoryChart, useMonitorHistories } from "@/components/monitor-history";
import type { HistoryPeriod } from "@/lib/auth-api";
import { AuthError, avatarUrl, createMonitor, deleteMonitor, errorMessage, formatMonitorInterval, getMonitorFavicon, getMonitors, getProfile, mergeMonitors, monitorPageSize, updateMonitor, validMonitorUrl, type Monitor, type Profile } from "@/lib/auth-api";

/** Displays the authenticated user's monitors and account navigation. */
export function Dashboard() {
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
  const [historyPeriod, setHistoryPeriod] = useState<HistoryPeriod>("24h");
  const { histories, error: historyError, periods, now: historyNow } = useMonitorHistories(monitors, historyPeriod);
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
  const [editingId, setEditingId] = useState<number | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [actionError, setActionError] = useState("");
  const deleteTrigger = useRef<HTMLButtonElement | null>(null);
  const changes = useRef({ version: 0, items: new Map<number, { version: number; monitor: Monitor | null }>() });

  function recordChange(id: number, monitor: Monitor | null) {
    changes.current.version += 1;
    changes.current.items.set(id, { version: changes.current.version, monitor });
  }

  function mergePage(current: Monitor[], page: Monitor[], startedAt: number): Monitor[] {
    const reconciled = page.flatMap((item) => {
      const change = changes.current.items.get(item.id);
      return change && change.version > startedAt ? (change.monitor ? [change.monitor] : []) : [item];
    });
    return mergeMonitors(current, reconciled);
  }

  useEffect(() => {
    let active = true;
    const startedAt = changes.current.version;
    void getMonitors().then(
      (result) => { if (active) { setMonitors((current) => mergePage(current || [], result, startedAt)); setMonitorCursor(result.length === monitorPageSize ? result[result.length - 1].id : null); setMonitorError(""); } },
      () => { if (active) setMonitorError("Не удалось загрузить сайты."); },
    );
    return () => { active = false; };
  }, [monitorAttempt]);

  async function loadMore() {
    if (loadingMore || monitorCursor === null) return;
    setLoadingMore(true);
    setMoreError("");
    const startedAt = changes.current.version;
    try {
      const result = await getMonitors(monitorCursor);
      setMonitors((current) => mergePage(current || [], result, startedAt));
      setMonitorCursor(result.length === monitorPageSize ? result[result.length - 1].id : null);
    } catch { setMoreError("Не удалось загрузить остальные сайты."); }
    finally { setLoadingMore(false); }
  }

  function openCreate() {
    setEditingId(null);
    setUrl("");
    setInterval("1");
    setIntervalUnit(60);
    setFormError("");
    setShowForm(true);
  }

  function openEdit(monitor: Monitor) {
    const unit = monitor.interval_seconds % 3600 === 0 ? 3600 : monitor.interval_seconds % 60 === 0 ? 60 : 1;
    setEditingId(monitor.id);
    setUrl(monitor.url);
    setInterval(String(monitor.interval_seconds / unit));
    setIntervalUnit(unit);
    setFormError("");
    setDeletingId(null);
    setShowForm(true);
  }

  async function handleSave(event: FormEvent<HTMLFormElement>) {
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
      const saved = editingId === null ? await createMonitor(url.trim(), seconds) : await updateMonitor(editingId, url.trim(), seconds);
      recordChange(saved.id, saved);
      setMonitors((current) => mergeMonitors(current || [], [saved]));
      setUrl("");
      setInterval("1");
      setIntervalUnit(60);
      setShowForm(false);
    } catch (error) {
      setFormError(error instanceof AuthError && error.status === 404 ? "Сайт не найден. Обновите страницу." : error instanceof AuthError && error.status === 409 ? "Достигнут лимит в 100 сайтов." : error instanceof AuthError && error.status === 429 ? "Слишком много запросов. Попробуйте позже." : errorMessage(error, "session"));
    }
    finally { setSaving(false); }
  }

  async function handleDelete(id: number) {
    if (saving) return;
    setSaving(true);
    setActionError("");
    try {
      await deleteMonitor(id);
      recordChange(id, null);
      setMonitors((current) => current?.filter((item) => item.id !== id) ?? null);
      setDeletingId(null);
      if (editingId === id) setShowForm(false);
    } catch (error) {
      setActionError(error instanceof AuthError && error.status === 404 ? "Сайт не найден. Обновите страницу." : error instanceof AuthError && error.status === 429 ? "Слишком много запросов. Попробуйте позже." : errorMessage(error, "session"));
    } finally { setSaving(false); }
  }

  useEffect(() => {
    let active = true;
    void getProfile().then(
      (result) => { if (active) { setProfile(result); setProfileError(false); } },
      () => { if (active) setProfileError(true); },
    );
    return () => { active = false; };
  }, [attempt]);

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

  const deletingMonitor = monitors?.find((monitor) => monitor.id === deletingId);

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
        <div className="monitor-heading"><div><p className="eyebrow"><span className="eyebrow-dot" /> ВАШИ САЙТЫ</p><h1>Точки мониторинга</h1><p>Добавьте сайты и выберите частоту опроса.</p></div><button className="button button-primary" type="button" disabled={saving} onClick={openCreate}>Добавить сайт <span>＋</span></button></div>
        <div className="monitor-periods" aria-label="Период истории">{(["24h", "7d", "30d"] as const).map((period) => <button type="button" key={period} aria-pressed={historyPeriod === period} onClick={() => setHistoryPeriod(period)}>{period === "24h" ? "24 часа" : period === "7d" ? "7 дней" : "30 дней"}</button>)}<span>История сохраняется при смене URL точки.</span></div>
        {historyError && <p role="alert">{historyError}</p>}
        {showForm && <form className="monitor-form" onSubmit={handleSave} noValidate>
          <h2>{editingId === null ? "Добавить сайт" : "Редактировать сайт"}</h2>
          <div className="field"><label htmlFor="monitor-url">URL сайта</label><input id="monitor-url" type="url" placeholder="https://example.com" value={url} onChange={(event) => setUrl(event.target.value)} disabled={saving} autoFocus /></div>
          <div className="monitor-interval-fields"><div className="field"><label htmlFor="monitor-interval">Частота опроса</label><input id="monitor-interval" type="number" min="1" step="1" value={interval} onChange={(event) => setInterval(event.target.value)} disabled={saving} /></div><div className="field"><label htmlFor="monitor-unit">Единица времени</label><select id="monitor-unit" value={intervalUnit} onChange={(event) => setIntervalUnit(Number(event.target.value))} disabled={saving}><option value={1}>Секунды</option><option value={60}>Минуты</option><option value={3600}>Часы</option></select></div></div>
          {formError && <p className="form-error" role="alert">{formError}</p>}
          <div className="monitor-form-actions"><button className="button button-primary" disabled={saving} type="submit">{saving ? "Сохраняем…" : editingId === null ? "Создать" : "Сохранить"}</button><button className="monitor-cancel" type="button" disabled={saving} onClick={() => setShowForm(false)}>Отмена</button></div>
        </form>}
        {monitorError && <p role="alert">{monitorError} <button className="inline-button" onClick={() => { setMonitorError(""); setMonitorAttempt((value) => value + 1); }}>Повторить</button></p>}
        {monitors === null ? !monitorError && <p className="monitor-empty">Загружаем сайты…</p> : monitors.length === 0 ? !monitorError && <p className="monitor-empty">Пока нет добавленных сайтов.</p> : <ul className="monitor-list">{monitors.map((monitor) => <li key={monitor.id}>
          <div className="monitor-content"><div className="monitor-details"><MonitorFavicon key={monitor.url} url={monitor.url} /><div><strong>{monitor.url}</strong><p>{formatMonitorInterval(monitor.interval_seconds)}</p></div></div>
            <MonitorHistoryChart monitor={monitor} history={histories.get(monitor.id)} loading={!histories.has(monitor.id) && !historyError} period={periods.get(monitor.id) || historyPeriod} now={historyNow} />
          </div>
          <div className="monitor-actions">
            <button className="monitor-action monitor-action-edit" type="button" disabled={saving} aria-label={`Редактировать ${monitor.url}`} onClick={() => openEdit(monitor)}>
              <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="m15 5 4 4M4 20l4.5-1 11-11a2.8 2.8 0 0 0-4-4l-11 11L4 20Z" /></svg>
              Редактировать
            </button>
            <button className="monitor-action monitor-action-delete" type="button" disabled={saving} aria-label={`Удалить ${monitor.url}`} onClick={(event) => { deleteTrigger.current = event.currentTarget; setDeletingId(monitor.id); setActionError(""); }}>
              <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="M4 7h16M10 11v6m4-6v6M6 7l1 13h10l1-13M9 7V4h6v3" /></svg>
              Удалить
            </button>
          </div>
        </li>)}</ul>}
        {deletingMonitor && <DeleteMonitorDialog
          monitor={deletingMonitor}
          saving={saving}
          error={actionError}
          onCancel={() => { setDeletingId(null); setActionError(""); deleteTrigger.current?.focus(); }}
          onConfirm={() => void handleDelete(deletingMonitor.id)}
        />}
        {moreError && <p role="alert">{moreError}</p>}
        {monitorCursor !== null && <button className="inline-button" type="button" disabled={loadingMore} onClick={() => void loadMore()}>{loadingMore ? "Загружаем…" : "Показать ещё"}</button>}
      </main>
      <footer className="home-footer"><span>© Apptime</span></footer>
    </div>
  );
}

function MonitorFavicon({ url }: { url: string }) {
  const [icon, setIcon] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    let objectUrl = "";
    void getMonitorFavicon(url, controller.signal).then((blob) => {
      if (!blob || controller.signal.aborted) return;
      objectUrl = URL.createObjectURL(blob);
      setIcon(objectUrl);
    }).catch(() => {});
    return () => { controller.abort(); if (objectUrl) URL.revokeObjectURL(objectUrl); };
  }, [url]);

  return <span className="monitor-favicon" aria-hidden="true">{icon ? <Image src={icon} alt="" width={24} height={24} unoptimized onError={() => setIcon("")} /> : <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3a15 15 0 0 1 0 18M12 3a15 15 0 0 0 0 18" /></svg>}</span>;
}

function DeleteMonitorDialog({ monitor, saving, error, onCancel, onConfirm }: {
  monitor: Monitor;
  saving: boolean;
  error: string;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);

  function dismiss() {
    if (saving) return;
    dialog.current?.close();
    onCancel();
  }

  return (
    <dialog
      className="monitor-dialog"
      ref={dialog}
      aria-labelledby="delete-monitor-title"
      aria-describedby="delete-monitor-description"
      onCancel={(event) => { event.preventDefault(); dismiss(); }}
      onClick={(event) => {
        if (event.target !== event.currentTarget) return;
        const bounds = event.currentTarget.getBoundingClientRect();
        if (event.clientX < bounds.left || event.clientX > bounds.right || event.clientY < bounds.top || event.clientY > bounds.bottom) dismiss();
      }}
    >
      <div className="monitor-dialog-icon" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="M4 7h16M10 11v6m4-6v6M6 7l1 13h10l1-13M9 7V4h6v3" /></svg>
      </div>
      <h2 id="delete-monitor-title">Удалить сайт?</h2>
      <p id="delete-monitor-description">Точка мониторинга <strong>{monitor.url}</strong> будет удалена навсегда. Это действие нельзя отменить.</p>
      {error && <p className="form-error" role="alert">{error}</p>}
      <div className="monitor-dialog-actions">
        <button className="monitor-dialog-cancel" type="button" disabled={saving} onClick={dismiss} autoFocus>Отмена</button>
        <button className="monitor-dialog-confirm" type="button" disabled={saving} onClick={onConfirm}>{saving ? "Удаляем…" : "Удалить сайт"}</button>
      </div>
    </dialog>
  );
}
