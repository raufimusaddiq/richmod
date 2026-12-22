import { useEffect, useId, useMemo, useRef, useState } from "react";
import ListPreview from "./ListPreview";
import { DashboardDailySpendingChart } from "./Charts";
import { dayLabel } from "../lib/chartData";
import { money } from "../lib/format";
import { dayLedgerHref, formatDailyTick, toRupiahInt } from "../lib/home";
import { usePrefersReducedMotion } from "../lib/useMotion";

const heightForWidth = width => (width < 420 ? 176 : 205);

export default function HomeChart({ items = [], overview, failed = false, summaryOnly = false }) {
  const reduced = usePrefersReducedMotion();
  const fillId = useId();
  const wrapRef = useRef(null);
  const [focus, setFocus] = useState(null);
  const [view, setView] = useState("sisa");
  const [chartWidth, setChartWidth] = useState(0);

  const hasNet = items.length > 0 && items.every(item => item.netCashflow != null && item.netCashflow !== "");
  const spendingView = view === "pengeluaran" || !hasNet;

  useEffect(() => {
    if (spendingView) return undefined;
    const node = wrapRef.current;
    if (!node || typeof ResizeObserver === "undefined") return undefined;
    const measure = () => {
      const width = node.getBoundingClientRect().width;
      if (width > 0) setChartWidth(current => current === width ? current : width);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [spendingView, items]);

  const points = useMemo(() => {
    if (!hasNet) return [];
    let running = 0n;
    return items.map(item => {
      running += toRupiahInt(item.netCashflow);
      return { period: item.period, remaining: running.toString(), income: item.income, expense: item.expense, refund: item.refund, netCashflow: item.netCashflow };
    });
  }, [items, hasNet]);

  if (!items.length) {
    if (failed) return <p className="home-empty">Pengeluaran harian belum termuat. Coba lagi untuk melihat rinciannya.</p>;
    if (overview && toRupiahInt(overview.expense) > 0n) return <p className="home-empty">Pengeluaran periode ini sudah tercatat, tetapi rincian hariannya belum tersedia.</p>;
    return <p className="empty compact">Belum ada pengeluaran pada periode ini.</p>;
  }

  if (spendingView) {
    return <div>
      {hasNet && <div className="home-chart-toggle" role="group" aria-label="Lihat grafik">
        <button type="button" aria-pressed={false} onClick={() => setView("sisa")}>Sisa sebelum tabungan</button>
        <button type="button" aria-pressed={true} className="active" onClick={() => setView("pengeluaran")}>Pengeluaran harian</button>
      </div>}
      <DashboardDailySpendingChart items={items}/>
      <DailyTable items={items} points={points}/>
    </div>;
  }

  const W = Math.max(chartWidth || 660, 280), H = heightForWidth(W);
  const LEFT = 52, RIGHT = 16, TOP = 14, BOTTOM = 34;
  const PLOT_W = W - LEFT - RIGHT, PLOT_H = H - TOP - BOTTOM;

  const first = points[0].period;
  const lastPeriod = points[points.length - 1].period;
  const dayMs = 86400000;
  const parse = value => Date.parse(`${value}T00:00:00Z`);
  const totalDays = Math.max((parse(lastPeriod) - parse(first)) / dayMs, 1);
  const xOf = period => LEFT + (((parse(period) - parse(first)) / dayMs) / totalDays) * PLOT_W;

  const prior = overview?.previousCycleCashflow;
  const aligned = overview?.periodKind === "CURRENT_CYCLE" && overview.periodStart === first &&
    Array.isArray(prior) && prior.length >= 2 && points.length >= 2 &&
    prior.every(value => typeof value === "string" && /^-?\d+$/.test(value) && Number.isFinite(Number(value)));
  const previous = aligned ? prior.slice(0, totalDays + 1) : [];
  const values = points.map(point => Number(point.remaining));
  const priorValues = previous.map(Number);
  const rawMax = Math.max(...values, ...priorValues, 0), rawMin = Math.min(...values, ...priorValues, 0);
  const stepTarget = Math.max(1, (rawMax - rawMin) / 5);
  const magnitude = 10 ** Math.floor(Math.log10(stepTarget));
  const step = Math.ceil(stepTarget / magnitude) * magnitude;
  const min = Math.floor(rawMin / step) * step;
  const max = Math.max(min + step, Math.ceil(rawMax / step) * step);
  const range = max - min;
  const yOf = value => TOP + ((max - value) / range) * PLOT_H;

  const gridRounded = Array.from({ length: Math.round(range / step) + 1 }, (_, index) => max - index * step);
  const tickCount = Math.min(points.length, W < 360 ? 3 : W < 520 ? 4 : 6);
  const xTicks = Array.from({ length: tickCount }, (_, i) => points[Math.round(i * (points.length - 1) / Math.max(1, tickCount - 1))].period);
  const line = points.map((point, index) => `${xOf(point.period).toFixed(1)},${yOf(values[index]).toFixed(1)}`).join(" L");
  const comparisonLine = priorValues.map((value, day) => `${(LEFT + day / totalDays * PLOT_W).toFixed(1)},${yOf(value).toFixed(1)}`).join(" L");
  const area = `M${line} L${xOf(lastPeriod).toFixed(1)},${yOf(0)} L${xOf(first).toFixed(1)},${yOf(0)} Z`;
  const activeIndex = Math.min(focus ?? points.length - 1, points.length - 1);
  const active = points[activeIndex];
  const activeX = xOf(active.period), activeY = yOf(Number(toRupiahInt(active.remaining)));
  const priorValue = previous[(parse(active.period) - parse(first)) / dayMs];
  const comparison = priorValue == null ? "" : `Siklus lalu: ${money(priorValue)}`;
  const tooltipText = `${dayLabel(active.period)} · ${money(active.remaining)}`;
  const wrappedWidth = chartWidth || W;
  const tipHalfPx = Math.min(110, Math.max(56, tooltipText.length * 3.4));
  const tipLeftPx = Math.min(Math.max(activeX, tipHalfPx + 4), Math.max(tipHalfPx + 4, wrappedWidth - tipHalfPx - 4));
  const tipLeft = (tipLeftPx / wrappedWidth) * 100;
  const tipTop = Math.min(82, Math.max(14, (activeY / H) * 100));
  const tipTransform = tipLeftPx <= tipHalfPx + 8 ? "translate(0, -130%)" : tipLeftPx >= wrappedWidth - tipHalfPx - 8 ? "translate(-100%, -130%)" : undefined;

  function pick(clientX) {
    const rect = wrapRef.current?.getBoundingClientRect();
    if (!rect?.width) return;
    const svgX = ((clientX - rect.left) / rect.width) * W;
    let best = 0, bestDistance = Infinity;
    points.forEach((point, index) => {
      const distance = Math.abs(xOf(point.period) - svgX);
      if (distance < bestDistance) { best = index; bestDistance = distance; }
    });
    setFocus(best);
  }

  return <div>
    {summaryOnly ? <div className="home-chart-key"><span>Periode ini</span>{comparisonLine && <span>Periode sebelumnya</span>}<small>Sebelum tabungan</small></div> : <div className="home-chart-toggle" role="group" aria-label="Lihat grafik">
      <button type="button" aria-pressed={true} className="active" onClick={() => setView("sisa")}>Sisa sebelum tabungan</button>
      <button type="button" aria-pressed={false} onClick={() => setView("pengeluaran")}>Pengeluaran harian</button>
    </div>}
    {!summaryOnly && comparisonLine && <div className="home-chart-key"><span>Siklus ini</span><span>Siklus lalu · hari yang sama</span></div>}
    <div ref={wrapRef} className="home-chart-focus" tabIndex={0} role="img" aria-label={`Sisa sebelum tabungan per hari. ${dayLabel(active.period)}, ${money(active.remaining)}. ${comparison} Gunakan tombol panah kiri dan kanan untuk berpindah hari.`}
      onPointerMove={event => { if (event.pointerType !== "touch") pick(event.clientX); }}
      onPointerDown={event => pick(event.clientX)}
      onPointerCancel={() => setFocus(null)}
      onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget)) setFocus(null); }}
      onKeyDown={event => {
        if (event.key === "Escape") { setFocus(null); return; }
        if (event.key === "ArrowRight") { event.preventDefault(); setFocus(index => Math.min(points.length - 1, (index ?? points.length - 1) + 1)); }
        if (event.key === "ArrowLeft") { event.preventDefault(); setFocus(index => Math.max(0, (index ?? points.length - 1) - 1)); }
      }}>
      <svg className="home-chart-svg" viewBox={`0 0 ${W} ${H}`} width={W} height={H} aria-hidden="true">
        <defs><linearGradient id={fillId} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="var(--accent)" stopOpacity=".18"/><stop offset="1" stopColor="var(--accent)" stopOpacity=".02"/></linearGradient></defs>
        {gridRounded.map(value => <g key={value}><line x1={LEFT} x2={W - RIGHT} y1={yOf(value)} y2={yOf(value)} stroke="var(--line)" strokeWidth="1"/><text x={LEFT - 8} y={yOf(value) + 4} textAnchor="end">{formatDailyTick(value)}</text></g>)}
        {xTicks.map(period => <text key={period} x={xOf(period)} y={H - 10} textAnchor={period === lastPeriod && period !== first ? "end" : period === first ? "start" : "middle"}>{dayLabel(period).replace(/\s\d{4}$/, "")}</text>)}
        <path className={reduced ? undefined : "home-area-path"} d={area} fill={`url(#${fillId})`}/>
        {comparisonLine && <path d={`M${comparisonLine}`} fill="none" stroke="var(--chart-reference)" strokeDasharray="4 5" strokeWidth="1.5"/>}
        <path className={reduced ? undefined : "home-area-path"} d={`M${line}`} fill="none" stroke="var(--accent)" strokeWidth="2.5" strokeLinejoin="round" strokeLinecap="round"/>
        <circle cx={activeX} cy={activeY} r="9" fill="var(--accent)" opacity=".22"/>
        <circle cx={activeX} cy={activeY} r="4.5" fill="var(--accent)" stroke="var(--canvas)" strokeWidth="1.5"/>
      </svg>
      {focus !== null && <span className="home-chart-tooltip" style={{ left: `${tipLeft}%`, top: `${tipTop}%`, transform: tipTransform }}>{tooltipText}{comparison && <span>{comparison}</span>}</span>}
    </div>
    {!summaryOnly && <DailyTable items={items} points={points}/>}
  </div>;
}

function DailyTable({ items, points }) {
  if (!items.length) return null;
  const runningByPeriod = new Map((points || []).map(point => [point.period, point.remaining]));
  const hasActivity = item => [item.expense, item.grossExpense, item.refund].some(value => Number(value || 0) !== 0);
  return <div className="home-daily-table">
    <p className="dash-caption">Pengeluaran bersih harian setelah pengembalian dana; transfer tidak termasuk.</p>
    <ListPreview key={`${items[0].period}:${items.at(-1).period}`} items={items} label="Pengeluaran harian" tail>
      {(visible, id) => <div id={id} className="review-table-wrap" tabIndex={0} role="region" aria-label="Nilai pengeluaran harian">
        <table className="preview-table"><caption className="visually-hidden">Pengeluaran bersih harian</caption>
          <thead><tr><th scope="col">Tanggal</th><th scope="col">Pengeluaran</th><th scope="col">Pengembalian</th>{points?.length ? <th scope="col">Sisa sebelum tabungan</th> : null}</tr></thead>
          <tbody>{visible.map(item => <tr key={item.period}><th scope="row">{hasActivity(item) ? <a href={dayLedgerHref(item.period)}>{dayLabel(item.period)}</a> : dayLabel(item.period)}</th><td className="preview-amount" data-label="Pengeluaran">{money(item.expense)}</td><td className="preview-refund" data-label="Pengembalian">{money(item.refund)}</td>{points?.length ? <td className="preview-total" data-label="Sisa sebelum tabungan">{money(runningByPeriod.get(item.period))}</td> : null}</tr>)}</tbody>
        </table>
      </div>}
    </ListPreview>
  </div>;
}
