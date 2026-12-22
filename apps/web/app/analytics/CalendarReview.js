import { useEffect, useRef, useState } from "react";
import CountUp from "../components/CountUp";
import { ErrorNotice, Skeleton } from "../components/Feedback";
import { calendarErrorMessage, calendarKpiCells, calendarMembers, calendarPeriodLabel, calendarTransactionHref, currentMonthKey, defaultRange, hasActivity, hasRefunds, monthChoices, monthName, monthRowLabel, nextMonthKey, rangeSummary, validateCustomRange } from "../lib/calendarReview";
import { money, monthLabel } from "../lib/format";
import { CalendarCategoryTable } from "./CategoryTable";
import { HouseholdSection, MerchantCard } from "./CycleSections";
import { SectionTitle } from "./shared";

export function CalendarRangeControls({ selection, navigate }) {
  const now = new Date();
  const fallback = defaultRange(selection, now);
  const [from, setFrom] = useState(fallback.from);
  const [to, setTo] = useState(fallback.to);
  const [rangeError, setRangeError] = useState("");
  const [open, setOpen] = useState(false);
  const anchorRef = useRef(null);
  const triggerRef = useRef(null);
  const fromRef = useRef(null);

  const selectedFrom = selection.from;
  const selectedTo = selection.to;
  const selectedRange = selection.range;
  useEffect(() => {
    const shown = defaultRange({ from: selectedFrom, to: selectedTo, range: selectedRange });
    setFrom(shown.from);
    setTo(shown.to);
    setRangeError("");
    setOpen(false);
  }, [selectedFrom, selectedTo, selectedRange]);

  const popoverOpen = open || Boolean(rangeError);
  useEffect(() => {
    if (popoverOpen) fromRef.current?.focus();
  }, [popoverOpen]);
  useEffect(() => {
    if (!popoverOpen) return undefined;
    const onPointerDown = event => {
      if (anchorRef.current && !anchorRef.current.contains(event.target)) {
        setOpen(false);
        setRangeError("");
      }
    };
    const onKeyDown = event => {
      if (event.key === "Escape") {
        setOpen(false);
        setRangeError("");
        triggerRef.current?.focus();
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [popoverOpen]);

  const custom = Boolean(selection.from && selection.to);
  const draft = from !== fallback.from || to !== fallback.to;
  const latest = nextMonthKey(now);
  const choices = monthChoices(latest, from, to);
  const monthOptions = choices.map(choice => <option key={choice.value} value={choice.value}>{choice.label}</option>);
  const rangeProps = value => ({ required: true, "aria-invalid": rangeError ? true : undefined, "aria-describedby": rangeError ? "range-error" : undefined, value });

  function submitRange(event) {
    event.preventDefault();
    if (!draft) return;
    const problem = validateCustomRange(from, to, new Date());
    setRangeError(problem);
    if (problem) {
      setOpen(true);
      return;
    }
    setOpen(false);
    navigate({ from, to });
    triggerRef.current?.focus();
  }

  const periodLabel = calendarPeriodLabel(fallback.from, fallback.to);
  const statusText = `${custom ? `Rentang bulan ${rangeSummary(selection.from, selection.to)}` : `${selection.range} bulan terakhir`} · WIB`;

  return <>
    <div className="range-control-group" data-slide data-slide-panel=".calendar-body" role="group" aria-label="Rentang bulan">
      {["3", "6", "12"].map(range => <button type="button" key={range} className={selection.range === range && !custom ? "active" : "secondary"} aria-pressed={selection.range === range && !custom} onClick={() => navigate({ range, from: "", to: "" })}>{range} Bulan</button>)}
    </div>
    <div ref={anchorRef} className="calendar-range-anchor">
      <button ref={triggerRef} type="button" className={custom ? "active calendar-period-button" : "secondary calendar-period-button"} aria-expanded={popoverOpen} aria-haspopup="dialog" aria-controls="calendar-custom-popover" onClick={() => { if (popoverOpen) { setOpen(false); setRangeError(""); triggerRef.current?.focus(); } else setOpen(true); }}>
        <span>{periodLabel}</span>
      </button>
      {popoverOpen && <div id="calendar-custom-popover" className="calendar-range-popover" role="dialog" aria-label="Rentang bulan kustom">
        <form className="custom-range" aria-label="Rentang bulan kustom" onSubmit={submitRange} noValidate>
          <label>Bulan mulai<select ref={fromRef} name="from" {...rangeProps(from)} onChange={event => setFrom(event.target.value)}>{monthOptions}</select></label>
          <label>Bulan selesai<select name="to" {...rangeProps(to)} onChange={event => setTo(event.target.value)}>{monthOptions}</select></label>
          <button type="submit" disabled={!draft}>Terapkan</button>
        </form>
        {rangeError && <div id="range-error" className="notice error feedback" role="alert"><span>{rangeError}</span></div>}
      </div>}
    </div>
    <div className="cycle-status" aria-live="polite">
      <strong>{statusText}</strong>
    </div>
  </>;
}

export function CalendarReview({ selection, palette = null }) {
  const running = currentMonthKey();
  const fallback = defaultRange(selection);
  const query = new URLSearchParams({ period: selection.from && selection.to ? "custom" : "calendar", range: selection.range });
  if (selection.from && selection.to) { query.set("from", selection.from); query.set("to", selection.to); }
  const queryString = query.toString();

  const summary = useCalendarSection("range-summary", queryString);
  const cashflow = useCalendarSection("cashflow", queryString);
  const categories = useCalendarSection("categories", queryString);
  const merchants = useCalendarSection("merchants", queryString);
  const members = useCalendarSection("members", queryString);
  const sections = [summary, cashflow, categories, merchants, members];
  const allFailed = sections.every(section => section.error);
  const refreshing = sections.some(section => section.loading && section.data);
  const periodText = calendarPeriodLabel(fallback.from, fallback.to);
  const rangeHref = calendarTransactionHref({ from: fallback.from, to: fallback.to, cycle: selection.cycle });

  const memberCountText = members.error
    ? "belum dapat dimuat"
    : members.data
      ? (members.data.length ? `catatan ${members.data.length} pencatat` : "belum ada pencatat")
      : "memuat…";

  return <>
    {allFailed && <ErrorNotice message={summary.error || cashflow.error} retry={() => sections.forEach(section => section.retry())}/>}
    {refreshing && <p className="ledger-loading" role="status">Memuat rentang…</p>}
    {!allFailed && <div className="calendar-body">
      <CalendarKpiSection state={summary} periodText={periodText}/>
      <MonthlyCalendarSection state={cashflow} running={running} cycle={selection.cycle}/>
      {categories.error
        ? <section id="where" className="surface dash-card calendar-section" aria-labelledby="where-title"><SectionTitle id="where-title" title="Ke mana uangnya"/><ErrorNotice message={categories.error} retry={categories.retry}/></section>
        : categories.data
          ? <CalendarCategoryTable items={categories.data} total={summary.loading ? null : (summary.data?.expense ?? null)} rangeHref={categories.loading ? "" : rangeHref} categoryHrefFor={row => (categories.loading || !row.id) ? "" : calendarTransactionHref({ from: fallback.from, to: fallback.to, cycle: selection.cycle }, { categoryId: row.id })} palette={palette} stale={categories.loading && Boolean(categories.data)} scopeKey={`${fallback.from}:${fallback.to}:${selection.cycle || ""}`}/>
          : <section id="where" className="surface dash-card calendar-section" aria-labelledby="where-title"><SectionTitle id="where-title" title="Ke mana uangnya"/><Skeleton cards={1} rows={3} label="Memuat kategori"/></section>}
      {merchants.error
        ? <section id="merchants" className="surface dash-card calendar-section" aria-labelledby="merchants-title"><SectionTitle id="merchants-title" title="Tempat belanja teratas"/><ErrorNotice message={merchants.error} retry={merchants.retry}/></section>
        : merchants.data
          ? <MerchantCard items={merchants.data} scopeKey={`${fallback.from}:${fallback.to}:${selection.cycle || ""}`} hrefFor={item => merchants.loading ? "" : calendarTransactionHref({ from: fallback.from, to: fallback.to, cycle: selection.cycle }, { merchantId: item.id })} caption="Pengeluaran bersih pada rentang kalender, dari terbesar." emptyMessage="Belum ada data tempat belanja pada rentang ini." stale={merchants.loading && Boolean(merchants.data)}/>
          : <section id="merchants" className="surface dash-card calendar-section" aria-labelledby="merchants-title"><SectionTitle id="merchants-title" title="Tempat belanja teratas"/><Skeleton cards={1} rows={2} label="Memuat tempat belanja"/></section>}
      <div className="review-stack surface card">
        <section id="household" className="review-section" aria-labelledby="household-title">
          <details className="report-disclosure">
            <summary>
              <h2 id="household-title" tabIndex={-1}>Catatan keluarga</h2>
              <span>{memberCountText}</span>
            </summary>
            <div className="report-disclosure-body">
              {members.error
                ? <ErrorNotice message={members.error} retry={members.retry}/>
                : members.data
                  ? <HouseholdSection members={calendarMembers(members.data)} showHeading={false}/>
                  : <Skeleton cards={1} rows={2} label="Memuat catatan keluarga"/>}
            </div>
          </details>
        </section>
      </div>
      <p className="dash-caption">Pembahasan dan tinjauan keluarga tersedia pada mode Siklus Gaji.</p>
    </div>}
  </>;
}

function CalendarKpiSection({ state, periodText }) {
  if (state.error) {
    return <section id="position" className="surface dash-card calendar-section" aria-labelledby="calendar-position-title">
      <h2 id="calendar-position-title" className="visually-hidden">Ringkasan rentang kalender</h2>
      <ErrorNotice message={state.error} retry={state.retry}/>
    </section>;
  }
  if (!state.data) {
    return <section id="position" className="kpi-strip" aria-labelledby="calendar-position-title">
      <h2 id="calendar-position-title" className="visually-hidden">Ringkasan rentang kalender</h2>
      <Skeleton cards={1} rows={2} label="Memuat ringkasan rentang kalender"/>
    </section>;
  }
  const cells = calendarKpiCells(state.data, periodText);
  return <section id="position" className="kpi-strip calendar-section" data-stale={state.loading && state.data ? "true" : undefined} aria-busy={state.loading || undefined} aria-labelledby="calendar-position-title">
    <h2 id="calendar-position-title" className="visually-hidden">Ringkasan rentang kalender</h2>
    <dl className="surface">
      {cells.map(cell => <div key={cell.key} className="kpi-cell" data-lead={cell.lead || undefined}>
        <dt>{cell.label}</dt>
        <dd><CountUp text={cell.value}/></dd>
        {cell.verdict && <p className="kpi-verdict">{cell.verdict}</p>}
        {cell.emptyComparison && <p className="kpi-sub">{cell.emptyComparison}</p>}
        {cell.sub && <p className="kpi-sub">{cell.sub}</p>}
      </div>)}
    </dl>
  </section>;
}

function useCalendarSection(name, queryString) {
  const [state, setState] = useState({ data: null, error: "", loading: true });
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setState(current => ({ ...current, error: "", loading: true }));
    fetch(`/api/v1/analytics/${name}?${queryString}`, { signal: controller.signal })
      .then(async response => {
        if (!response.ok) {
          const body = await response.json().catch(() => ({}));
          throw new Error(calendarErrorMessage(response.status, body?.error));
        }
        return response.json();
      })
      .then(data => { if (!controller.signal.aborted) setState({ data, error: "", loading: false }); })
      .catch(err => { if (err.name !== "AbortError" && !controller.signal.aborted) setState({ data: null, error: err.message, loading: false }); });
    return () => controller.abort();
  }, [name, queryString, attempt]);
  return { ...state, retry: () => setAttempt(value => value + 1) };
}

const CALENDAR_METRICS = [
  { key: "expense", label: "Pengeluaran" },
  { key: "income", label: "Pemasukan" },
  { key: "netCashflow", label: "Arus kas bersih" },
];
const shortMonthName = period => monthLabel(period).replace(/ \d{2}$/, "");
function compactMoney(value) {
  try {
    const amount = BigInt(String(value ?? "0").trim().split(".")[0] || "0");
    const negative = amount < 0n;
    const abs = negative ? -amount : amount;
    const grouped = digits => digits.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ".");
    const scaled = (divisor, suffix) => {
      const units = (abs * 10n + divisor / 2n) / divisor;
      const whole = units / 10n;
      const tenth = units % 10n;
      return `${negative ? "−" : ""}Rp${grouped(whole)}${tenth ? `,${tenth}` : ""} ${suffix}`;
    };
    if (abs >= 1000000000n) return scaled(1000000000n, "M");
    if (abs >= 1000000n) return scaled(1000000n, "jt");
    if (abs >= 1000n) return scaled(1000n, "rb");
    return `${negative ? "−" : ""}Rp${grouped(abs)}`;
  } catch { return money(value); }
}

function MonthlyCalendarSection({ state, running, cycle }) {
  const items = Array.isArray(state.data) ? state.data : [];
  const [metricKey, setMetricKey] = useState("expense");
  const [selectedPeriod, setSelectedPeriod] = useState("");
  const barsRef = useRef(null);
  const stale = state.loading && Boolean(state.data);
  const selectedIndex = items.findIndex(item => item.period === selectedPeriod);
  const effectiveIndex = selectedIndex >= 0 ? selectedIndex : items.length - 1;
  const selected = effectiveIndex >= 0 ? items[effectiveIndex] : undefined;
  const refundShown = hasRefunds(items);
  const metric = CALENDAR_METRICS.find(entry => entry.key === metricKey) || CALENDAR_METRICS[0];
  const values = items.map(item => Number(item[metric.key]) || 0);
  const maxAbs = values.reduce((max, value) => Math.max(max, Math.abs(value)), 0);
  const hasNegative = values.some(value => value < 0);
  const hasPositive = values.some(value => value > 0);
  const signedMetric = metric.key === "netCashflow" || hasNegative;
  const plotTop = signedMetric ? (hasPositive ? Math.max(...values.filter(value => value > 0), 0) : 0) : (maxAbs || 1);
  const plotBottom = signedMetric && hasNegative ? Math.max(...values.filter(value => value < 0).map(value => Math.abs(value)), 0) : 0;
  const plotSpan = plotTop + plotBottom || 1;
  const zeroPct = signedMetric ? (plotTop / plotSpan) * 100 : 100;
  const hasRunning = items.some(item => item.period === running);
  const periodSet = items.map(item => item.period).join(",");

  useEffect(() => {
    if (!items.length) return;
    if (!items.some(item => item.period === selectedPeriod)) setSelectedPeriod(items.at(-1).period);
  }, [periodSet, selectedPeriod]);

  useEffect(() => {
    const wrap = barsRef.current;
    const target = selected ? wrap?.querySelector(`[data-month-bar="${selected.period}"]`) : null;
    if (!wrap || !target) return;
    const wrapRect = wrap.getBoundingClientRect();
    const targetRect = target.getBoundingClientRect();
    let delta = 0;
    if (targetRect.left < wrapRect.left) delta = targetRect.left - wrapRect.left - 8;
    else if (targetRect.right > wrapRect.right) delta = targetRect.right - wrapRect.right + 8;
    if (delta) wrap.scrollBy({ left: delta, behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
  }, [selected?.period, metricKey, periodSet]);

  const valueOf = item => item?.[metric.key] ?? "0";
  const isNegative = value => Number(value) < 0;
  const spoken = value => isNegative(value) ? `minus ${money(String(value).replace(/^-/, ""))}` : money(value);

  const chooseMetric = (index, event) => {
    if (!["ArrowRight", "ArrowLeft", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const last = CALENDAR_METRICS.length - 1;
    const targetIndex = event.key === "Home" ? 0 : event.key === "End" ? last : event.key === "ArrowRight" ? (index === last ? 0 : index + 1) : (index === 0 ? last : index - 1);
    const target = CALENDAR_METRICS[targetIndex];
    setMetricKey(target.key);
    document.getElementById(`kalender-metric-${target.key}`)?.focus();
  };

  const chooseMonth = (index, event) => {
    if (!["ArrowRight", "ArrowLeft", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const last = items.length - 1;
    const targetIndex = event.key === "Home" ? 0 : event.key === "End" ? last : event.key === "ArrowRight" ? Math.min(last, index + 1) : Math.max(0, index - 1);
    const target = items[targetIndex];
    if (!target) return;
    setSelectedPeriod(target.period);
    document.querySelector(`[data-month-bar="${target.period}"]`)?.focus();
  };

  const detailValues = selected ? [
    ["Pemasukan", money(selected.income)],
    ...(refundShown ? [["Pengembalian dana", money(selected.refund)]] : []),
    ["Pengeluaran bersih", money(selected.expense)],
    ["Arus kas bersih", money(selected.netCashflow)],
  ] : [];

  return <section className="surface dash-card calendar-section calendar-months" data-stale={stale ? "true" : undefined} aria-busy={stale || undefined} aria-labelledby="cashflow-title">
    <div className="dash-card-head">
      <div>
        <SectionTitle id="cashflow-title" title="Per bulan kalender"/>
      </div>
    </div>
    {state.error
      ? <ErrorNotice message={state.error} retry={state.retry}/>
      : state.data
        ? <>
          <div className="calendar-metric-tabs segmented" data-slide role="tablist" aria-label="Metrik bulanan">
            {CALENDAR_METRICS.map((entry, index) => {
              const active = entry.key === metricKey;
              return <button key={entry.key} type="button" role="tab" id={`kalender-metric-${entry.key}`} aria-selected={active} aria-controls="kalender-panel" aria-label={`${entry.label} per bulan`} tabIndex={active ? 0 : -1} className={active ? "active" : ""} onClick={() => setMetricKey(entry.key)} onKeyDown={event => chooseMetric(index, event)}>{entry.label}</button>;
            })}
          </div>
          <div id="kalender-panel" role="tabpanel" aria-labelledby={`kalender-metric-${metricKey}`} data-stale={stale ? "true" : undefined} aria-busy={stale || undefined}>
            <div className="calendar-month-grid">
              <div className="calendar-chart-cell">
                {items.length
                  ? <>
                    <div className="calendar-bars-scroll" ref={barsRef}>
                    <div key={`${periodSet}:${metricKey}`} className="calendar-bars" role="group" aria-label={`${metric.label} per bulan`}>
                      {items.map((item, index) => {
                        const raw = valueOf(item);
                        const numeric = Number(raw) || 0;
                        const active = selected?.period === item.period;
                        const activeMonth = hasActivity(item);
                        const heightPct = numeric === 0 || maxAbs === 0 ? 0 : (Math.abs(numeric) / plotSpan) * 100;
                        const belowZero = numeric < 0;
                        const isZero = numeric === 0;
                        const barStyle = { "--bar-height": `${heightPct}%`, "--bar-delay": `${index * 45}ms`, "--zero-pct": `${zeroPct}%` };
                        const label = `${monthName(item.period)}${item.period === running ? ", bulan berjalan" : ""}, ${metric.label} ${spoken(raw)}${activeMonth ? "" : ", belum ada transaksi"}`;
                        return <button key={item.period} type="button" data-month-bar={item.period} data-negative={belowZero ? "true" : undefined} data-zero={isZero ? "true" : undefined} data-empty={!activeMonth ? "true" : undefined} className={`calendar-bar${active ? " is-selected" : ""}`} aria-pressed={active} aria-label={label} style={barStyle} onClick={() => setSelectedPeriod(item.period)} onKeyDown={event => chooseMonth(index, event)}>
                          <span className="calendar-bar-value" aria-hidden="true">{compactMoney(raw)}</span>
                          <span className="calendar-bar-track"><span className="calendar-bar-fill" aria-hidden="true"/></span>
                          <span className="calendar-bar-month" aria-hidden="true">{shortMonthName(item.period)}</span>
                        </button>;
                      })}
                    </div>
                    </div>
                    <p className="dash-caption calendar-chart-hint">{metric.key === "netCashflow" ? "Oranye menandai arus kas bersih negatif. Pilih batang untuk melihat rincian bulan itu." : "Pilih batang untuk melihat rincian bulan itu."}{hasRunning ? ` Bulan berjalan (${monthLabel(running)}) belum penuh.` : ""}</p>
                  </>
                  : <p className="empty compact">Belum ada data bulanan pada rentang ini.</p>}
              </div>
              <div className="calendar-detail-cell" aria-live="polite">
                {selected
                  ? <>
                    <h3 id="kalender-detail-title">{monthRowLabel(selected.period)}</h3>
                    <p className="calendar-detail-metric">{metric.label}</p>
                    <p className="calendar-detail-value" data-negative={isNegative(valueOf(selected)) ? "true" : undefined}>{money(valueOf(selected))}</p>
                    <dl className="calendar-detail-values">
                      {detailValues.map(([label, value]) => <div key={label} className="calendar-detail-row"><dt>{label}</dt><dd>{value}</dd></div>)}
                    </dl>
                    {stale
                      ? <p className="dash-caption">Rentang sedang dimuat ulang. Periksa lagi sebentar.</p>
                      : hasActivity(selected)
                        ? <p className="calendar-detail-link"><a href={calendarTransactionHref({ from: selected.period, to: selected.period, cycle })} aria-label={`Lihat pengeluaran ${monthRowLabel(selected.period)}`}>Lihat pengeluaran {monthRowLabel(selected.period)} →</a></p>
                        : <p className="dash-caption">Belum ada transaksi pada bulan ini.</p>}
                  </>
                  : <p className="empty compact">Belum ada transaksi terkonfirmasi pada rentang ini.</p>}
              </div>
            </div>
            <div className="calendar-explanation">
              <p>Arus kas bersih adalah pemasukan dikurangi pengeluaran bersih. Angka ini bukan sisa setelah menabung. Simpanan per bulan kalender tidak dihitung di sini.</p>
              <p>Gaji dapat masuk mengikuti siklus gaji, jadi saldo per bulan kalender dapat berbeda dari sisa per siklus gaji.</p>
            </div>
            <MonthlyTable items={items} running={running} cycle={cycle} stale={stale}/>
          </div>
          </>
        : <Skeleton cards={1} rows={4} label="Memuat pemasukan vs pengeluaran"/>}
  </section>;
}

function MonthlyTable({ items, running = "", cycle = "", stale = false }) {
  const first = items.findIndex(hasActivity);
  const visible = first < 0 ? [] : items.slice(first);
  const showRefund = hasRefunds(items);
  const labels = ["Pemasukan", "Pengeluaran bersih", ...(showRefund ? ["Pengembalian dana"] : []), "Arus kas bersih"];
  const columns = labels.length + 1;
  return <div className="calendar-table-block">
    <h3 className="calendar-table-title">Rincian bulanan</h3>
    <div className="review-table-wrap calendar-table-wrap" tabIndex={0} role="region" aria-label="Rincian bulanan, geser untuk semua kolom" aria-busy={stale || undefined}>
      <table className="monthly-table calendar-monthly-table">
        <caption className="visually-hidden">Rincian bulanan pada rentang kalender</caption>
        <thead><tr><th scope="col">Bulan</th>{labels.map(label => <th key={label} scope="col">{label}</th>)}</tr></thead>
        <tbody>
          {visible.map(item => { const active = hasActivity(item); return <tr key={item.period} data-running={item.period === running ? "true" : undefined}>
            <th scope="row">{active && !stale ? <a href={calendarTransactionHref({ from: item.period, to: item.period, cycle })} aria-label={`Lihat pengeluaran ${monthRowLabel(item.period)}`}>{monthRowLabel(item.period)}</a> : <>{monthRowLabel(item.period)}<small>{stale ? "sedang dimuat ulang" : "belum ada transaksi"}</small></>}</th>
            {active ? <>
              <td data-label={labels[0]}>{money(item.income)}</td>
              <td data-label={labels[1]}>{money(item.expense)}</td>
              {showRefund && <td data-label={labels[2]}>{money(item.refund)}</td>}
              <td data-label={labels[labels.length - 1]}>{money(item.netCashflow)}</td>
            </> : <td colSpan={columns - 1}>—</td>}
          </tr>; })}
          {!visible.length && <tr><td colSpan={columns}>Belum ada transaksi terkonfirmasi pada rentang ini.</td></tr>}
        </tbody>
      </table>
    </div>
  </div>;
}
