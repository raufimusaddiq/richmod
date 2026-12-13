import { createContext, useCallback, useContext, useEffect, useState } from "react";

const AuthContext = createContext({ user: null, loaded: false, reload: async () => {} });

const retryDelay = attempt => Math.min(30000, 2000 * 2 ** attempt);

export default function AuthProvider({ children }) {
  const [user, setUser] = useState(null);
  const [loaded, setLoaded] = useState(false);
  const [unavailable, setUnavailable] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [family, setFamily] = useState(null);
  const householdId = user?.household?.id;

  useEffect(() => {
    if (!householdId) {
      setFamily(null);
      return;
    }
    const controller = new AbortController();
    async function loadFamily() {
      try {
        const response = await fetch("/api/v1/household", { signal: controller.signal });
        if (!response.ok) return;
        const data = await response.json();
        if (!controller.signal.aborted && data?.id === householdId) setFamily(data);
      } catch {
        if (!controller.signal.aborted) setFamily(null);
      }
    }
    loadFamily();
    return () => controller.abort();
  }, [householdId]);

  useEffect(() => {
    let active = true, timer = 0;

    async function load(attempt) {
      try {
        const response = await fetch("/api/v1/auth/me");
        if (!active) return;
        if (response.status === 401) { setUser(false); setUnavailable(false); setLoaded(true); return; }
        if (!response.ok) throw new Error(`auth ${response.status}`);
        const next = await response.json();
        if (!active) return;
        setUser(next); setUnavailable(false); setLoaded(true);
      } catch {
        if (!active) return;
        setUnavailable(true);
        timer = window.setTimeout(() => load(attempt + 1), retryDelay(attempt));
      }
    }

    load(0);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [attempt]);

  const reload = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/auth/me");
      if (response.status === 401) { setUser(false); return; }
      if (response.ok) setUser(await response.json());
    } catch {
    }
  }, []);

  if (unavailable && !loaded) {
    return (
      <main className="loading" role="alert">
        <p>Sesi belum dapat diperiksa. Periksa koneksi, lalu coba lagi.</p>
        <button className="secondary" onClick={() => { setUnavailable(false); setAttempt(count => count + 1); }}>Coba lagi</button>
      </main>
    );
  }

  return (
    <AuthContext.Provider value={{ user, loaded, unavailable, reload, family: family?.id === householdId ? family : null }}>
      {children}
    </AuthContext.Provider>
  );
}

export function useAuthContext() {
  return useContext(AuthContext);
}
