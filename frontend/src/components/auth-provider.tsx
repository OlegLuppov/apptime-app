"use client";

import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { errorMessage, login, logout, refresh, register, SessionChangedError, setAccessToken, type Credentials, type Registration, type Tokens } from "@/lib/auth-api";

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

/** Restores and shares the session, coordinating session changes between tabs. */
export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [session, setSession] = useState<Session>({ status: "loading" });
  const generation = useRef(0);

  const acceptTokens = useCallback((tokens: Tokens | null) => {
    setAccessToken(tokens?.accessToken ?? null);
    setSession(tokens ? { status: "authenticated", tokens } : { status: "anonymous" });
  }, []);

  const restore = useCallback(async () => {
    const current = generation.current;
    try {
      const tokens = await refresh();
      if (current === generation.current) acceptTokens(tokens);
    } catch (error) {
      if (current === generation.current) { setAccessToken(null); setSession({ status: "error", message: errorMessage(error, "session") }); }
    }
  }, [acceptTokens]);

  useEffect(() => {
    let active = true;
    const current = generation.current;
    void refresh().then(
      (tokens) => { if (active && current === generation.current) acceptTokens(tokens); },
      (error) => { if (active && current === generation.current) { setAccessToken(null); setSession({ status: "error", message: errorMessage(error, "session") }); } },
    );
    return () => { active = false; };
  }, [acceptTokens]);

  useEffect(() => {
    if (typeof BroadcastChannel === "undefined") return;
    const channel = new BroadcastChannel("apptime-auth");
    channel.onmessage = (event) => {
      if (event.data === "logout") { generation.current++; acceptTokens(null); }
    };
    return () => channel.close();
  }, [acceptTokens]);

  useEffect(() => {
    if (session.status !== "authenticated") return;
    const refreshAt = session.tokens.expiresAt - 60_000;
    const timer = window.setTimeout(() => { void restore(); }, Math.max(0, refreshAt - Date.now()));
    const onFocus = () => { if (Date.now() >= refreshAt) void restore(); };
    window.addEventListener("focus", onFocus);
    return () => { window.clearTimeout(timer); window.removeEventListener("focus", onFocus); };
  }, [session, restore]);

  async function authenticate(operation: () => Promise<Tokens>) {
    const current = generation.current;
    let tokens = await operation();
    if (current !== generation.current) {
      // A different tab changed the session while the request was in flight.
      // The response may already have installed a new refresh cookie.
      const reconciliation = generation.current;
      const restored = await refresh();
      if (reconciliation !== generation.current || !restored) throw new SessionChangedError();
      tokens = restored;
    }
    generation.current++;
    acceptTokens(tokens);
  }

  async function signIn(credentials: Credentials) {
    await authenticate(() => login(credentials));
  }

  async function signUp(credentials: Registration) {
    await authenticate(() => register(credentials));
  }

  async function signOut() {
    await logout();
    generation.current++;
    acceptTokens(null);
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

/** Returns the current authentication context; requires an AuthProvider ancestor. */
export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext);
  if (!value) throw new Error("useAuth must be used within AuthProvider");
  return value;
}
