"use client";

import { useEffect, useId, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { getMonitorHistory, monitorPageSize, type HistoryPeriod, type Monitor, type MonitorHistory } from "@/lib/auth-api";

export function useMonitorHistories(monitors: Monitor[] | null, period: HistoryPeriod) {
  const [histories, setHistories] = useState<Map<number, MonitorHistory>>(new Map());
  const [error, setError] = useState("");
  const [periods, setPeriods] = useState<Map<number, HistoryPeriod>>(new Map());
  const [now, setNow] = useState(() => Date.now());
  const monitorsRef = useRef(monitors);
  useEffect(() => { monitorsRef.current = monitors; }, [monitors]);
  const identity = (monitors || []).map((monitor) => `${monitor.id}:${monitor.version || 0}`).join(",");

  useEffect(() => {
    const controller = new AbortController();
    let pending = false;
    async function refresh() {
      if (pending || document.hidden || controller.signal.aborted) return;
      const current = monitorsRef.current || [];
      if (current.length === 0) return;
      pending = true;
      const batches = [];
      for (let i = 0; i < current.length; i += monitorPageSize) batches.push(current.slice(i, i + monitorPageSize).map((monitor) => monitor.id));
      const results = await Promise.allSettled(batches.map((ids) => getMonitorHistory(ids, period, controller.signal)));
      if (!controller.signal.aborted) {
        setNow(Date.now());
        const next = new Map<number, { period: HistoryPeriod; history: MonitorHistory }>();
        const existing = new Map((monitorsRef.current || []).map((monitor) => [monitor.id, monitor]));
        for (const result of results) {
          if (result.status !== "fulfilled") continue;
          for (const item of result.value.items) {
            const monitor = existing.get(item.monitor.id);
            if (monitor && item.monitor.version === monitor.version) next.set(item.monitor.id, { period, history: item });
          }
        }
        setHistories((previous) => {
          const merged = new Map([...previous].filter(([id]) => existing.has(id)));
          for (const [id, item] of next) merged.set(id, item.history);
          return merged;
        });
        setPeriods((previous) => {
          const merged = new Map([...previous].filter(([id]) => existing.has(id)));
          for (const [id] of next) merged.set(id, period);
          return merged;
        });
        setError(results.some((result) => result.status === "rejected") ? "Не удалось обновить историю. Показаны последние доступные данные." : "");
      }
      pending = false;
    }
    void refresh();
    const timer = window.setInterval(() => void refresh(), 15000);
    const visible = () => { if (!document.hidden) void refresh(); };
    document.addEventListener("visibilitychange", visible);
    return () => { controller.abort(); window.clearInterval(timer); document.removeEventListener("visibilitychange", visible); };
  }, [identity, period]);
  return { histories, error, periods, now };
}

const errorLabels: Record<string, string> = {
  timeout: "Превышено время ожидания", dns: "Ошибка DNS", tls: "Ошибка TLS",
  network: "Ошибка соединения", redirect: "Ошибка перенаправления", blocked_target: "Адрес недоступен для публичного мониторинга",
};

export function MonitorHistoryChart({ monitor, history, loading, period, now }: {
  monitor: Monitor; history?: MonitorHistory; loading: boolean; period: HistoryPeriod; now: number;
}) {
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const tooltipId = useId();
  const current = history && history.monitor.version === monitor.version ? history.monitor : monitor;
  const stale = current.last_checked_at && now - Date.parse(current.last_checked_at) > (monitor.interval_seconds * 2 + 10) * 1000;
  const status = stale ? "Нет свежих данных" : current.status === "up" ? "Работает" : current.status === "down" ? "Недоступен" : "Ожидает проверки";
  const points = history?.points || [];
  const percentage = history?.percentage;
  const activePoint = activeIndex === null ? undefined : points[activeIndex];
  const step = (period === "24h" ? 300 : period === "7d" ? 3600 : 10800) * 1000;
  const intervalEnd = (start: string) => new Date(Math.min(Date.parse(start) + step, now));
  const formatTime = (time: Date) => time.toLocaleString("ru-RU", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });

  function selectPoint(event: PointerEvent<HTMLDivElement>) {
    if (points.length === 0) return;
    const bounds = event.currentTarget.getBoundingClientRect();
    const index = Math.floor((event.clientX - bounds.left) / bounds.width * points.length);
    setActiveIndex(Math.max(0, Math.min(points.length - 1, index)));
  }

  function navigatePoints(event: KeyboardEvent<HTMLDivElement>) {
    if (points.length === 0) return;
    let index = Math.min(activeIndex ?? points.length - 1, points.length - 1);
    switch (event.key) {
      case "ArrowLeft": index = Math.max(0, index - 1); break;
      case "ArrowRight": index = Math.min(points.length - 1, index + 1); break;
      case "Home": index = 0; break;
      case "End": index = points.length - 1; break;
      case "Escape": setActiveIndex(null); return;
      default: return;
    }
    event.preventDefault();
    setActiveIndex(index);
  }
  return <div className="monitor-history">
    <div className="monitor-history-summary">
      <span className={`monitor-status monitor-status-${stale ? "unknown" : current.status || "unknown"}`}>{status}</span>
      <span>{percentage === null || percentage === undefined ? "Нет данных" : `${percentage.toFixed(2)}% успешных`} · {period === "24h" ? "24 часа" : period === "7d" ? "7 дней" : "30 дней"}</span>
    </div>
    <p>{current.last_checked_at ? <>Последняя проверка: <time dateTime={current.last_checked_at}>{new Date(current.last_checked_at).toLocaleString("ru-RU")}</time>{current.last_http_code ? ` · HTTP ${current.last_http_code}` : ""}{current.last_error ? ` · ${errorLabels[current.last_error] || "Ошибка проверки"}` : ""}</> : "Первая проверка запускается после сохранения."}</p>
    {loading ? <p role="status">Загружаем график…</p> : <>
      <div className="monitor-chart" role="group" tabIndex={points.length ? 0 : undefined}
        aria-label={`История доступности ${monitor.url}. Для выбора интервала используйте стрелки влево и вправо.`}
        aria-describedby={activePoint ? tooltipId : undefined}
        onPointerMove={selectPoint} onPointerDown={(event) => { event.currentTarget.focus(); selectPoint(event); }}
        onPointerLeave={(event) => { if (event.pointerType === "mouse") setActiveIndex(null); }}
        onFocus={() => setActiveIndex(points.length ? points.length - 1 : null)} onBlur={() => setActiveIndex(null)} onKeyDown={navigatePoints}>
        <svg viewBox="0 0 600 60" preserveAspectRatio="none" role="img" aria-label={`Доступность: ${percentage === null || percentage === undefined ? "нет данных" : `${percentage.toFixed(2)}% успешных проверок`}`}>
          {points.map((point, index) => {
            const width = 600 / Math.max(points.length, 1);
            const fill = point.percentage === null ? "#e2e5e3" : point.percentage === 100 ? "#28b394" : point.percentage === 0 ? "#df625b" : "#e6b24a";
            return <rect key={point.bucket_start} x={index * width + width * .15} y="0" width={width * .7} height="60" fill={fill} opacity={activeIndex === index ? .65 : 1} />;
          })}
        </svg>
        {activePoint && <div id={tooltipId} role="tooltip" className="monitor-chart-tooltip" style={{ left: `clamp(0px, ${((activeIndex ?? 0) + .5) * 100 / points.length}%, max(0px, calc(100% - 300px)))` }}>
          <div>{formatTime(new Date(activePoint.bucket_start))} — {formatTime(intervalEnd(activePoint.bucket_start))}</div>
          <div>{activePoint.percentage === null ? "Нет данных" : `${activePoint.percentage.toFixed(2)}% успешных · Успешных: ${activePoint.successful}, неуспешных: ${activePoint.total - activePoint.successful}`}</div>
        </div>}
      </div>
      <div className="monitor-chart-labels"><span>{points[0] ? new Date(points[0].bucket_start).toLocaleString("ru-RU", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }) : ""}</span><span>{points.length ? intervalEnd(points[points.length - 1].bucket_start).toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" }) : ""}</span></div>
      <div className="monitor-chart-legend"><span><i className="monitor-chart-key monitor-chart-key-up" />Успех</span><span><i className="monitor-chart-key monitor-chart-key-down" />Сбой</span><span><i className="monitor-chart-key monitor-chart-key-mixed" />Частично</span><span><i className="monitor-chart-key monitor-chart-key-empty" />Нет данных</span></div>
    </>}
  </div>;
}
