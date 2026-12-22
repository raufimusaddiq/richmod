import { useEffect, useState } from "react";
import { baselineFor, isComparisonTooEarly } from "../lib/cycleKpi";
import { amountLabel, ratioLabel, transactionHref } from "../lib/cycleReview";
import { calendarCategoryView } from "../lib/calendarReview";
import { categoryColorMap, categoryKey, changesView, comparisonScope, nonZeroCategoryChanges, OTHER_CATEGORY_COLOR, rankingView } from "../lib/cycleWhere";
import { money } from "../lib/format";
import { inclusiveEnd } from "../lib/cycleDates";
import { shareWidth } from "../lib/cycleSections";
import { reportMoney } from "../lib/reportMoney";
import ListPreview from "../components/ListPreview";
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
  if (isComparisonTooEarly(facts)) return "Perbandingan mulai hari ke-4.";
  if (period.state === "ACTIVE") {
    if (!previous) return "Belum ada periode pembanding.";
    const scope = comparisonScope(facts);
    const current = measuredRange(period.start, period.measuredUntil, period.start.slice(0, 4) !== previous.start.slice(0, 4));
    const before = measuredRange(previous.start, previous.measuredUntil);
    if (!current || !before) return "Belum ada periode pembanding.";
    if (scope.shorter) return `${scope.label} · siklus lalu tersedia ${scope.previousDays} hari: ${current} dan ${before}.`;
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
      <ListPreview key={`${facts.period?.kind || ""}:${facts.period?.start || ""}`} items={rows} label="Perubahan pengeluaran per kategori">
        {(visible, id) => <ol id={id} className="report-comparison-list" aria-label="Perubahan pengeluaran per kategori">
          {visible.map(row => {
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
        </ol>}
      </ListPreview>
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

function RowCells({ row, hasBaseline = false, early = false, swatch = true, showDelta = true, showBar = true, barWidth = null }) {
  const showSwatch = swatch && Boolean(row.color);
  const barColor = row.color || OTHER_CATEGORY_COLOR;
  const width = barWidth == null ? row.length : barWidth;
  return <>
    <span className="cat-name">
      {showSwatch ? <i className="cat-swatch" style={{ "--cat": row.color }} aria-hidden="true"/> : <span className="cat-swatch-gap" aria-hidden="true"/>}
      <span className="cat-name-text">{row.name}</span>
    </span>
    {showBar && <span className="cat-share-bar" aria-hidden="true"><i style={{ width: `${width * 100}%`, background: barColor }}/></span>}
    {showDelta && <span className="cat-previous"><span>Sebelumnya </span>{hasBaseline ? amountLabel(row.baselineAmount) : "—"}</span>}
    <span className="cat-amount">{amountLabel(row.amount)}</span>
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

function OtherDetails({ reveal, children }) {
  const [open, setOpen] = useState(Boolean(reveal));
  useEffect(() => { if (reveal) setOpen(true); }, [reveal]);
  return <details className="cat-other-details" open={open || undefined} onToggle={event => setOpen(event.currentTarget.open)}>{children}</details>;
}

export default function CategoryTable({ facts, step, selected = "", select, palette = null }) {
  const [mode, setMode] = useState("top");
  const meeting = Boolean(step);
  useEffect(() => { setMode("top"); }, [facts.period.start]);

  const ranking = rankingView(facts, palette);
  const changes = changesView(facts, { limit: meeting ? 8 : (facts.categoryChanges?.length ?? 0), palette });
  const early = isComparisonTooEarly(facts);
  const hasBaseline = Boolean(changes.hasBaseline);
  const compare = hasBaseline && !early;
  const canChange = compare && changes.rows.length > 0;
  const activeMode = step === "changes" ? "change" : step === "drivers" ? "top" : (canChange ? mode : "top");
  useEffect(() => { if (!canChange) setMode("top"); }, [canChange]);
  const isChangeMode = activeMode === "change";
  const colorMap = categoryColorMap(facts, palette);
  const scope = comparisonScope(facts);
  const rows = isChangeMode ? (compare ? changes.rows : []) : (ranking?.rows || []);
  const other = isChangeMode ? null : ranking?.other;
  const empty = isChangeMode ? !rows.length : (!ranking || (!rows.length && !other));
  const otherSelected = Boolean(selected && other?.rows?.some(sub => sub.key === selected));
  const baselineHeading = compare ? changes.baseline : "";
  const headBaseline = early ? "perbandingan mulai hari ke-4" : hasBaseline ? changes.baseline : "belum ada pembanding";
  const takeaway = isChangeMode ? facts.takeaways?.changes : facts.takeaways?.where;
  const hasRefunds = Number(facts.cashflow?.refund || 0) !== 0;
  const rankingAmounts = ranking ? [...ranking.rows, ...(ranking.other ? [ranking.other] : [])].map(row => Number(row.amount)) : [];
  const compositionValid = Boolean(ranking) && !hasRefunds && rankingAmounts.every(value => Number.isFinite(value) && value >= 0);
  const segments = !isChangeMode && compositionValid ? stackSegments(ranking.rows, ranking.other) : [];
  const listLabel = isChangeMode ? "Kategori paling berubah" : "Kategori menurut jumlah";
  const listItems = other ? [...rows, other] : rows;
  const showBar = meeting || !segments.length;
  const emptyMessage = isChangeMode
    ? (hasBaseline ? "Belum ada perubahan kategori pada periode ini." : "Belum ada siklus pembanding.")
    : "Belum ada pengeluaran bersih pada periode ini.";
  const totalNumber = Number(facts.cashflow?.expense);
  const barWidth = row => shareWidth(row, totalNumber);
  const scopeCopy = early
    ? "Perbandingan kategori mulai hari ke-4."
    : !hasBaseline
      ? "Belum ada siklus pembanding."
      : `Selisih ${baselineHeading}${scope.shorter ? ` · siklus lalu ${scope.previousDays} hari` : ""}.`;
  const showDelta = compare || meeting;
  const openRow = (row, className, swatch = true) => row.openable
    ? <button type="button" className={className} aria-haspopup="dialog" aria-controls="category-drawer" onClick={event => select(row.key, event.currentTarget)}><RowCells row={row} hasBaseline={hasBaseline} early={meeting && early} showDelta={showDelta} swatch={swatch} showBar={showBar} barWidth={barWidth(row)}/></button>
    : <div className={className}><RowCells row={row} hasBaseline={hasBaseline} early={meeting && early} showDelta={showDelta} swatch={swatch} showBar={showBar} barWidth={barWidth(row)}/></div>;
  const otherRow = row => <li key="other" data-other="">
    {row.rows?.length > 0
      ? <OtherDetails reveal={otherSelected}>
        <summary className="cat-row cat-other-summary"><RowCells row={{ ...row, name: `${row.name} · ${row.categoryCount || row.rows.length}` }} hasBaseline={hasBaseline} early={meeting && early} showDelta={showDelta} showBar={showBar} barWidth={barWidth(row)}/></summary>
        <ol className="cat-other-list" aria-label="Rincian kategori lain">
          {row.rows.map(sub => <li key={sub.key}>{openRow(sub, "cat-row cat-subrow", false)}</li>)}
        </ol>
      </OtherDetails>
      : <div className="cat-row"><RowCells row={{ ...row, name: `${row.name} · ${row.categoryCount}` }} hasBaseline={hasBaseline} early={meeting && early} showDelta={showDelta} showBar={showBar} barWidth={barWidth(row)}/></div>}
  </li>;

  return <section id="where" className="surface dash-card category-card" data-compare={compare ? "true" : undefined} data-composition={segments.length ? "true" : undefined} aria-labelledby="where-title">
    <div className="dash-card-head">
      <div>
        <SectionTitle id="where-title" title={step === "changes" ? "Perubahan per kategori" : "Pengeluaran per kategori"}/>
        {meeting && takeaway && <p className="takeaway">{takeaway}</p>}
        <p className="cat-scope" id={!compare && !meeting ? "changes" : undefined}>{scopeCopy}</p>
        {step === "drivers" && <p className="dash-caption">Pilih kategori untuk membuka rincian tempat belanja dan transaksi.</p>}
      </div>
      {(meeting || canChange) && <div className="segmented" data-slide role="group" aria-label="Urutan kategori">
        <button type="button" className={activeMode === "top" ? "active" : "secondary"} aria-pressed={activeMode === "top"} disabled={meeting ? step === "changes" : false} onClick={() => setMode("top")}>Terbesar</button>
        <button type="button" className={activeMode === "change" ? "active" : "secondary"} aria-pressed={activeMode === "change"} disabled={meeting ? (!canChange || step === "drivers") : false} onClick={() => setMode("change")}>Paling berubah</button>
      </div>}
    </div>
    {segments.length > 0 && <div key={segments.map(segment => `${segment.key}:${segment.amount}`).join("|")} className="cat-stack" role="img" aria-label="Porsi pengeluaran bersih menurut kategori">{segments.map(segment => <i key={segment.key} style={{ flexGrow: segment.amount, background: segment.color }}/>)}</div>}
    {empty ? <p className="empty compact">{emptyMessage}</p> : <>
      {meeting && <div className="cat-row cat-row-head" aria-hidden="true">
        <span>Kategori</span>
        <span aria-hidden="true"/>
        <span className="cat-head-num">Sebelumnya</span>
        <span className="cat-head-num">Sekarang</span>
        <span className="cat-head-num">%</span>
        <span className="cat-head-num">Selisih · {headBaseline}</span>
      </div>}
      <ListPreview key={`${facts.period?.start || ""}:${activeMode}`} items={listItems} label={listLabel} showAll={meeting} reveal={otherSelected}>
        {(visible, id) => <ol id={id} className="cat-list" aria-label={listLabel}>
          {visible.map(row => row === other ? otherRow(row) : <li key={row.key}>{openRow(row, "cat-row")}</li>)}
        </ol>}
      </ListPreview>
    </>}
    <div className="card-foot">
      <a className="card-link" href={transactionHref(facts.period)}>Semua transaksi →</a>
      <p className="cat-total"><span>Total</span><strong>{amountLabel(facts.cashflow?.expense)}</strong></p>
    </div>
    {(compare || meeting) && <details id="changes" className="review-daily" open={step === "changes" || undefined}>
      <summary>Perbandingan kategori yang berubah <small>median, persentase &amp; kontribusi</small></summary>
      {compare ? <>
        <p className="dash-caption">▲ lebih tinggi · ▼ lebih rendah. Pembanding: {baselineHeading}{scope.shorter ? ` · siklus lalu ${scope.previousDays} hari` : ""}.</p>
        <ComparisonContext comparison={facts.comparison} period={facts.period}/>
        <ChangesTable items={nonZeroCategoryChanges(facts)} comparison={facts.comparison} selected={selected} select={select} colors={colorMap.colors} scope={scope}/>
      </> : <p className="empty compact">{early ? "Perbandingan mulai hari ke-4." : "Belum ada siklus pembanding."}</p>}
    </details>}
  </section>;
}

export function CalendarCategoryTable({ items = [], total = null, rangeHref = "", categoryHrefFor = null, palette = null, stale = false, scopeKey = "" }) {
  const { rows } = calendarCategoryView(items, palette);
  const segments = rows.length && rows.every(row => Number.isFinite(Number(row.amount)) && Number(row.amount) >= 0) ? stackSegments(rows) : [];
  return <section id="where" className="surface dash-card category-card calendar-section" data-calendar="" data-composition={segments.length ? "true" : undefined} data-stale={stale ? "true" : undefined} aria-busy={stale || undefined} aria-labelledby="where-title">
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
      <ListPreview key={scopeKey || "calendar"} items={rows} label="Kategori menurut jumlah">
        {(visible, id) => <ol id={id} className="cat-list" aria-label="Kategori menurut jumlah">
          {visible.map(row => { const href = !stale && row.id ? (categoryHrefFor?.(row) || "") : ""; return <li key={row.key}>{href ? <a className="cat-row" href={href} aria-label={`Lihat pengeluaran ${row.name}`}><RowCells row={row} showDelta={false}/></a> : <div className="cat-row"><RowCells row={row} showDelta={false}/></div>}</li>; })}
        </ol>}
      </ListPreview>
    </>}
    <p className="dash-caption">Pengeluaran bersih menurut jumlah, dari terbesar.</p>
    <div className="card-foot">
      {rangeHref && !stale && <a className="card-link" href={rangeHref}>Semua transaksi →</a>}
      {total != null && <p className="cat-total"><span>Total</span><strong>{money(total)}</strong></p>}
    </div>
  </section>;
}
