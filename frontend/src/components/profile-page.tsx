"use client";

import Link from "next/link";
import Image from "next/image";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { useAuth } from "@/components/auth-provider";
import { Brand } from "@/components/brand";
import { avatarUrl, errorMessage, getProfile, updateProfile, uploadAvatar, type Profile, type Tokens } from "@/lib/auth-api";

function ProfileForm({ tokens }: { tokens: Tokens }) {
  const [profile, setProfile] = useState<Profile | null>(null);
  const [name, setName] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState("");
  const [avatarError, setAvatarError] = useState("");
  const previewRef = useRef("");
  useEffect(() => () => { if (previewRef.current) URL.revokeObjectURL(previewRef.current); }, []);
  const [attempt, setAttempt] = useState(0);
  const [loadError, setLoadError] = useState("");
  const [saveError, setSaveError] = useState("");
  const [nameError, setNameError] = useState("");
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const accessToken = useRef(tokens.accessToken);

  useEffect(() => { accessToken.current = tokens.accessToken; }, [tokens.accessToken]);

  useEffect(() => {
    let active = true;
    void getProfile(accessToken.current).then(
      (result) => { if (active) { setProfile(result); setName(result.name); setLoadError(""); } },
      (error) => { if (active) setLoadError(errorMessage(error, "session")); },
    );
    return () => { active = false; };
  }, [attempt]);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (saving) return;
    const trimmed = name.trim();
    setSaved(false);
    setSaveError("");
    if (!trimmed || Array.from(trimmed).length > 100) {
      setNameError("Введите имя длиной до 100 символов.");
      return;
    }
    setNameError("");
    setSaving(true);
    try {
      const updated = file ? await uploadAvatar(tokens.accessToken, trimmed, file) : await updateProfile(tokens.accessToken, trimmed);
      if (previewRef.current) URL.revokeObjectURL(previewRef.current);
      previewRef.current = "";
      setPreview("");
      setFile(null);
      setProfile(updated);
      setName(updated.name);
      setSaved(true);
    } catch (error) {
      setSaveError(errorMessage(error, "session"));
    } finally { setSaving(false); }
  }

  if (!profile) return loadError ? <div className="form-error" role="alert">{loadError} <button className="inline-button" type="button" onClick={() => { setLoadError(""); setAttempt((value) => value + 1); }}>Повторить</button></div> : <p className="session-message" role="status">Загружаем профиль…</p>;
  return (
    <form onSubmit={save} noValidate>
      <div className="avatar-field">
        <span className="profile-avatar profile-avatar-large" aria-hidden="true">{preview || avatarUrl(profile.avatarUrl) ? <Image src={preview || avatarUrl(profile.avatarUrl)} alt="" width={80} height={80} unoptimized /> : profile.name.charAt(0).toUpperCase()}</span>
        <div><label className="avatar-upload" htmlFor="profile-avatar">Загрузить аватар</label>
          <input id="profile-avatar" className="avatar-input" type="file" accept="image/png,image/jpeg" disabled={saving} onChange={(event) => {
            const selected = event.target.files?.[0];
            event.target.value = "";
            if (!selected) return;
            if (!["image/png", "image/jpeg"].includes(selected.type) || selected.size > 5 * 1024 * 1024) {
              if (previewRef.current) URL.revokeObjectURL(previewRef.current);
              previewRef.current = ""; setPreview(""); setFile(null);
              setAvatarError("Выберите изображение PNG или JPG размером до 5 МБ."); return;
            }
            if (previewRef.current) URL.revokeObjectURL(previewRef.current);
            previewRef.current = URL.createObjectURL(selected);
            setPreview(previewRef.current); setFile(selected); setAvatarError(""); setSaved(false);
          }} />
          <p className="avatar-hint">PNG или JPG, до 5 МБ</p>
        </div>
      </div>
      {avatarError && <p className="field-error" role="alert">{avatarError}</p>}
      <div className="field"><label htmlFor="profile-email">Email</label><input id="profile-email" value={profile.email} readOnly /></div>
      <div className="field">
        <label htmlFor="profile-name">Имя</label>
        <input id="profile-name" autoComplete="name" value={name} disabled={saving} aria-invalid={!!nameError} aria-describedby={nameError ? "profile-name-error" : undefined} onChange={(event) => { setName(event.target.value); setNameError(""); setSaved(false); }} />
        {nameError && <p id="profile-name-error" className="field-error" role="alert">{nameError}</p>}
      </div>
      {saveError && <p className="form-error" role="alert">{saveError}</p>}
      {saved && <p className="profile-saved" role="status">Изменения сохранены.</p>}
      <button className="button button-primary submit-button" type="submit" disabled={saving}>{saving ? "Сохраняем…" : "Сохранить изменения"}<span aria-hidden="true">↗</span></button>
    </form>
  );
}

export function ProfilePage() {
  const { session, retry } = useAuth();
  return (
    <div className="dashboard-shell">
      <header className="dashboard-header"><Brand /><Link className="back-link" href="/">← На главную</Link></header>
      <main className="dashboard-main profile-page">
        <div className="form-wrap profile-page-form">
          <div className="form-kicker">ВАШ АККАУНТ <span aria-hidden="true">✳</span></div>
          <h1>Ваш профиль<span className="accent">.</span></h1>
          <p className="form-intro">Здесь можно изменить имя и аватар.</p>
          {session.status === "authenticated" ? <ProfileForm tokens={session.tokens} /> : session.status === "loading" ? <p className="session-message" role="status">Проверяем вашу сессию…</p> : session.status === "error" ? <p className="form-error" role="alert">{session.message} <button className="inline-button" type="button" onClick={retry}>Повторить</button></p> : <p className="session-message">Чтобы посмотреть профиль, <Link className="profile-sign-in" href="/login">войдите в аккаунт</Link>.</p>}
        </div>
      </main>
      <footer className="home-footer"><span>© Apptime</span></footer>
    </div>
  );
}
