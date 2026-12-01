"use client";

import Link from "next/link";
import { useAuth } from "@/components/auth-provider";
import { Brand } from "@/components/brand";
import { Dashboard } from "@/components/dashboard";

/** Shows the dashboard or the appropriate session restoration and sign-in state. */
export function SessionView() {
  const { session, retry } = useAuth();
  if (session.status === "authenticated") return <Dashboard />;
  return (
    <div className="home-shell">
      <header className="home-header"><Brand /><span className="header-note">ВАШЕ ПРОСТРАНСТВО</span></header>
      <main className="home-main">
        <div className="home-copy">
          <div className="eyebrow"><span className="eyebrow-dot" /> МЕСТО ДЛЯ ВАШИХ ПЛАНОВ</div>
          {session.status === "loading" ? (
            <><h1>Одну минуту<span className="accent">.</span></h1><p className="home-description" role="status">Проверяем вашу сессию…</p></>
          ) : session.status === "error" ? (
            <><h1>Не удалось<br />подключиться<span className="accent">.</span></h1><p className="home-description" role="alert">{session.message}</p><button className="button button-primary home-button" onClick={retry}>Попробовать снова <span aria-hidden="true">↗</span></button></>
          ) : (
            <><h1>Начните<br />с чистого листа<span className="accent">.</span></h1><p className="home-description">Ваше пространство начинается здесь. Войдите в аккаунт или создайте новый.</p><div className="home-actions"><Link className="button button-primary" href="/register">Создать аккаунт <span aria-hidden="true">↗</span></Link><Link className="text-link" href="/login">Уже есть аккаунт? <strong>Войти →</strong></Link></div></>
          )}
        </div>
        <div className="home-art" aria-hidden="true"><div className="art-grid" /><div className="art-circle" /><div className="art-card art-card-one"><span className="art-tag">A LITTLE MORE ROOM</span><span className="art-line long" /><span className="art-line" /><span className="art-line short" /></div><div className="art-card art-card-two"><span className="art-check">✳</span><span>Для вашего<br /><strong>следующего шага.</strong></span></div><span className="art-caption">A SPACE TO BEGIN / 01</span></div>
      </main>
      <footer className="home-footer"><span>© Apptime</span><span>ВСЁ НАЧИНАЕТСЯ ЗДЕСЬ <span aria-hidden="true">↗</span></span></footer>
    </div>
  );
}
