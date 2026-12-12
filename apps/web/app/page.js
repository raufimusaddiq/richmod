import { Link } from "./router";
import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowRight, CalendarBlank, CaretRight, WarningCircle } from "@phosphor-icons/react";
import AppShell from "./components/AppShell";
import { ErrorNotice, Skeleton } from "./components/Feedback";
import { useCategoryPalette } from "./components/CategoryPaletteProvider";
import { useInboxCounts } from "./components/InboxCountProvider";
import { useQuickRecord } from "./components/QuickRecordProvider";
import LoadingShell from "./components/LoadingShell";
import useAuth from "./components/useAuth";
import { elapsedDaily } from "./lib/chartData";
import { money } from "./lib/format";
import { inclusiveEnd } from "./lib/cycleDates";
import { categoryColorMap } from "./lib/categoryColors";
import { comparisonLine, homeState, toRupiahInt } from "./lib/home";
import LandingPage from "./components/LandingPage";
import NoHouseholdIntro from "./components/NoHouseholdIntro";
import HomeBalance from "./components/HomeBalance";
import HomeChart from "./components/HomeChart";
import HomeExpenses from "./components/HomeExpenses";
import HomeLatest from "./components/HomeLatest";
import HomeChecks from "./components/HomeChecks";
import HomeWealth from "./components/HomeWealth";
import HomeWelcome from "./components/HomeWelcome";

const sections = [
  ["ringkasan", "/api/v1/analytics/overview"],
  ["pengeluaran harian", "/api/v1/analytics/cycle/daily"],
  ["kategori", "/api/v1/analytics/categories?period=current_cycle"],
  ["transaksi terbaru", "/api/v1/transactions?limit=8&exclude_voided=true"],
  ["periode siklus", "/api/v1/analytics/cycle"],
  ["kekayaan", "/api/v1/wealth/snapshots/latest"],
];

const arrow = direction => (direction === "down" ? "▼" : direction === "up" ? "▲" : "•");

function todayLabel() {
  return new Date().toLocaleDateString("id-ID", { timeZone: "Asia/Jakarta", weekday: "long", day: "numeric", month: "long", year: "numeric" });
}

function jakartaToday() {
  return new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Jakarta", year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date());
}

function daysInclusive(start, endInclusive) {
  if (!start || !endInclusive) return 0;
  const a = Date.parse(`${start}T00:00:00Z`), b = Date.parse(`${endInclusive}T00:00:00Z`);
  if (Number.isNaN(a) || Number.isNaN(b)) return 0;
  return Math.max(0, Math.round((b - a) / 86400000) + 1);
}

function formatLong(value) {
  if (!value) return "";
  const date = new Date(`${value}T00:00:00+07:00`);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString("id-ID", { timeZone: "Asia/Jakarta", day: "numeric", month: "long", year: "numeric" });
}

export default function Home() {
  const user = useAuth(false);
  const palette = useCategoryPalette();
  const { open: openQuickRecord } = useQuickRecord();
  const { actionCount = 0 } = useInboxCounts();
  const [overview, setOverview] = useState(null);
  const [cashflow, setCashflow] = useState([]);
  const [categories, setCategories] = useState([]);
  const [categoryWindow, setCategoryWindow] = useState(null);
  const [transactions, setTransactions] = useState([]);
  const [latestWealth, setLatestWealth] = useState(null);
  const [cycle, setCycle] = useState(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [failedSections, setFailedSections] = useState([]);
  const loadRef = useRef(0);

  const load = useCallback(async () => {
    if (!user || !user.household) return;
    const ticket = ++loadRef.current;
    setLoading(true);
    try {
      const responses = await Promise.all(sections.map(([, url]) => fetch(url)));
      const apply = {
        "ringkasan": setOverview,
        "pengeluaran harian": data => setCashflow(elapsedDaily(data.daily || [], data.daysElapsed)),
        "kategori": (data, response) => {
          setCategories(data);
          const h = name => response.headers.get(name);
          const start = h("X-Window-Start"), end = h("X-Window-End");
          setCategoryWindow(start || end ? { start, end } : null);
        },
        "transaksi terbaru": setTransactions,
        "periode siklus": setCycle,
        "kekayaan": setLatestWealth,
      };
      const failed = [];
      const parsed = [];
      for (const [index, [name]] of sections.entries()) {
        if (ticket !== loadRef.current) return;
        try {
          if (!responses[index].ok) throw new Error();
          parsed.push([name, await responses[index].json(), responses[index]]);
        } catch { failed.push(name); }
      }
      if (ticket !== loadRef.current) return;
      for (const [name, data, response] of parsed) apply[name](data, response);
      const invalidate = {
        "ringkasan": () => setOverview(null),
        "pengeluaran harian": () => setCashflow([]),
        "kategori": () => { setCategories([]); setCategoryWindow(null); },
        "transaksi terbaru": () => setTransactions([]),
        "periode siklus": () => setCycle(null),
        "kekayaan": () => setLatestWealth(null),
      };
      for (const name of failed) invalidate[name]?.();
      setFailedSections(failed);
      setError(failed.length ? `Belum termuat: ${failed.join(", ")}. Bagian lain tetap ditampilkan.` : "");
    } catch {
      if (ticket === loadRef.current) {
        setOverview(null); setCashflow([]); setCategories([]); setCategoryWindow(null); setTransactions([]); setCycle(null); setLatestWealth(null);
        setFailedSections(sections.map(([name]) => name)); setError("Koneksi terputus saat memuat ringkasan.");
      }
    } finally {
      if (ticket === loadRef.current) setLoading(false);
    }
  }, [user]);

  useEffect(() => { load(); }, [load]);
  useEffect(() => {
    const refresh = () => { void load(); };
    window.addEventListener("richmod:transaction-created", refresh);
    return () => window.removeEventListener("richmod:transaction-created", refresh);
  }, [load]);
  useEffect(() => () => { loadRef.current += 1; }, []);

  if (user === null) return <LoadingShell />;
  if (user === false) return <LandingPage />;
  if (!user.household) return <NoHouseholdIntro user={user} />;

  const failedOverview = failedSections.includes("ringkasan");
  const overviewFailed = failedOverview ? null : overview;
  const periodLabel = overviewFailed?.periodKind === "CURRENT_CYCLE" ? "siklus ini" : "bulan ini";
  const endInclusive = cycle?.end ? inclusiveEnd(cycle.end) : "";
  const isCalendarMonth = overviewFailed?.periodKind === "CALENDAR_MONTH" || cycle?.kind === "CALENDAR_MONTH";
  const calendarStart = overviewFailed?.periodStart || overviewFailed?.period || cycle?.start || "";
  const calendarMonth = calendarStart ? calendarStart.slice(0, 7) : "";
  const validCycleStart = cycle?.start && /^\d{4}-\d{2}-\d{2}$/.test(cycle.start) && !Number.isNaN(Date.parse(`${cycle.start}T00:00:00Z`)) ? cycle.start : "";
  const periodHref = isCalendarMonth && calendarMonth ? `/analytics?view=calendar&from=${calendarMonth}&to=${calendarMonth}` : validCycleStart ? `/analytics?view=cycle&cycle=${validCycleStart}` : "/analytics?view=cycle";
  const periodRangeText = !validCycleStart ? "Lihat periode di Pola" : cycle?.open || !endInclusive ? `Sejak ${formatLong(validCycleStart)}` : `${formatLong(validCycleStart)} sampai ${formatLong(endInclusive)}`;
  const state = failedOverview ? "normal" : homeState(overviewFailed, failedSections.includes("transaksi terbaru") ? [] : transactions);
  const comparison = comparisonLine(overviewFailed);
  const categoryColors = categoryColorMap(categories, palette).colors;
  const owner = user?.household?.role === "OWNER";
  const compare = comparison && <p className={`home-compare home-open-compare ${comparison.direction}`}>{arrow(comparison.direction)} {comparison.direction !== "same" && <b>{money(comparison.amount)}</b>} {comparison.text}</p>;

  const remaining = overviewFailed?.unallocatedSurplus != null ? overviewFailed.unallocatedSurplus : overviewFailed ? (toRupiahInt(overviewFailed.income) - toRupiahInt(overviewFailed.savingsAllocated) - toRupiahInt(overviewFailed.expense)).toString() : "0";
  const dailyEstimate = (() => {
    if (!overviewFailed || overviewFailed.periodKind !== "CURRENT_CYCLE") return null;
    if (overviewFailed.unallocatedSurplus == null) return null;
    if (failedSections.includes("ringkasan") || failedSections.includes("periode siklus")) return null;
    if (!cycle || cycle.kind !== "CURRENT_CYCLE" || cycle.open) return null;
    if (!validCycleStart || !endInclusive) return null;
    const overviewStart = overviewFailed.periodStart || overviewFailed.period || null;
    const overviewEnd = overviewFailed.periodEnd || null;
    if (!overviewStart || overviewStart !== cycle.start) return null;
    if (!overviewEnd || overviewEnd !== cycle.end) return null;
    const today = jakartaToday();
    if (today < cycle.start) return null;
    if (today > endInclusive) return null;
    const daysLeft = daysInclusive(today, endInclusive);
    if (!daysLeft) return null;
    const remainingBig = toRupiahInt(overviewFailed.unallocatedSurplus);
    if (remainingBig <= 0n) return null;
    return { amount: (remainingBig / BigInt(daysLeft)).toString(), days: daysLeft };
  })();

  const todayId = todayLabel();
  const periodMeta = <div className="home-meta"><Link className="home-period-chip" href={periodHref} aria-label={`Periode ${periodRangeText}. Buka di Pola.`}><CalendarBlank aria-hidden="true"/><span>{periodRangeText}</span><CaretRight aria-hidden="true"/></Link></div>;

  return <AppShell user={user} title={todayId} actions={periodMeta}>
    <div className="home-page">
      <ErrorNotice message={error} retry={load}/>
      {owner && actionCount > 0 && <Link className="home-notice-open" href="/household?tab=sumber#tindakan"><WarningCircle aria-hidden="true" weight="fill"/><span>{actionCount} hal di bagian Pengaturan butuh perhatian</span><strong>Buka <ArrowRight aria-hidden="true"/></strong></Link>}
      {loading && <Skeleton label="Memuat ringkasan keuangan"/>}
      {!loading && state === "empty" && <div className="home-open home-open-single">
        <section className="home-open-cell" aria-labelledby="home-welcome-title">
          <HomeWelcome onRecord={() => openQuickRecord()} onPhoto={() => openQuickRecord({ mode: "photo" })}/>
        </section>
        <section className="home-open-cell" aria-labelledby="home-wealth-title">
          <div className="home-cell-head no-link"><h2 id="home-wealth-title">Posisi kekayaan</h2></div>
          <HomeWealth latestWealth={latestWealth}/>
        </section>
      </div>}
      {!loading && state !== "empty" && <>
        <div className="home-open">
          <section className="home-open-cell" aria-labelledby="home-balance-title">
            <HomeBalance overview={overviewFailed} periodLabel={periodLabel} remaining={remaining} dailyEstimate={dailyEstimate} expensesOnly={state === "expenses-only"} onRecord={() => openQuickRecord()} chart={<HomeChart items={cashflow} overview={overviewFailed} failed={failedSections.includes("pengeluaran harian")}/>}/>
          </section>
          <section className="home-open-cell" aria-labelledby="home-expenses-title">
            <HomeExpenses overview={overviewFailed} compare={compare} categories={categories} categoryWindow={categoryWindow} palette={palette} failed={failedSections.includes("kategori")}/>
          </section>
          <section className="home-open-cell home-open-cell-lower" aria-labelledby="home-latest-title">
            <HomeLatest transactions={transactions} categoryColors={categoryColors} failed={failedSections.includes("transaksi terbaru")}/>
          </section>
          <section className="home-open-cell home-open-cell-lower" aria-labelledby="home-checks-title">
            <HomeChecks overview={overviewFailed} transactions={transactions} failed={failedOverview}/>
          </section>
        </div>
        <details className="home-wealth-disclosure">
          <summary id="home-wealth-title">Posisi kekayaan</summary>
          <HomeWealth latestWealth={latestWealth}/>
        </details>
      </>}
    </div>
  </AppShell>;
}
