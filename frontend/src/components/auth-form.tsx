"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState, type FormEvent } from "react";
import { useAuth } from "@/components/auth-provider";
import { Brand } from "@/components/brand";
import { errorMessage, validateCredentials, type Registration } from "@/lib/auth-api";

/** Renders the login or registration form for the requested mode. */
export function AuthForm({ mode }: { mode: "login" | "register" }) {
  const isRegister = mode === "register";
  const { session, signIn, signUp, retry } = useAuth();
  const router = useRouter();
  const [values, setValues] = useState<Registration>({ email: "", name: "", password: "" });
  const [errors, setErrors] = useState<Partial<Record<keyof Registration, string>>>({});
  const [formError, setFormError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [showPassword, setShowPassword] = useState(false);

  useEffect(() => { if (session.status === "authenticated") router.replace("/"); }, [session.status, router]);

  function update(field: keyof Registration, value: string) {
    setValues((current) => ({ ...current, [field]: value }));
    setErrors((current) => ({ ...current, [field]: undefined }));
    setFormError("");
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submitting) return;
    const validationErrors = validateCredentials(mode, values);
    setErrors(validationErrors);
    if (Object.keys(validationErrors).length) return;
    setSubmitting(true);
    setFormError("");
    try {
      if (isRegister) await signUp({ email: values.email.trim(), name: values.name.trim(), password: values.password });
      else await signIn({ email: values.email.trim(), password: values.password });
      router.replace("/");
    } catch (error) {
      setFormError(errorMessage(error, mode));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="auth-page">
      <aside className="auth-aside">
        <Brand />
        <div className="aside-content"><div className="eyebrow aside-eyebrow"><span className="eyebrow-dot" /> ВАШЕ ПРОСТРАНСТВО</div><h2>Хорошее начало<br /><em>меняет всё.</em></h2><p>Немного пространства для того, что действительно важно.</p></div>
        <div className="aside-art" aria-hidden="true"><div className="aside-orbit orbit-one" /><div className="aside-orbit orbit-two" /><div className="aside-star">✳</div></div>
        <div className="aside-footer"><span>© Apptime</span><span>СОЗДАНО ДЛЯ ВАС ↗</span></div>
      </aside>
      <main className="auth-main">
        <header className="auth-header"><div className="mobile-brand"><Brand /></div><Link href="/" className="back-link"><span aria-hidden="true">←</span> На главную</Link></header>
        <div className="form-wrap">
          <span className="form-kicker">{isRegister ? "НАЧНЁМ ЗНАКОМСТВО" : "С ВОЗВРАЩЕНИЕМ"} <span>✳</span></span>
          <h1>{isRegister ? "Создать аккаунт" : "Войти в аккаунт"}<span className="accent">.</span></h1>
          <p className="form-intro">{isRegister ? "Всего несколько деталей — и всё готово." : "Рады видеть вас снова. Продолжим?"}</p>
          {session.status === "loading" || session.status === "authenticated" ? <p className="session-message" role="status">Проверяем вашу сессию…</p> : session.status === "error" ? <div className="form-error" role="alert">{session.message} <button className="inline-button" type="button" onClick={retry}>Повторить</button></div> : (
            <form noValidate onSubmit={submit}>
              {isRegister && <div className="field"><label htmlFor="name">Имя</label><input id="name" name="name" autoComplete="name" placeholder="Как к вам обращаться?" value={values.name} onChange={(event) => update("name", event.target.value)} aria-invalid={!!errors.name} aria-describedby={errors.name ? "name-error" : undefined} />{errors.name && <p className="field-error" id="name-error">{errors.name}</p>}</div>}
              <div className="field"><label htmlFor="email">Email</label><input id="email" name="email" type="email" autoComplete="email" placeholder="you@example.com" value={values.email} onChange={(event) => update("email", event.target.value)} aria-invalid={!!errors.email} aria-describedby={errors.email ? "email-error" : undefined} />{errors.email && <p className="field-error" id="email-error">{errors.email}</p>}</div>
              <div className="field"><label htmlFor="password">Пароль</label><div className="password-input"><input id="password" name="password" type={showPassword ? "text" : "password"} autoComplete={isRegister ? "new-password" : "current-password"} placeholder={isRegister ? "Не менее 8 байт" : "Введите пароль"} value={values.password} onChange={(event) => update("password", event.target.value)} aria-invalid={!!errors.password} aria-describedby={errors.password ? "password-error" : undefined} /><button type="button" onClick={() => setShowPassword((show) => !show)} aria-label={showPassword ? "Скрыть пароль" : "Показать пароль"} aria-pressed={showPassword}>{showPassword ? "СКРЫТЬ" : "ПОКАЗАТЬ"}</button></div>{errors.password && <p className="field-error" id="password-error">{errors.password}</p>}</div>
              {formError && <div className="form-error" role="alert">{formError}</div>}
              <button className="button button-primary submit-button" type="submit" disabled={submitting}>{submitting ? "Подождите…" : isRegister ? "Создать аккаунт" : "Войти"}<span aria-hidden="true">↗</span></button>
            </form>
          )}
          <div className="form-switch">{isRegister ? "Уже есть аккаунт?" : "Впервые здесь?"} <Link href={isRegister ? "/login" : "/register"}>{isRegister ? "Войти" : "Создать аккаунт"} <span aria-hidden="true">↗</span></Link></div>
        </div>
        <footer className="auth-bottom"><span>ВАШЕ ВРЕМЯ. ВАШИ ПРАВИЛА.</span><span>APPTIME / 01</span></footer>
      </main>
    </div>
  );
}
