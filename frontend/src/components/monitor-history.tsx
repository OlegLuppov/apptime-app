"use client";

import { useEffect, useRef, useState } from "react";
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
  const current = history && history.monitor.version === monitor.version ? history.monitor : monitor;
  const stale = current.last_checked_at && now - Date.parse(current.last_checked_at) > (monitor.interval_seconds * 2 + 10) * 1000;
  const status = stale ? "Нет свежих данных" : current.status === "up" ? "Работает" : current.status === "down" ? "Недоступен" : "Ожидает проверки";
  const points = history?.points || [];
  const percentage = history?.percentage;
  return <div className="monitor-history">
    <div className="monitor-history-summary">
      <span className={`monitor-status monitor-status-${stale ? "unknown" : current.status || "unknown"}`}>{status}</span>
      <span>{percentage === null || percentage === undefined ? "Нет данных" : `${percentage.toFixed(2)}% успешных`} · {period === "24h" ? "24 часа" : period === "7d" ? "7 дней" : "30 дней"}</span>
    </div>
    <p>{current.last_checked_at ? <>Последняя проверка: <time dateTime={current.last_checked_at}>{new Date(current.last_checked_at).toLocaleString("ru-RU")}</time>{current.last_http_code ? ` · HTTP ${current.last_http_code}` : ""}{current.last_error ? ` · ${errorLabels[current.last_error] || "Ошибка проверки"}` : ""}</> : "Первая проверка запускается после сохранения."}</p>
    {loading ? <p role="status">Загружаем график…</p> : <>
      <svg className="monitor-chart" viewBox="0 0 600 72" role="img" aria-label={`Доступность ${monitor.url}: ${percentage === null || percentage === undefined ? "нет данных" : `${percentage.toFixed(2)}% успешных проверок`}`}>
        <line x1="0" x2="600" y1="8" y2="8" stroke="currentColor" opacity=".12" />
        <line x1="0" x2="600" y1="64" y2="64" stroke="currentColor" opacity=".12" />
        {points.map((point, index) => {
          const x = index * 600 / Math.max(points.length, 1);
          const width = 600 / Math.max(points.length, 1);
          const next = points[index + 1];
          const y = 64 - (point.percentage || 0) * .56;
          const description = `${new Date(point.bucket_start).toLocaleString("ru-RU")}: ${point.percentage === null ? "нет данных" : `${point.percentage.toFixed(2)}%; успешных ${point.successful}, неуспешных ${point.total - point.successful}`}`;
          return <g key={point.bucket_start}>
            {point.percentage !== null && <>
              {next && next.percentage !== null && <line x1={x + width / 2} y1={y} x2={x + width * 1.5} y2={64 - next.percentage * .56} stroke={point.percentage === 100 && next.percentage === 100 ? "#527b38" : "#c64c38"} strokeWidth="2" />}
              <circle cx={x + width / 2} cy={y} r="1.8" fill={point.percentage === 100 ? "#527b38" : "#c64c38"} />
            </>}
            <rect x={x} y="0" width={width} height="72" fill="transparent"><title>{description}</title></rect>
          </g>;
        })}
      </svg>
      <div className="monitor-chart-labels"><span>{points[0] ? new Date(points[0].bucket_start).toLocaleString("ru-RU", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }) : ""}</span><span>100% — все проверки успешны · разрыв — нет данных</span><span>Сейчас</span></div>
    </>}
  </div>;
}
