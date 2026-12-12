import { Link } from "./router";
import { useCallback, useEffect, useState } from "react";
import { ArrowRight, CalendarBlank, Camera, Plus, WarningCircle } from "@phosphor-icons/react";
import AppShell from "./components/AppShell";
import { ErrorNotice, Skeleton } from "./components/Feedback";
import { DashboardDailySpendingChart } from "./components/Charts";
import CategoryBars from "./components/CategoryBars";
import CountUp from "./components/CountUp";
import { useCategoryPalette } from "./components/CategoryPaletteProvider";
import { useInboxCounts } from "./components/InboxCountProvider";
import { useQuickRecord } from "./components/QuickRecordProvider";
import TransactionList from "./components/TransactionList";
import LoadingShell from "./components/LoadingShell";
import useAuth from "./components/useAuth";
import { dayLabel, elapsedDaily } from "./lib/chartData";
import { money, dateTime, amountTone } from "./lib/format";
import { cycleRangeLabel } from "./lib/cycleDates";
import { categoryColorMap } from "./lib/categoryColors";
import { comparisonLine, dayLedgerHref, homeState, spendingShare, toRupiahInt } from "./lib/home";
import LandingPage from "./components/LandingPage";
import NoHouseholdIntro from "./components/NoHouseholdIntro";

const sections = [
  ["ringkasan", "/api/v1/analytics/overview"],
  ["pengeluaran harian", "/api/v1/analytics/cycle/daily"],
  ["kategori", "/api/v1/analytics/categories?period=current_cycle"],
  ["transaksi terbaru", "/api/v1/transactions?limit=8&exclude_voided=true"],
  ["periode siklus", "/api/v1/analytics/cycle"],
  ["kekayaan", "/api/v1/wealth/snapshots/latest"],
];

const arrow = direction => (direction === "down" ? "▼" : direction === "up" ? "▲" : "•");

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

  const load = useCallback(async () => {
    if (!user || !user.household) return;
    setLoading(true);
    try {
      const responses = await Promise.all(sections.map(([, url]) => fetch(url)));
      const apply = {
        "ringkasan": setOverview,
        "pengeluaran harian": data => setCashflow(elapsedDaily(data.daily || [], data.daysElapsed)),
        "kategori": (data, response) => {
          setCategories(data);
          const h = name => response.headers.get(name);
          setCategoryWindow({ start: h("X-Window-Start"), end: h("X-Window-End") });
        },
        "transaksi terbaru": setTransactions,
        "periode siklus": setCycle,
        "kekayaan": setLatestWealth,
      };
      const failed = [];
      for (const [index, [name]] of sections.entries()) {
        try {
          if (!responses[index].ok) throw new Error();
          apply[name](await responses[index].json(), responses[index]);
        } catch { failed.push(name); }
      }
      setError(failed.length ? `Belum termuat: ${failed.join(", ")}. Bagian lain tetap ditampilkan.` : "");
    } catch { setError("Koneksi terputus saat memuat ringkasan."); } finally { setLoading(false); }
  }, [user]);

  useEffect(() => { load(); }, [load]);
  useEffect(() => { window.addEventListener("richmod:transaction-created", load); return () => window.removeEventListener("richmod:transaction-created", load); }, [load]);

  if (user === null) return <Loading />;
  if (user === false) return <LandingPage />;
  if (!user.household) return <NoHouseholdIntro user={user} />;
  const periodLabel = overview?.periodKind === "CURRENT_CYCLE" ? "siklus ini" : "bulan ini";
  const cycleName = cycle?.kind === "CURRENT_CYCLE" ? "Siklus gaji" : "Bulan kalender";
  const cycleDates = cycle ? cycleRangeLabel({ start: cycle.start, end: cycle.end, active: cycle.kind === "CURRENT_CYCLE" }) : "Periode belum tersedia";
  const wealthDate = latestWealth?.observedAt ? dateTime(latestWealth.observedAt) : null;
  const wealthItems = latestWealth?.items || [];
  const wealthAssetCount = wealthItems.filter(item => item.side === "ASSET").length;
  const wealthLiabilityCount = wealthItems.filter(item => item.side === "LIABILITY").length;
  const state = homeState(overview, transactions);
  const comparison = comparisonLine(overview);
  const share = spendingShare(overview);
  const categoryColors = categoryColorMap(categories, palette).colors;
  const owner = user?.household?.role === "OWNER";
  const compare = comparison && <span className={`home-compare ${comparison.direction}`}>{arrow(comparison.direction)} {comparison.direction !== "same" && <b>{money(comparison.amount)}</b>} {comparison.text}</span>;
  const wealthCard = <Link className="surface home-card overview-wealth" href={latestWealth?.id ? `/wealth?snapshotId=${latestWealth.id}` : "/wealth"}><div><span className="eyebrow">Posisi kekayaan</span><h2>Kekayaan bersih</h2></div><strong>{latestWealth ? <CountUp text={money(latestWealth.netWorthIdr)}/> : "—"}</strong>{latestWealth && <div className="wealth-account-list" aria-label="Ringkasan aset dan kewajiban"><div className="wealth-account-row"><div><b>Total aset</b><small>{wealthAssetCount} akun</small></div><strong className={amountTone(latestWealth.assetTotalIdr)}><CountUp text={money(latestWealth.assetTotalIdr)}/></strong></div><div className="wealth-account-row"><div><b>Total kewajiban</b><small>{wealthLiabilityCount} akun</small></div><strong className={amountTone(latestWealth.liabilityTotalIdr, true)}><CountUp text={money(latestWealth.liabilityTotalIdr)}/></strong></div></div>}<small>{wealthDate ? `Diamati ${wealthDate}` : "Kekayaan belum diinisialisasi"}</small><span className="overview-wealth-link">Buka Kekayaan <ArrowRight aria-hidden="true"/></span></Link>;
  return <AppShell ledger user={user} title="Keuangan keluarga">
    <ErrorNotice message={error} retry={load}/>
    {owner && actionCount > 0 && <Link className="home-notice" href="/household?tab=sumber#tindakan"><WarningCircle aria-hidden="true" weight="fill"/><span>{actionCount} langkah setup atau pemrosesan butuh perhatian</span><strong>Buka <ArrowRight aria-hidden="true"/></strong></Link>}
    {loading && <Skeleton label="Memuat ringkasan keuangan"/>}
    {!loading && state === "empty" && <>
      <section className="surface home-hero home-welcome" aria-labelledby="home-welcome-title">
        <span className="eyebrow">Selamat datang</span>
        <h2 id="home-welcome-title">Mulai catat keuangan keluarga</h2>
        <p>Catat satu transaksi atau foto struk, slip gaji, dan bukti transfer. Ringkasan siklus muncul di sini begitu ada data.</p>
        <div className="home-hero-actions"><button type="button" onClick={() => openQuickRecord()}><Plus aria-hidden="true"/> Catat transaksi pertama</button><button type="button" className="secondary" onClick={() => openQuickRecord({ mode: "photo" })}><Camera aria-hidden="true"/> Foto bukti</button></div>
      </section>
      <section className="overview-lower home-lower-single">{wealthCard}</section>
    </>}
    {!loading && state !== "empty" && <>
    {overview && <section className="surface home-hero home-balance" aria-labelledby="overview-cashflow-title">
      <div className="home-balance-summary">
      <header className="home-hero-head">
        <h2 id="overview-cashflow-title">{state === "expenses-only" ? `Pengeluaran ${periodLabel}` : `Sisa ${periodLabel}`}</h2>
      </header>
      {state === "expenses-only"
        ? <div className="home-hero-main">
          <strong className="home-hero-amount"><CountUp text={money(overview?.expense)}/></strong>
          {comparison && <p className="home-share-label">{compare}</p>}
          <p className="home-hero-prompt">Belum ada pemasukan tercatat {periodLabel}. Catat gaji atau pemasukan lain supaya sisa uang terlihat.</p>
          <div className="home-hero-actions"><button type="button" onClick={() => openQuickRecord()}><Plus aria-hidden="true"/> Catat pemasukan</button></div>
        </div>
        : <div className="home-hero-main">
            <strong className="home-hero-amount"><CountUp text={money(overview.netCashflow)}/></strong>
            {toRupiahInt(overview.income) > 0n && <>
              <div className="home-share" aria-hidden="true"><span key={share} style={{ width: `${share}%` }}/></div>
              <p className="home-share-label">{toRupiahInt(overview.expense) > toRupiahInt(overview.income) ? "Pengeluaran melebihi pemasukan" : `Pengeluaran ${share}% dari pemasukan`}</p>
            </>}
            {comparison && <p className="home-share-label">{compare}</p>}
          </div>}
      </div>
      {state !== "expenses-only" && <dl className="home-figures">
        <div><dt>Pemasukan</dt><dd><CountUp text={money(overview.income)}/></dd></div>
        <div><dt>Pengeluaran</dt><dd><CountUp text={money(overview.expense)}/></dd></div>
        <div><dt>Sudah ditabung</dt><dd><CountUp text={money(overview.savingsAllocated)}/></dd></div>
        <div><dt>Belum dialokasikan</dt><dd><CountUp text={money(overview.unallocatedSurplus)}/></dd></div>
      </dl>}
      <Link className="home-period-link" href="/analytics">
        <CalendarBlank aria-hidden="true"/><span>{cycleName} · {cycleDates}</span>
        <b>Lihat laporan</b><ArrowRight aria-hidden="true"/>
      </Link>
    </section>}
    {overview?.reviewCount > 0 && <Link className="review-alert" href="/inbox?view=transactions"><WarningCircle aria-hidden="true" weight="fill"/><div><b>{overview.reviewCount} transaksi perlu ditinjau</b><small>Transaksi ini masuk laporan setelah kamu konfirmasi.</small></div><strong>Buka tinjauan <ArrowRight aria-hidden="true"/></strong></Link>}
    <div className="home-panels">
    <section className="overview-insights">
      <article className="surface home-card overview-trend">
        <div className="section-title"><h2>Pengeluaran harian</h2></div>
        <DashboardDailySpendingChart items={cashflow}/>
        {cashflow.length > 0 && <details className="review-daily">
          <summary>Lihat nilai pengeluaran harian</summary>
          <div className="review-table-wrap" tabIndex={0} role="region" aria-label="Nilai pengeluaran harian, geser untuk semua kolom">
            <table>
              <caption className="visually-hidden">Pengeluaran bersih harian</caption>
              <thead><tr><th scope="col">Tanggal</th><th scope="col">Pengeluaran</th><th scope="col">Pengembalian dana</th></tr></thead>
              <tbody>{cashflow.map(item => <tr key={item.period}>
                <th scope="row">{Number(item.expense) > 0 ? <Link href={dayLedgerHref(item.period)}>{dayLabel(item.period)}</Link> : dayLabel(item.period)}</th>
                <td data-label="Pengeluaran">{money(item.expense)}</td>
                <td data-label="Pengembalian dana">{money(item.refund)}</td>
              </tr>)}</tbody>
            </table>
          </div>
        </details>}
      </article>
      <article className="surface home-card overview-categories">
        <div className="section-title"><h2>Pengeluaran per kategori</h2></div>
        <CategoryBars items={categories} window={categoryWindow} palette={palette}/>
      </article>
    </section>
    <section className="overview-lower">
      <article className="surface home-card overview-activity">
        <div className="section-title"><h2>Transaksi terbaru</h2><Link href="/transactions">Lihat semua <ArrowRight aria-hidden="true"/></Link></div>
        <TransactionList compact items={transactions.slice(0, 8)} categoryColors={categoryColors}/>
      </article>
      {wealthCard}
    </section>
    </div></>}
  </AppShell>;
}

function Loading() { return <LoadingShell />; }
