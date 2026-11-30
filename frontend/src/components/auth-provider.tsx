"use client";

import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { errorMessage, login, logout, refresh, register, type Credentials, type Registration, type Tokens } from "@/lib/auth-api";

type Session =
  | { status: "loading" }
  | { status: "anonymous" }
  | { status: "authenticated"; tokens: Tokens }
  | { status: "error"; message: string };

type AuthContextValue = {
  session: Session;
  signIn: (credentials: Credentials) => Promise<void>;
  signUp: (credentials: Registration) => Promise<void>;
  signOut: () => Promise<void>;
  retry: () => void;
};

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [session, setSession] = useState<Session>({ status: "loading" });
  const generation = useRef(0);

  const restore = useCallback(async () => {
    const current = generation.current;
    try {
      const tokens = await refresh();
      if (current === generation.current) setSession(tokens ? { status: "authenticated", tokens } : { status: "anonymous" });
    } catch (error) {
      if (current === generation.current) setSession({ status: "error", message: errorMessage(error, "session") });
    }
  }, []);

  useEffect(() => {
    let active = true;
    const current = generation.current;
    void refresh().then(
      (tokens) => { if (active && current === generation.current) setSession(tokens ? { status: "authenticated", tokens } : { status: "anonymous" }); },
      (error) => { if (active && current === generation.current) setSession({ status: "error", message: errorMessage(error, "session") }); },
    );
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (typeof BroadcastChannel === "undefined") return;
    const channel = new BroadcastChannel("apptime-auth");
    channel.onmessage = (event) => {
      if (event.data === "logout") { generation.current++; setSession({ status: "anonymous" }); }
    };
    return () => channel.close();
  }, []);

  useEffect(() => {
    if (session.status !== "authenticated") return;
    const refreshAt = session.tokens.expiresAt - 60_000;
    const timer = window.setTimeout(() => { void restore(); }, Math.max(0, refreshAt - Date.now()));
    const onFocus = () => { if (Date.now() >= refreshAt) void restore(); };
    window.addEventListener("focus", onFocus);
    return () => { window.clearTimeout(timer); window.removeEventListener("focus", onFocus); };
  }, [session, restore]);

  async function signIn(credentials: Credentials) {
    const tokens = await login(credentials);
    setSession({ status: "authenticated", tokens });
  }

  async function signUp(credentials: Registration) {
    const tokens = await register(credentials);
    setSession({ status: "authenticated", tokens });
  }

  async function signOut() {
    await logout();
    generation.current++;
    setSession({ status: "anonymous" });
    if (typeof BroadcastChannel !== "undefined") {
      const channel = new BroadcastChannel("apptime-auth");
      channel.postMessage("logout");
      channel.close();
    }
  }

  function retry() {
    setSession({ status: "loading" });
    void restore();
  }

  return <AuthContext.Provider value={{ session, signIn, signUp, signOut, retry }}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext);
  if (!value) throw new Error("useAuth must be used within AuthProvider");
  return value;
}
