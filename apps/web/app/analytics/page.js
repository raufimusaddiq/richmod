import { Suspense, useCallback, useEffect, useRef, useState } from "react";
import { CalendarBlank, CaretDown, CaretLeft, CaretRight, Minus, Plus, WarningCircle } from "@phosphor-icons/react";
import { usePathname, useSearchParams } from "../router";
import AppShell from "../components/AppShell";
import { useCategoryPalette } from "../components/CategoryPaletteProvider";
import { ErrorNotice, Skeleton } from "../components/Feedback";
import Presence from "../components/Presence";
import InsightCard from "../components/InsightCard";
import CycleDecisions from "../components/CycleDecisions";
import useAuth from "../components/useAuth";
import { dayLabel } from "../lib/chartData";
import { adjacentCycles, provisionalDays } from "../lib/cycleLedger";
import { cycleLabel, inclusiveEnd, readReviewSelection, selectionHref, splitDataQuality } from "../lib/cycleReview";
import { formatDay, inclusiveEnd as cycleInclusiveEnd } from "../lib/cycleDates";
import { categoryKey } from "../lib/cycleWhere";
import { pollInsight, selectCycleInsight } from "../lib/insightData";
import { MeetingActions, MeetingNav, HouseholdSection, MerchantCard } from "./CycleSections";
import { CategoryDrawer, DailyCard, HistoryCard } from "./CycleWhere";
import CategoryTable, { CategoryComparison } from "./CategoryTable";
import { LastCycleCard, MoneyCell, MoneyBreakdown, NoticeStrip, PaceCard, QualityFooter } from "./CycleDashboard";
import { CycleDetails } from "./CycleDetails";
import { money } from "../lib/format";
import WealthWorkspace from "../wealth/WealthWorkspace";
import { CalendarRangeControls, CalendarReview } from "./CalendarReview";

const reportTabs = [["cycle", "Periode gaji"], ["calendar", "Kalender"], ["review", "Tinjau bersama"]];

function ReportSwitch({ selection, meeting, reviewOpen, choose }) {
  const refs = useRef({});
  const active = meeting || reviewOpen ? "review" : selection.view === "calendar" ? "calendar" : "cycle";
  const move = (event, index) => {
    const last = reportTabs.length - 1;
    const next = { ArrowRight: index === last ? 0 : index + 1, ArrowLeft: index === 0 ? last : index - 1, Home: 0, End: last }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    choose(reportTabs[next][0]);
    refs.current[reportTabs[next][0]]?.focus();
  };
  return <div className="report-switch" data-slide data-slide-panel="#laporan-panel" role="tablist" aria-label="Jenis laporan">
    {reportTabs.map(([id, label], index) => <button key={id} ref={node => { refs.current[id] = node; }} type="button" role="tab" id={`laporan-tab-${id}`} aria-selected={active === id} aria-controls="laporan-panel" tabIndex={active === id ? 0 : -1} onClick={() => choose(id)} onKeyDown={event => move(event, index)}>{label}</button>)}
  </div>;
}

function cycleOptionLabel(period) {
  const from = formatDay(period.start);
  if (!from) return "—";
  if (period.state === "ACTIVE" || !period.end) return `${from.replace(/\s+\d{4}$/, "")} – berjalan`;
  const to = formatDay(cycleInclusiveEnd(period.end));
  const fromYear = from.match(/\d{4}$/)?.[0];
  const toYear = to.match(/\d{4}$/)?.[0];
  if (!to) return "—";
  return fromYear === toYear ? `${from.replace(/\s+\d{4}$/, "")} – ${to}` : `${from} – ${to}`;
}

const periodDate = new Intl.DateTimeFormat("id-ID", { day: "numeric", month: "long", year: "numeric", timeZone: "Asia/Jakarta" });

function periodLabel(period) {
  if (!period?.start) return "Siklus berjalan";
  const start = periodDate.format(new Date(period.start));
  const last = inclusiveEnd(period.state === "ACTIVE" ? period.measuredUntil : period.end);
  if (!last) return `Sejak ${start}`;
  if (period.start === last) return start;
  return `${period.start.slice(0, 4) === last.slice(0, 4) ? start.slice(0, -5) : start} sampai ${periodDate.format(new Date(last))}`;
}

function CyclePicker({ selection, facts, navigate }) {
  const choose = cycle => navigate({ cycle, category: "", step: "" });
  return <div className="cycle-picker">
    <label className="cycle-selector"><span className="visually-hidden">Siklus yang ditinjau</span>
      <span className="period-display" aria-hidden="true"><CalendarBlank size={17}/><span>{periodLabel(facts?.period)}</span><CaretDown size={14}/></span>
      <select value={selection.cycle} onChange={event => choose(event.target.value)}>
        <option value="">Siklus berjalan</option>
        {selection.cycle && !facts?.cycles?.some(item => item.start === selection.cycle) && <option value={selection.cycle}>{dayLabel(selection.cycle)}</option>}
        {(facts?.cycles || []).map(period => <option key={period.start} value={period.start}>{cycleOptionLabel(period)}</option>)}
      </select>
    </label>
  </div>;
}

function ReviewPicker({ cycles, isClosed, onPick }) {
  const closed = (cycles || []).filter(item => item.state === "CLOSED");
  return <section className="review-picker" aria-labelledby="review-picker-title">
    <h2 id="review-picker-title" tabIndex={-1}>Pilih periode yang sudah berakhir</h2>
    <p className="review-description">Lihat sisa uang dan perubahan belanja, periksa catatan, lalu sepakati keputusan keluarga.</p>
    {isClosed ? <p className="review-description">Siklus ini sudah berakhir. Mulai tinjauan dari sini.</p> : null}
    {closed.length ? <ul className="review-picker-list">{closed.map(period => <li key={period.start}><button type="button" className="review-picker-row" onClick={() => onPick(period.start)} aria-label={`Mulai tinjauan ${cycleLabel(period)}`}><span>{cycleLabel(period)}</span><span aria-hidden="true">→</span></button></li>)}</ul> : <p className="empty compact">Belum ada siklus yang sudah berakhir untuk ditinjau bersama.</p>}
  </section>;
}

export default function AnalyticsPage() {
  return <Suspense fallback={<main className="loading" role="status">Memuat…</main>}><AnalyticsReview/></Suspense>;
}

function AnalyticsReview() {
  const user = useAuth();
  const palette = useCategoryPalette();
  const params = useSearchParams();
  const pathname = usePathname();
  const selection = readReviewSelection(params.toString(), String(pathname || "").replace(/\/$/, "") === "/wealth" ? "wealth" : "cycle");
  const [facts, setFacts] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [insight, setInsight] = useState(null);
  const [insightLoading, setInsightLoading] = useState(false);
  const [insightError, setInsightError] = useState("");
  const insightAbort = useRef(null);
  const [drafts, setDrafts] = useState({});
  const [decisionMeta, setDecisionMeta] = useState({ status: "loading", count: 0 });
  const [qualityOpenTrigger, setQualityOpenTrigger] = useState(0);
  const [updateSignal, setUpdateSignal] = useState(0);
  const trigger = useRef(null);
  const drawerPushed = useRef(false);
  const valueNav = useRef(false);
  const [valueUpdated, setValueUpdated] = useState(0);
  useEffect(() => {
    if (!facts || !valueNav.current) return;
    valueNav.current = false;
    setValueUpdated(value => value + 1);
  }, [facts]);

  useEffect(() => {
    if (!Object.values(drafts).some(body => body.trim())) return;
    const warn = event => { event.preventDefault(); event.returnValue = ""; };
    const guardLink = event => {
      const link = event.target.closest?.("a[href]");
      if (!link || event.ctrlKey || event.metaKey || event.shiftKey || link.target === "_blank") return;
      const url = new URL(link.href, window.location.href);
      if (url.pathname === "/analytics" && url.search === window.location.search && url.origin === window.location.origin) return;
      if (!window.confirm("Ada draf keputusan yang belum disimpan. Tinggalkan halaman?")) { event.preventDefault(); event.stopPropagation(); }
    };
    window.addEventListener("beforeunload", warn);
    document.addEventListener("click", guardLink, true);
    return () => { window.removeEventListener("beforeunload", warn); document.removeEventListener("click", guardLink, true); };
  }, [drafts]);

  const searchParams = new URLSearchParams(params.toString());
  const reviewOpen = Boolean(selection.step) || searchParams.get("tab") === "review";
  function navigate(change, { replace = false } = {}) {
    if ("cycle" in change) valueNav.current = true;
    window.history[replace ? "replaceState" : "pushState"](null, "", selectionHref({ ...selection, ...change }));
  }
  function navigateTab(id, change = {}) {
    const base = { ...selection, ...change };
    const params = new URLSearchParams({ view: id === "review" ? "cycle" : id });
    if (id === "calendar") {
      params.set("range", base.range || "6");
      if (base.from && base.to) { params.set("from", base.from); params.set("to", base.to); }
      if (base.cycle) params.set("cycle", base.cycle);
    } else {
      if (base.cycle) params.set("cycle", base.cycle);
      if (base.category) params.set("category", base.category);
      if (base.step) params.set("review", base.step);
    }
    if (id === "review") params.set("tab", "review");
    window.history.pushState(null, "", `/analytics?${params}`);
  }
  useEffect(() => { if (!selection.category) drawerPushed.current = false; }, [selection.category]);

  const loadedKey = useRef("");
  useEffect(() => {
    if (!user || selection.view !== "cycle") return;
    if (selection.cycle && loadedKey.current === `${selection.cycle}|${reload}`) { setLoading(false); setError(""); return; }
    const controller = new AbortController();
    setLoading(true); setError("");
    const query = new URLSearchParams();
    if (selection.cycle) query.set("cycle_start", selection.cycle);
    fetch(`/api/v1/analytics/cycle-review?${query}`, { signal: controller.signal, cache: "no-store" })
      .then(async response => {
        if (!response.ok) throw new Error(response.status === 404 ? "Siklus ini tidak ditemukan. Pilih siklus berjalan." : "Tinjauan siklus belum dapat dimuat. Coba lagi.");
        const result = await response.json();
        if (result?.version !== "cycle-review-v1" || !result.period || !result.cashflow || !result.spendingShape || !result.comparison?.expense || !result.wealth || !["daily", "cycles", "categoryChanges", "merchantDrivers", "memberAttribution", "savingsDestinations", "dataQuality"].every(key => Array.isArray(result[key]))) throw new Error("Data tinjauan belum dapat dibaca. Coba lagi.");
        if (selection.cycle && result.period.start !== selection.cycle) throw new Error("Data tinjauan belum dapat dibaca. Coba lagi.");
        if (controller.signal.aborted) return;
        setFacts(result);
        loadedKey.current = `${result.period.kind === "SALARY_CYCLE" ? result.period.start : selection.cycle}|${reload}`;
        if (!selection.cycle && result.period.kind === "SALARY_CYCLE") {
          const base = readReviewSelection(searchParams.toString());
          const href = selectionHref({ ...base, cycle: result.period.start });
          const keepReview = searchParams.get("tab") === "review";
          window.history.replaceState(null, "", `${href}${keepReview ? "&tab=review" : ""}${window.location.hash}`);
        }
      })
      .catch(err => { if (controller.signal.aborted || err.name === "AbortError") return; loadedKey.current = ""; setFacts(null); setError(err.message || "Koneksi terputus saat memuat tinjauan."); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [user, selection.view, selection.cycle, reload]);

  const requestedCycle = selection.cycle;
  const factsMatch = Boolean(facts) && (requestedCycle ? facts.period?.start === requestedCycle : facts.period?.kind !== "SALARY_CYCLE" || facts.period?.state === "ACTIVE");
  const staleCycle = Boolean(facts) && !factsMatch;
  const visibleFacts = factsMatch ? facts : null;
  const cycleStart = visibleFacts?.period?.kind === "SALARY_CYCLE" ? visibleFacts.period.start : "";
  const cycleEnd = visibleFacts?.period?.measuredUntil || "";
  const cycleState = visibleFacts?.period?.state || "";
  const loadInsights = useCallback(async signal => {
    const query = new URLSearchParams({ cycle_start: cycleStart });
    const response = await fetch(`/api/v1/insights?${query}`, { signal, cache: "no-store" });
    if (!response.ok) throw new Error("load");
    return response.json();
  }, [cycleStart]);

  useEffect(() => {
    insightAbort.current?.abort();
    setInsight(null); setInsightError(""); setInsightLoading(false);
    if (!user || selection.view !== "cycle" || !cycleStart) return;
    const controller = new AbortController();
    insightAbort.current = controller;
    loadInsights(controller.signal).then(async items => {
      const selected = selectCycleInsight(items, { start: cycleStart, measuredUntil: cycleEnd, state: cycleState });
      if (controller.signal.aborted) return;
      setInsight(selected);
      if (selected?.status === "PENDING") await pollInsight({ insightId: selected.id, load: loadInsights, onUpdate: setInsight, signal: controller.signal, cycle: { start: cycleStart, measuredUntil: cycleEnd, state: cycleState } });
    }).catch(err => {
      if (err.name !== "AbortError") setInsightError(err.message === "insight cutoff mismatch" ? "Pembahasan lama tidak cocok dengan rentang ini. Coba lagi nanti." : err.message === "insight polling timeout" ? "Pembahasan belum selesai. Periksa lagi nanti." : "Pembahasan belum dapat dimuat.");
    });
    return () => controller.abort();
  }, [user, selection.view, cycleStart, cycleEnd, cycleState, loadInsights]);

  async function generateInsight() {
    if (!cycleStart || insightLoading || staleCycle) return;
    insightAbort.current?.abort();
    const controller = new AbortController();
    insightAbort.current = controller;
    setInsightLoading(true); setInsightError("");
    try {
      const query = new URLSearchParams({ period: "cycle", cycle_start: cycleStart });
      const response = await fetch(`/api/v1/insights/generate?${query}`, { method: "POST", signal: controller.signal });
      if (!response.ok) throw new Error(response.status === 429 ? "insight rate limit" : response.status === 409 ? "insight pending cutoff" : response.status === 422 ? "insight insufficient data" : "generate");
      const requested = await response.json();
      await pollInsight({ insightId: requested.id, signal: controller.signal, onUpdate: setInsight, load: loadInsights, cycle: { start: cycleStart, measuredUntil: cycleEnd, state: cycleState } });
    } catch (err) {
      if (err.name !== "AbortError") setInsightError(err.message === "insight rate limit" ? "Batas satu pembahasan per jam. Coba lagi setelah jeda satu jam dari permintaan terakhir." : err.message === "insight pending cutoff" ? "Pembahasan sebelumnya masih diproses. Tunggu sampai selesai." : err.message === "insight insufficient data" ? "Data belum cukup lengkap untuk pembahasan. Selesaikan review dan kategori yang tertunda dulu." : err.message === "insight cutoff mismatch" ? "Pembahasan lama tidak cocok dengan rentang ini. Coba lagi nanti." : err.message === "insight polling timeout" ? "Pembahasan belum selesai. Periksa lagi nanti." : "Pembahasan belum dapat dibuat. Data dan bukti tetap tersedia.");
    } finally { if (!controller.signal.aborted) setInsightLoading(false); }
  }
  useEffect(() => () => insightAbort.current?.abort(), []);

  const meeting = selection.view === "cycle" && visibleFacts?.period.kind === "SALARY_CYCLE" && visibleFacts.period.state === "CLOSED" && Boolean(selection.step);
  const step = meeting ? selection.step : "";
  const reportMore = useRef(null);
  useEffect(() => {
    const reveal = () => {
      const target = document.getElementById(window.location.hash.slice(1));
      if (!target || !reportMore.current?.contains(target)) return;
      reportMore.current.open = true;
      if (target.matches("details")) target.open = true;
      target.scrollIntoView({ block: "start" });
    };
    reveal();
    window.addEventListener("hashchange", reveal);
    return () => window.removeEventListener("hashchange", reveal);
  }, [facts, step, selection.view]);
  useEffect(() => {
    if (!step) return;
    const targetId = { changes: "where", drivers: "where", "spending-shape": "daily" }[step] || step;
    document.getElementById(`${targetId}-title`)?.focus();
  }, [step, facts]);

  if (!user) return <main className="loading" role="status" aria-live="polite">Memuat…</main>;
  const selectedCategory = selection.category ? facts?.categoryChanges.find(item => categoryKey(item) === selection.category) : null;
  const chooseCategory = (category, element) => {
    trigger.current = element || null;
    drawerPushed.current = true;
    navigate({ category });
  };
  const closeCategory = () => {
    if (drawerPushed.current) { drawerPushed.current = false; window.history.back(); }
    else navigate({ category: "" }, { replace: true });
  };
  const refreshing = selection.view === "cycle" && loading && Boolean(facts);
  const chooseReport = id => {
    if (id === "review") {
      if (meeting) return;
      if (facts?.period.state === "CLOSED" && facts.period.kind === "SALARY_CYCLE") navigateTab("review", { step: "position" });
      else navigateTab("review", { step: "" });
      return;
    }
    if (id === "calendar") navigateTab("calendar", { step: "" });
    else navigateTab("cycle", { step: "" });
  };
  const startReview = start => navigateTab("review", { cycle: start, category: "", step: "position" });
  const wealthView = selection.view === "wealth";
  const { advisory: wealthNotices } = splitDataQuality(facts?.dataQuality);
  const days = facts?.spendingShape?.days ?? null;
  const adjacent = adjacentCycles(facts?.cycles, facts?.period?.start);
  const plannedDays = days && facts?.period?.state === "ACTIVE" ? provisionalDays(facts.period) : 0;
  const statusLine = facts
    ? facts.period.kind !== "SALARY_CYCLE"
      ? `Kalender${days ? ` · ${days} hari` : ""} · data s.d. ${dayLabel(inclusiveEnd(facts.period.measuredUntil))}`
      : facts.period.state === "ACTIVE"
        ? `Berjalan${days ? ` · hari ke-${days}` : ""}${plannedDays > (days || 0) ? ` dari ±${plannedDays}` : ""} · data s.d. ${dayLabel(inclusiveEnd(facts.period.measuredUntil))}`
        : `Ditutup${days ? ` · ${days} hari` : ""} · data s.d. ${dayLabel(inclusiveEnd(facts.period.measuredUntil))}`
    : "";

  const jumpToQuality = event => {
    if (meeting) {
      event.preventDefault();
      navigate({ step: "quality" });
      return;
    }
    if (reportMore.current) reportMore.current.open = true;
    setQualityOpenTrigger(count => count + 1);
  };

  const pageTitle = wealthView ? "Kekayaan" : "Pola keuangan";
  const pickerOnly = reviewOpen && !meeting && selection.view === "cycle";
  const reviewCycle = cycleState === "CLOSED" ? cycleStart : visibleFacts?.cycles?.find(item => item.state === "CLOSED")?.start;
  const actions = wealthView
    ? <button type="button" className="wealth-update-cta" aria-controls="wealth-snapshot" onClick={() => setUpdateSignal(value => value + 1)}>Perbarui saldo</button>
    : selection.view === "cycle" && !pickerOnly && <CyclePicker selection={selection} facts={facts} navigate={navigate}/>;
  return <AppShell user={user} title={pageTitle} actions={actions}>
    <div className="analytics-flow pola-flow">
      {wealthView ? <div className="analytics-panel" id="laporan-panel"><WealthWorkspace user={user} updateSignal={updateSignal}/></div> :
      <div id="laporan-panel" role="tabpanel" aria-labelledby={`laporan-tab-${meeting || reviewOpen ? "review" : selection.view === "calendar" ? "calendar" : "cycle"}`} className="cycle-review" data-meeting-step={step || undefined} data-stale={refreshing ? "true" : undefined} aria-busy={refreshing || undefined}>
      <div className="report-toolbar">
        <ReportSwitch selection={selection} meeting={meeting} reviewOpen={reviewOpen} choose={chooseReport}/>
        {!pickerOnly && selection.view === "cycle" && visibleFacts && !error && wealthNotices.length > 0 &&
          <a className="quality-chip" href={meeting ? selectionHref({ ...selection, step: "quality" }) : "#quality"} onClick={jumpToQuality}>
            <WarningCircle size={17} aria-hidden="true"/>{wealthNotices.length} perlu dilengkapi
          </a>}
      </div>
      {meeting && <div className="cycle-status" aria-live="polite"><strong>{statusLine}</strong></div>}
      {selection.view === "calendar" && <div className="range-controls"><CalendarRangeControls selection={selection} navigate={navigate}/></div>}
      {selection.view === "calendar" ? <CalendarReview selection={selection} palette={palette}/> : pickerOnly ? <>
        <ErrorNotice message={error} retry={() => setReload(value => value + 1)}/>
        {error && <button type="button" className="secondary" onClick={() => navigate({ cycle: "", category: "" })}>Siklus berjalan</button>}
        {loading && !facts && <Skeleton cards={3} rows={4}/>}
        {refreshing && <p className="ledger-loading" role="status">Memuat siklus…</p>}
        {visibleFacts && !error && <ReviewPicker cycles={visibleFacts.cycles} isClosed={visibleFacts.period.state === "CLOSED" && visibleFacts.period.kind === "SALARY_CYCLE"} onPick={startReview}/>}
      </> : <>
        <ErrorNotice message={error} retry={() => setReload(value => value + 1)}/>
        {error && <button type="button" className="secondary" onClick={() => navigate({ cycle: "", category: "" })}>Siklus berjalan</button>}
        {loading && !facts && <Skeleton cards={3} rows={4}/>}
        {refreshing && <p className="ledger-loading" role="status">Memuat siklus…</p>}
        {facts && !error && <div inert={staleCycle}>
          {meeting ? <MeetingNav step={step} navigate={navigate}/> : <NoticeStrip facts={facts}/>}
          {(!meeting || step === "position") && <div className="money-grid">
            <MoneyCell facts={facts} meeting={meeting}/>
            <MoneyBreakdown facts={facts} meeting={meeting} onOpenCategory={chooseCategory}/>
          </div>}
          {!meeting && <CategoryComparison facts={facts} selected={selection.category} select={chooseCategory} palette={palette}/>}
          {(step === "drivers" || step === "changes") && <CategoryTable facts={facts} step={step} selected={selection.category} select={chooseCategory} palette={palette}/>}
          {step === "drivers" && <MerchantCard facts={facts}/>}
          {step === "spending-shape" && <><DailyCard facts={facts} step={step}/><PaceCard facts={facts} step={step}/></>}
          {(!meeting || ["quality", "discussion", "decisions"].includes(step)) && <div className="review-stack surface card">
          {(!meeting || step === "discussion" || step === "decisions") && <section id="family-talk" className="review-section" aria-labelledby="family-talk-title">
            <details className="report-disclosure" open={step === "discussion" || step === "decisions" || Boolean(drafts[cycleStart]) || undefined}>
              <summary>
                <h2 id="family-talk-title" tabIndex={-1}>Keputusan keluarga</h2>
                <span className={meeting || drafts[cycleStart] ? undefined : "visually-hidden"}>{[
                  facts.memberAttribution.length ? `catatan ${facts.memberAttribution.length} pencatat` : "belum ada pencatat",
                  insightError ? "bahan pembahasan belum tersedia" : insightLoading || insight?.status === "PENDING" ? "bahan pembahasan diproses" : insight?.status === "SUCCEEDED" ? "bahan pembahasan tersedia" : "bahan pembahasan",
                  drafts[cycleStart] ? "draf keputusan belum disimpan" : !cycleStart ? "keputusan" : decisionMeta.status === "ready" ? `${decisionMeta.count} keputusan` : decisionMeta.status === "error" ? "keputusan belum tersedia" : "keputusan",
                ].join(" · ")}</span>
              </summary>
              <div className="report-disclosure-body family-talk-sections">
                {(!meeting || step === "discussion") && <section id="discussion" className="family-talk-part" aria-labelledby="discussion-title">
                  <h3 id="discussion-title" tabIndex={-1}>Bahan diskusi</h3>
                  <p>Pengeluaran mana yang ingin keluarga pertahankan atau ubah setelah gajian?</p>
                  <dl className="paired-rows">
                    <div><dt>Sisa setelah menabung</dt><dd>{money(facts.cashflow.unallocatedSurplus)}</dd></div>
                    <div><dt>Ditabung</dt><dd>{money(facts.cashflow.savingsAllocated)}</dd></div>
                  </dl>
                  <InsightCard insight={insight} cycle={facts.period} days={days} loading={insightLoading} error={insightError} canGenerate={Boolean(cycleStart)} onGenerate={generateInsight}/>
                </section>}
                {!meeting && <HouseholdSection members={facts.memberAttribution}/>}
                {cycleStart && (!meeting || step === "decisions") && <CycleDecisions key={cycleStart} cycleStart={cycleStart} closed={facts.period.state === "CLOSED"} range={cycleLabel(facts.period)} body={drafts[cycleStart] || ""} onBodyChange={body => setDrafts(current => ({ ...current, [cycleStart]: body }))} onSummary={setDecisionMeta}/>}
              </div>
            </details>
            {!meeting && reviewCycle && <button type="button" className="review-start" onClick={() => startReview(reviewCycle)}>{cycleState === "CLOSED" ? "Tinjau periode ini" : "Tinjau periode terakhir"}</button>}
          </section>}
          {step === "quality" && <QualityFooter facts={facts} step={step} openTrigger={qualityOpenTrigger}/>}
          </div>}
          {meeting ? <MeetingActions step={step} navigate={navigate}/> : <>
            <details className="report-more" ref={reportMore}>
              <summary aria-label="Rincian siklus" aria-describedby="cycle-detail-status">
                <span className="report-more-title">Rincian siklus</span>
                <span id="cycle-detail-status" className="report-more-status">{statusLine}</span>
                <span className="report-more-toggle" aria-hidden="true">
                  <span className="report-more-when-closed"><span>Buka</span><Plus size={16}/></span>
                  <span className="report-more-when-open"><span>Tutup</span><Minus size={16}/></span>
                </span>
              </summary>
              <div className="cycle-period-nav">
                <p className="cycle-period-label">{periodLabel(facts.period)}</p>
                {(adjacent.older || adjacent.newer) && <div className="cycle-nav-buttons">
                  <button type="button" className="cycle-nav-button" disabled={!adjacent.older} aria-label="Siklus sebelumnya" onClick={() => navigate({ cycle: adjacent.older, category: "", step: "" })}><CaretLeft size={18} aria-hidden="true"/></button>
                  <button type="button" className="cycle-nav-button" disabled={!adjacent.newer} aria-label="Siklus berikutnya" onClick={() => navigate({ cycle: adjacent.newer, category: "", step: "" })}><CaretRight size={18} aria-hidden="true"/></button>
                </div>}
              </div>
              <CycleDetails key={facts.period.start} facts={facts} step={step} updated={valueUpdated}/>
              <div className="cycle-rankings">
                <CategoryTable facts={facts} step={step} selected={selection.category} select={chooseCategory} palette={palette}/>
                <MerchantCard facts={facts}/>
              </div>
              <HistoryCard facts={facts} step={step} selectedCategory={selection.category} onSelect={start => navigate({ cycle: start, category: "", step: "" })} onSelectCategory={chooseCategory} palette={palette}/>
              <LastCycleCard facts={facts} meeting={false} onReviewPrevious={startReview}/>
              <QualityFooter facts={facts} step={step} openTrigger={qualityOpenTrigger}/>
            </details>
          </>}
          <Presence show={selectedCategory && (!meeting || step === "drivers" || step === "changes")}>{() => <CategoryDrawer item={selectedCategory} facts={facts} period={{ ...facts.period, reviewStep: step }} close={closeCategory} triggerRef={trigger} palette={palette}/>}</Presence>
        </div>}
      </>}
      </div>}
    </div>
  </AppShell>;
}
