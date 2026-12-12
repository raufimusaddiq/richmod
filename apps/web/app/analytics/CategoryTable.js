import { useEffect, useState } from "react";
import { baselineFor, isComparisonTooEarly } from "../lib/cycleKpi";
import { ratioLabel, transactionHref } from "../lib/cycleReview";
import { calendarCategoryView } from "../lib/calendarReview";
import { categoryColorMap, categoryKey, changesView, nonZeroCategoryChanges, OTHER_CATEGORY_COLOR, rankingView } from "../lib/cycleWhere";
import { money } from "../lib/format";
import { inclusiveEnd } from "../lib/cycleDates";
import { reportMoney } from "../lib/reportMoney";
import { ComparisonContext, ChangesTable } from "./CycleSections";
import { SectionTitle } from "./shared";

const asBigInt = value => {
  if (value == null || value === "") return null;
  try { return BigInt(String(value).trim().split(".")[0] || "0"); } catch { return null; }
};
const asMagnitude = value => {
  const number = asBigInt(value);
  return number == null ? null : number < 0n ? -number : number;
};
const compareBigInt = (left, right) => left === right ? 0 : left > right ? 1 : -1;
const deltaRank = delta => delta == null ? 2 : delta === 0n ? 1 : 0;
const trackWidth = (value, peak) => value == null || value <= 0n || peak <= 0n ? "0%" : `${Number((value * 10000n) / peak) / 100}%`;

const longDay = new Intl.DateTimeFormat("id-ID", { timeZone: "Asia/Jakarta", day: "numeric", month: "long" });
const longDayYear = new Intl.DateTimeFormat("id-ID", { timeZone: "Asia/Jakarta", day: "numeric", month: "long", year: "numeric" });

function longDate(value, withYear) {
  if (!value) return "";
  const date = new Date(`${value}T00:00:00+07:00`);
  return Number.isNaN(date.getTime()) ? "" : (withYear ? longDayYear : longDay).format(date);
}

function measuredRange(start, measuredUntil, withYear = true) {
  const end = inclusiveEnd(measuredUntil);
  if (!start || !end) return "";
  const crossesYear = start.slice(0, 4) !== end.slice(0, 4);
  if (start === end) return longDate(start, withYear);
  return `${longDate(start, crossesYear)} sampai ${longDate(end, withYear || crossesYear)}`;
}

function baselineSentence(facts) {
  const { period, comparison, spendingShape } = facts;
  const previous = comparison?.previous;
  if (isComparisonTooEarly(facts)) return "Perbandingan kategori mulai hari ke-4.";
  if (period.state === "ACTIVE") {
    if (!previous) return "Belum ada periode pembanding.";
    const current = measuredRange(period.start, period.measuredUntil, period.start.slice(0, 4) !== previous.start.slice(0, 4));
    const before = measuredRange(previous.start, previous.measuredUntil);
    if (!current || !before) return "Belum ada periode pembanding.";
    return spendingShape?.days
      ? `Perbandingan ${spendingShape.days} hari pertama: ${current} dan ${before}.`
      : `Perbandingan ${current} dan ${before}.`;
  }
  const full = comparison?.previousFullCycle;
  const before = full ? measuredRange(full.start, full.measuredUntil || full.end) : "";
  return before ? `Dibandingkan dengan ${before}.` : "Belum ada periode pembanding.";
}

export function CategoryComparison({ facts, selected = "", select, palette = null }) {
  const basis = baselineFor(facts.period, facts.spendingShape?.days);
  const comparable = facts.comparison?.[basis.field] && !isComparisonTooEarly(facts);
  const { colors } = categoryColorMap(facts, palette);
  const rows = (facts.categoryChanges || []).map(item => {
    const current = asBigInt(item.amount);
    const baseline = comparable ? asBigInt(item[basis.field]) : null;
    const key = categoryKey(item);
    return {
      ...item,
      key,
      current,
      baseline,
      delta: current == null || baseline == null ? null : asBigInt(item[basis.delta]),
      color: colors.get(key) || OTHER_CATEGORY_COLOR,
    };
  }).filter(row => row.current !== 0n || (row.baseline != null && row.baseline !== 0n) || row.count > 0).sort((left, right) => {
    const rank = deltaRank(left.delta) - deltaRank(right.delta);
    if (rank) return rank;
    if (left.delta != null && right.delta != null) {
      const byDelta = compareBigInt(asMagnitude(right.delta), asMagnitude(left.delta));
      if (byDelta) return byDelta;
    }
    const byAmount = compareBigInt(asMagnitude(right.amount) || 0n, asMagnitude(left.amount) || 0n);
    if (byAmount) return byAmount;
    return String(left.name || "").localeCompare(String(right.name || ""), "id-ID");
  });
  let peak = 0n;
  for (const row of rows) {
    if (row.current != null && row.current > peak) peak = row.current;
    if (row.baseline != null && row.baseline > peak) peak = row.baseline;
  }
  const sentence = baselineSentence(facts);

  return <section id="category-comparison" className="report-comparison" aria-labelledby="category-comparison-title">
    <h2 id="category-comparison-title">Perubahan per kategori</h2>
    <p className="report-comparison-baseline">{sentence}</p>
    {rows.length ? <>
      <div className="report-comparison-head" aria-hidden="true">
        <span>Kategori</span>
        <span>Sebelumnya</span>
        <span>Sekarang</span>
        <span>Selisih</span>
      </div>
      <ol className="report-comparison-list" aria-label="Perubahan pengeluaran per kategori">
        {rows.map(row => {
          const openable = typeof select === "function";
          const content = <>
            <span className="report-comparison-name">
              <span>{row.name}</span>
              {(row.current > 0n || row.baseline > 0n) && <span className="report-comparison-tracks" aria-hidden="true">
                <i style={{ width: trackWidth(row.baseline, peak) }}/>
                <i style={{ width: trackWidth(row.current, peak), background: row.color }}/>
              </span>}
            </span>
            <span className="report-comparison-value" title={row.baseline == null ? undefined : money(row.baseline)}>{row.baseline == null ? "—" : reportMoney(row.baseline)}</span>
            <span className="report-comparison-value" title={row.current == null ? undefined : money(row.current)}>{row.current == null ? "—" : reportMoney(row.current)}</span>
            <span className="report-comparison-delta" title={row.delta == null ? undefined : money(row.delta)}>
              {row.delta == null ? "—" : `${row.delta > 0n ? "+" : ""}${reportMoney(row.delta)}`}
              {openable && <span aria-hidden="true">›</span>}
            </span>
          </>;
          return <li key={row.key} data-selected={selected === row.key || undefined}>
            {openable
              ? <button type="button" className="report-comparison-row" aria-label={`${row.name}, sebelumnya ${row.baseline == null ? "—" : money(row.baseline)}, sekarang ${row.current == null ? "—" : money(row.current)}, selisih ${row.delta == null ? "—" : money(row.delta)}`} aria-haspopup="dialog" aria-controls="category-drawer" onClick={event => select(row.key, event.currentTarget)}>{content}</button>
              : <div className="report-comparison-row">{content}</div>}
          </li>;
        })}
      </ol>
    </> : <p className="empty compact">Belum ada pengeluaran pada periode ini.</p>}
  </section>;
}

function DeltaCell({ delta, hasBaseline, early }) {
  if (early) return <span className="cat-delta" data-tone="none">mulai hari ke-4</span>;
  if (!hasBaseline || !delta || delta.empty) return <span className="cat-delta" data-tone="none">—</span>;
  if (delta.zero) return <span className="cat-delta" data-tone="none">sama</span>;
  return <span className="cat-delta" data-tone={delta.tone}>
    {delta.mark && <span aria-hidden="true">{delta.mark} </span>}
    {delta.word && <span className="visually-hidden">{delta.word} </span>}
    {delta.text}{delta.percent && ` ${delta.percent}`}
  </span>;
}

function RowCells({ row, hasBaseline = false, early = false, swatch = true, showDelta = true }) {
  const showSwatch = swatch && Boolean(row.color);
  const barColor = row.color || OTHER_CATEGORY_COLOR;
  return <>
    <span className="cat-name">
      {showSwatch ? <i className="cat-swatch" style={{ "--cat": row.color }} aria-hidden="true"/> : <span className="cat-swatch-gap" aria-hidden="true"/>}
      <span className="cat-name-text">{row.name}</span>
    </span>
    <span className="cat-share-bar" aria-hidden="true"><i style={{ width: `${row.length * 100}%`, background: barColor }}/></span>
    {showDelta && <span className="cat-previous"><span>Sebelumnya </span>{hasBaseline && !early && row.baselineAmount != null ? money(row.baselineAmount) : "—"}</span>}
    <span className="cat-amount">{money(row.amount)}</span>
    <span className="cat-pct">{ratioLabel(row.shareOfExpense)}</span>
    {showDelta && <DeltaCell delta={row.delta} hasBaseline={hasBaseline} early={early}/>}
  </>;
}

function stackSegments(rows, other = null) {
  const segments = [];
  let otherWeight = other ? Number(other.amount) || 0 : 0;
  for (const row of rows) {
    const weight = Number(row.amount) || 0;
    if (!row.color || row.color === OTHER_CATEGORY_COLOR) otherWeight += weight;
    else if (weight > 0) segments.push({ key: row.key, amount: weight, color: row.color });
  }
  if (otherWeight > 0) segments.push({ key: "other", amount: otherWeight, color: OTHER_CATEGORY_COLOR });
  return segments;
}

export default function CategoryTable({ facts, step, selected = "", select, palette = null }) {
  const [mode, setMode] = useState("top");
  useEffect(() => { setMode("top"); }, [facts.period.start]);

  const ranking = rankingView(facts, palette);
  const changes = changesView(facts, { limit: 8, palette });
  const early = isComparisonTooEarly(facts);
  const canChange = changes.hasBaseline && !early;
  const activeMode = step === "changes" ? "change" : step === "drivers" ? "top" : (canChange ? mode : "top");
  const isChangeMode = activeMode === "change";
  const colorMap = categoryColorMap(facts, palette);

  const segments = ranking && (ranking.rows.length || ranking.other) ? stackSegments(ranking.rows, ranking.other) : [];

  const rows = isChangeMode ? changes.rows : (ranking?.rows || []);
  const other = isChangeMode ? null : ranking?.other;
  const empty = isChangeMode ? !rows.length : (!ranking || (!rows.length && !other));
  const otherSelected = Boolean(selected && other?.rows?.some(sub => sub.key === selected));
  const takeaway = isChangeMode ? facts.takeaways?.changes : facts.takeaways?.where;
  const baselineHeading = early ? "perbandingan mulai hari ke-4" : changes.hasBaseline ? changes.baseline : "belum ada pembanding";
  const emptyMessage = isChangeMode
    ? (changes.hasBaseline ? "Belum ada perubahan kategori pada periode ini." : "Belum ada siklus pembanding.")
    : "Belum ada pengeluaran bersih pada periode ini.";

  return <section id="where" className="surface dash-card category-card" aria-labelledby="where-title">
    <div className="dash-card-head">
      <div>
        <SectionTitle id="where-title" title={step === "changes" ? "Perubahan per kategori" : "Pengeluaran per kategori"}/>
        {takeaway && <p className="takeaway">{takeaway}</p>}
      </div>
      <div className="segmented" data-slide role="group" aria-label="Urutan kategori">
        <button type="button" className={activeMode === "top" ? "active" : "secondary"} aria-pressed={activeMode === "top"} disabled={step === "changes"} onClick={() => setMode("top")}>Terbesar</button>
        <button type="button" className={activeMode === "change" ? "active" : "secondary"} aria-pressed={activeMode === "change"} disabled={!canChange || step === "drivers"} onClick={() => setMode("change")}>Paling berubah</button>
      </div>
    </div>
    {step === "drivers" && <p className="dash-caption">Pilih kategori untuk membuka rincian tempat belanja dan transaksi.</p>}
    {segments.length > 0 && <div key={segments.map(segment => `${segment.key}:${segment.amount}`).join("|")} className="cat-stack" role="img" aria-label="Porsi pengeluaran bersih menurut kategori">{segments.map(segment => <i key={segment.key} style={{ flexGrow: segment.amount, background: segment.color }}/>)}</div>}
    {empty ? <p className="empty compact">{emptyMessage}</p> : <>
      <div className="cat-row cat-row-head" aria-hidden="true">
        <span>Kategori</span>
        <span aria-hidden="true"/>
        <span className="cat-head-num">Sebelumnya</span>
        <span className="cat-head-num">Sekarang</span>
        <span className="cat-head-num">%</span>
        <span className="cat-head-num">Selisih · {baselineHeading}</span>
      </div>
      <ol className="cat-list" aria-label={isChangeMode ? "Kategori paling berubah" : "Kategori menurut jumlah"}>
        {rows.map(row => <li key={row.key}>
          {row.openable
            ? <button type="button" className="cat-row" aria-haspopup="dialog" aria-controls="category-drawer" onClick={event => select(row.key, event.currentTarget)}><RowCells row={row} hasBaseline={changes.hasBaseline} early={early}/></button>
            : <div className="cat-row"><RowCells row={row} hasBaseline={changes.hasBaseline} early={early}/></div>}
        </li>)}
        {other && <li data-other="">
          {other.rows?.length > 0
            ? <details className="cat-other-details" open={otherSelected || undefined}>
              <summary className="cat-row cat-other-summary"><RowCells row={{ ...other, name: `${other.name} · ${other.categoryCount || other.rows.length}` }} hasBaseline={changes.hasBaseline} early={early}/></summary>
              <ol className="cat-other-list" aria-label="Rincian kategori lain">
                {other.rows.map(sub => <li key={sub.key}>
                  {sub.openable
                    ? <button type="button" className="cat-row cat-subrow" aria-haspopup="dialog" aria-controls="category-drawer" onClick={event => select(sub.key, event.currentTarget)}><RowCells row={sub} hasBaseline={changes.hasBaseline} early={early} swatch={false}/></button>
                    : <div className="cat-row cat-subrow"><RowCells row={sub} hasBaseline={changes.hasBaseline} early={early} swatch={false}/></div>}
                </li>)}
              </ol>
            </details>
            : <div className="cat-row"><RowCells row={{ ...other, name: `${other.name} · ${other.categoryCount}` }} hasBaseline={changes.hasBaseline} early={early}/></div>}
        </li>}
      </ol>
    </>}
    <div className="card-foot">
      <a className="card-link" href={transactionHref(facts.period)}>Semua transaksi →</a>
      <p className="cat-total"><span>Total</span><strong>{money(facts.cashflow.expense)}</strong></p>
    </div>
    <details id="changes" className="review-daily" open={step === "changes" || undefined}>
      <summary>Perbandingan kategori yang berubah <small>median, persentase &amp; kontribusi</small></summary>
      <p className="dash-caption">▲ lebih tinggi · ▼ lebih rendah. Pembanding: {changes.baseline}.</p>
      <ComparisonContext comparison={facts.comparison} period={facts.period}/>
      <ChangesTable items={nonZeroCategoryChanges(facts)} comparison={facts.comparison} selected={selected} select={select} colors={colorMap.colors}/>
    </details>
  </section>;
}

export function CalendarCategoryTable({ items = [], total = null, rangeHref = "", categoryHrefFor = null, palette = null, stale = false }) {
  const { rows } = calendarCategoryView(items, palette);
  const segments = rows.length ? stackSegments(rows) : [];
  return <section id="where" className="surface dash-card category-card calendar-section" data-calendar="" data-stale={stale ? "true" : undefined} aria-busy={stale || undefined} aria-labelledby="where-title">
    <div className="dash-card-head">
      <div>
        <SectionTitle id="where-title" title="Ke mana uangnya"/>
      </div>
    </div>
    {segments.length > 0 && <div key={segments.map(segment => `${segment.key}:${segment.amount}`).join("|")} className="cat-stack" role="img" aria-label="Porsi pengeluaran bersih menurut kategori">{segments.map(segment => <i key={segment.key} style={{ flexGrow: segment.amount, background: segment.color }}/>)}</div>}
    {!rows.length ? <p className="empty compact">Belum ada pengeluaran bersih pada rentang ini.</p> : <>
      <div className="cat-row cat-row-head" aria-hidden="true">
        <span>Kategori</span>
        <span>Porsi</span>
        <span className="cat-head-num">Jumlah</span>
        <span className="cat-head-num">%</span>
      </div>
      <ol className="cat-list" aria-label="Kategori menurut jumlah">
        {rows.map(row => { const href = !stale && row.id ? (categoryHrefFor?.(row) || "") : ""; return <li key={row.key}>{href ? <a className="cat-row" href={href} aria-label={`Lihat pengeluaran ${row.name}`}><RowCells row={row} showDelta={false}/></a> : <div className="cat-row"><RowCells row={row} showDelta={false}/></div>}</li>; })}
      </ol>
    </>}
    <p className="dash-caption">Pengeluaran bersih menurut jumlah, dari terbesar.</p>
    <div className="card-foot">
      {rangeHref && !stale && <a className="card-link" href={rangeHref}>Semua transaksi →</a>}
      {total != null && <p className="cat-total"><span>Total</span><strong>{money(total)}</strong></p>}
    </div>
  </section>;
}
