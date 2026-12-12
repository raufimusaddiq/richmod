import { useEffect, useMemo, useRef, useState } from "react";
import { DashboardDailySpendingChart } from "./Charts";
import { dayLabel } from "../lib/chartData";
import { money } from "../lib/format";
import { dayLedgerHref, formatDailyTick, toRupiahInt } from "../lib/home";
import { usePrefersReducedMotion } from "../lib/useMotion";

const heightForWidth = width => (width < 420 ? 190 : width < 900 ? 205 : 175);

export default function HomeChart({ items = [], overview, failed = false }) {
  const reduced = usePrefersReducedMotion();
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

  const values = points.map(point => Number(toRupiahInt(point.remaining)));
  const rawMax = Math.max(...values, 0), rawMin = Math.min(...values, 0);
  const span = rawMax - rawMin;
  const pad = span > 0 ? span * 0.12 : Math.abs(rawMax) * 0.1 || 1000000;
  const max = rawMax + pad, min = rawMin - pad;
  const range = max - min || 1;
  const yOf = value => TOP + ((max - value) / range) * PLOT_H;

  const grid = Array.from({ length: 5 }, (_, index) => max - (range * index) / 4);
  const gridRounded = [...new Set(grid.map(value => Math.round(value)))];
  const xTicks = [...new Set([first, points[Math.floor((points.length - 1) / 2)].period, lastPeriod])].filter(Boolean);
  const line = points.map(point => `${xOf(point.period).toFixed(1)},${yOf(Number(toRupiahInt(point.remaining))).toFixed(1)}`).join(" L");
  const area = `M${line} L${xOf(lastPeriod).toFixed(1)},${(TOP + PLOT_H).toFixed(1)} L${xOf(first).toFixed(1)},${(TOP + PLOT_H).toFixed(1)} Z`;
  const activeIndex = focus ?? points.length - 1;
  const active = points[activeIndex];
  const activeX = xOf(active.period), activeY = yOf(Number(toRupiahInt(active.remaining)));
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
    <div className="home-chart-toggle" role="group" aria-label="Lihat grafik">
      <button type="button" aria-pressed={true} className="active" onClick={() => setView("sisa")}>Sisa sebelum tabungan</button>
      <button type="button" aria-pressed={false} onClick={() => setView("pengeluaran")}>Pengeluaran harian</button>
    </div>
    <div ref={wrapRef} className="home-chart-focus" tabIndex={0} role="img" aria-label={`Sisa sebelum tabungan per hari. Terakhir ${dayLabel(active.period)}, ${money(active.remaining)}. Gunakan tombol panah kiri dan kanan untuk berpindah hari.`}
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
        <defs><linearGradient id="home-chart-fill" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="var(--accent)" stopOpacity=".18"/><stop offset="1" stopColor="var(--accent)" stopOpacity=".02"/></linearGradient></defs>
        {gridRounded.map(value => <g key={value}><line x1={LEFT} x2={W - RIGHT} y1={yOf(value)} y2={yOf(value)} stroke="var(--line)" strokeWidth="1"/><text x={LEFT - 8} y={yOf(value) + 4} textAnchor="end">{formatDailyTick(value)}</text></g>)}
        {xTicks.map(period => <text key={period} x={xOf(period)} y={H - 10} textAnchor={period === lastPeriod && period !== first ? "end" : period === first ? "start" : "middle"}>{dayLabel(period).replace(/\s\d{4}$/, "")}</text>)}
        <path className={reduced ? undefined : "home-area-path"} d={area} fill="url(#home-chart-fill)"/>
        <path className={reduced ? undefined : "home-area-path"} d={`M${line}`} fill="none" stroke="var(--accent)" strokeWidth="2.5" strokeLinejoin="round" strokeLinecap="round"/>
        <circle cx={activeX} cy={activeY} r="9" fill="var(--accent)" opacity=".22"/>
        <circle cx={activeX} cy={activeY} r="4.5" fill="var(--accent)" stroke="var(--canvas)" strokeWidth="1.5"/>
      </svg>
      {focus !== null && <span className="home-chart-tooltip" style={{ left: `${tipLeft}%`, top: `${tipTop}%`, transform: tipTransform }}>{tooltipText}</span>}
    </div>
    <DailyTable items={items} points={points}/>
  </div>;
}

function DailyTable({ items, points }) {
  const runningByPeriod = new Map((points || []).map(point => [point.period, point.remaining]));
  return <details className="review-daily home-daily-table">
    <summary>Lihat nilai pengeluaran harian</summary>
    <div className="review-table-wrap" tabIndex={0} role="region" aria-label="Nilai pengeluaran harian, geser untuk semua kolom">
      <table><caption className="visually-hidden">Pengeluaran bersih harian</caption>
        <thead><tr><th scope="col">Tanggal</th><th scope="col">Pengeluaran</th><th scope="col">Pengembalian</th>{points?.length ? <th scope="col">Sisa sebelum tabungan</th> : null}</tr></thead>
        <tbody>{items.map(item => <tr key={item.period}><th scope="row">{Number(item.expense) > 0 ? <a href={dayLedgerHref(item.period)}>{dayLabel(item.period)}</a> : dayLabel(item.period)}</th><td data-label="Pengeluaran">{money(item.expense)}</td><td data-label="Pengembalian">{money(item.refund)}</td>{points?.length ? <td data-label="Sisa sebelum tabungan">{money(runningByPeriod.get(item.period))}</td> : null}</tr>)}</tbody>
      </table>
    </div>
  </details>;
}
