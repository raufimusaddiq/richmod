import { Suspense, useCallback, useEffect, useState } from "react";
import { get } from "./shared";
import { useRouter, useSearchParams } from "../router";
import { nextTabIndex } from "../lib/focusTrap";
import AppShell from "../components/AppShell";
import Overview from "./Overview";
import Reviews from "./Reviews";
import Jobs from "./Jobs";
import LLM from "./LLM";
import Logs from "./Logs";
import Households from "./Households";
import Users from "./Users";
import Audit from "./Audit";

const tabs = [
  ["overview", "Ringkasan"],
  ["reviews", "Tinjauan"],
  ["jobs", "Tugas"],
  ["llm", "Model AI"],
  ["logs", "Log"],
  ["households", "Keluarga"],
  ["users", "Pengguna"],
  ["audit", "Audit"],
];

export default function AdminPage() {
  return <Suspense fallback={<main className="loading" role="status" aria-live="polite">Memuat…</main>}><AdminConsole/></Suspense>;
}

function AdminConsole() {
  const router = useRouter(),
    params = useSearchParams(),
    tab = tabs.some(([key]) => key === params.get("tab"))
      ? params.get("tab")
      : "overview";
  const [me, setMe] = useState(null),
    [error, setError] = useState("");
  const [meError, setMeError] = useState("");
  const loadMe = useCallback(() => {
    setMeError("");
    get("/api/v1/auth/me")
      .then(setMe)
      .catch((err) => {
        if (err?.status === 401) location.href = "/";
        else setMeError("Sesi belum dapat diperiksa. Coba lagi.");
      });
  }, []);
  useEffect(() => { loadMe(); }, [loadMe]);
  useEffect(() => { setError(""); }, [tab]);
  useEffect(() => {
    const selected = document.getElementById(`admin-tab-${tab}`);
    const strip = selected?.parentElement;
    if (!strip) return;
    const reveal = () => {
      const bounds = strip.getBoundingClientRect();
      const active = selected.getBoundingClientRect();
      const delta = Math.min(0, active.left - bounds.left) || Math.max(0, active.right - bounds.right);
      if (delta) strip.scrollBy({ left: delta, behavior: "instant" });
    };
    const observer = new ResizeObserver(reveal);
    observer.observe(strip);
    observer.observe(selected);
    return () => observer.disconnect();
  }, [me, tab]);
  const select = (key) => { setError(""); router.replace(`/admin?tab=${key}`); };
  const tabKeys = (event, index) => {
    const next = nextTabIndex(event.key, index, tabs.length);
    if (next === null) return;
    event.preventDefault();
    const buttons = event.currentTarget.parentElement?.querySelectorAll('[role="tab"]');
    select(tabs[next][0]);
    buttons?.[next]?.focus();
  };
  if (!me) return meError
    ? <main className="loading" role="alert">{meError} <button className="secondary" onClick={loadMe}>Coba lagi</button></main>
    : <main className="loading" role="status" aria-live="polite">Memuat…</main>;
  return (
    <AppShell
      user={me}
      eyebrow="Administrasi"
      title="Operasional"
    >
      <p className="page-intro">
        Status layanan, tugas, dan keluarga. Isi keuangan keluarga tidak ditampilkan.
      </p>
      <nav className="family-admin-nav" aria-label="Navigasi admin">
        <div className="admin-tabs" data-slide data-slide-panel="#admin-panel" role="tablist" aria-label="Navigasi admin">
          {tabs.map(([key, label], index) => (
            <button
              key={key}
              role="tab"
              id={`admin-tab-${key}`}
              aria-controls="admin-panel"
              aria-selected={tab === key}
              tabIndex={tab === key ? 0 : -1}
              className={tab === key ? "active" : "secondary"}
              onKeyDown={(event) => tabKeys(event, index)}
              onClick={() => select(key)}
            >
              {label}
            </button>
          ))}
        </div>
      </nav>
      {error && <p className="notice error" role="alert">{error}</p>}
      <div role="tabpanel" id="admin-panel" className="family-plane" aria-labelledby={`admin-tab-${tab}`}>
        <AdminTab tab={tab} setError={setError} />
      </div>
    </AppShell>
  );
}

function AdminTab({ tab, setError }) {
  if (tab === "overview") return <Overview setError={setError} />;
  if (tab === "reviews") return <Reviews setError={setError} />;
  if (tab === "jobs") return <Jobs setError={setError} />;
  if (tab === "llm") return <LLM setError={setError} />;
  if (tab === "logs") return <Logs setError={setError} />;
  if (tab === "households") return <Households setError={setError} />;
  if (tab === "users") return <Users setError={setError} />;
  return <Audit setError={setError} />;
}
