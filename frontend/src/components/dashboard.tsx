"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import Image from "next/image";
import { useRouter } from "next/navigation";
import { useAuth } from "@/components/auth-provider";
import { Brand } from "@/components/brand";
import { avatarUrl, errorMessage, getProfile, type Profile, type Tokens } from "@/lib/auth-api";

export function Dashboard({ tokens }: { tokens: Tokens }) {
  const { signOut } = useAuth();
  const router = useRouter();
  const [profile, setProfile] = useState<Profile | null>(null);
  const [profileError, setProfileError] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [leaving, setLeaving] = useState(false);
  const [logoutError, setLogoutError] = useState("");
  const profileMenu = useRef<HTMLDetailsElement>(null);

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
      <main className="dashboard-main" />
      <footer className="home-footer"><span>© Apptime</span></footer>
    </div>
  );
}
