import { useEffect, useRef } from "react";
import { amountLabel, measuredLabel, ratioLabel, reviewSteps, signedMoney, transactionHref } from "../lib/cycleReview";
import { deltaView, isComparisonTooEarly } from "../lib/cycleKpi";
import { compactMillions, directionMark } from "../lib/cycleLedger";
import { buildHeatmap, deltaTone, householdRows, merchantBars, merchantOther, shareWidth } from "../lib/cycleSections";
import { comparisonScope } from "../lib/cycleWhere";
import { OTHER_CATEGORY_COLOR, categoryKey } from "../lib/categoryColors";
import { money } from "../lib/format";
import ListPreview from "../components/ListPreview";
import { Metric, SectionTitle } from "./shared";

const monthShort = new Intl.DateTimeFormat("id-ID", { month: "short", timeZone: "UTC" });
function columnMonth(start) {
  const date = new Date(`${start}T00:00:00Z`);
  return Number.isNaN(date.getTime()) ? "" : monthShort.format(date);
}

function Delta({ value, label }) {
  return <span className="section-delta" data-tone={deltaTone(value)}>
    {label && <span className="visually-hidden">{label}: </span>}
    {value == null ? "—" : <><span aria-hidden="true">{directionMark(value)} </span>{signedMoney(value)}</>}
  </span>;
}

export function MeetingNav({ step, navigate }) {
  const index = reviewSteps.findIndex(([id]) => id === step);
  const listRef = useRef(null);
  useEffect(() => {
    const list = listRef.current;
    const active = list?.querySelector('[aria-current="step"]');
    if (!list || !active) return;
    const target = active.offsetLeft - list.clientWidth / 2 + active.clientWidth / 2;
    list.scrollTo({ left: Math.max(0, target), behavior: "auto" });
  }, [step]);
  return <div className="meeting-controls">
    <p role="status">Langkah {index + 1} dari {reviewSteps.length} · {reviewSteps[index][1]}</p>
    <div className="meeting-progress" aria-hidden="true"><i style={{ width: `${(index + 1) / reviewSteps.length * 100}%` }}/></div>
    <nav aria-label="Langkah tinjauan siklus"><ol ref={listRef}>{reviewSteps.map(([id, label], i) => <li key={id}><button type="button" className={id === step ? "active" : "secondary"} aria-current={id === step ? "step" : undefined} onClick={() => navigate({ step: id })}>{i + 1}. {label}</button></li>)}</ol></nav>
  </div>;
}

export function MeetingActions({ step, navigate }) {
  const index = reviewSteps.findIndex(([id]) => id === step);
  return <div className="meeting-actions">
      <button type="button" className="secondary" disabled={index === 0} onClick={() => navigate({ step: reviewSteps[index - 1][0] })}>Langkah sebelumnya</button>
      {index < reviewSteps.length - 1 && <button type="button" onClick={() => navigate({ step: reviewSteps[index + 1][0] })}>Langkah berikutnya</button>}
      <button type="button" className="secondary" onClick={() => navigate({ step: "" })}>{index === reviewSteps.length - 1 ? "Selesai meninjau" : "Tampilkan seluruh tinjauan"}</button>
  </div>;
}

export function ComparisonContext({ comparison, period }) {
  const elapsed = comparison.mode === "ELAPSED_DAYS";
  const scope = comparisonScope({ period, comparison });
  const previousLabel = elapsed ? (scope.previousDays ? `Sebelumnya · ${scope.previousDays} hari pertama` : "Sebelumnya · hari yang sama") : "Sebelumnya · penuh";
  const rows = [
    [elapsed ? "Siklus ini · berjalan" : "Siklus ini", comparison.expense.amount],
    ["Sebelumnya · penuh", comparison.expense.previousFullCycle],
    ...(elapsed ? [[previousLabel, comparison.expense.previous]] : []),
    [elapsed ? "Median 3 siklus · hari yang sama" : "Median 3 siklus", comparison.expense.median3],
  ].filter(([, value]) => value != null);
  const maximum = Math.max(0, ...rows.map(([, value]) => Math.abs(Number(value))));
  return <div className="review-baseline">
    <div className="baseline-meta">
      <span>{measuredLabel(period)}{elapsed && " · berjalan"}</span>
      {elapsed && scope.shorter && <span>{scope.label} · siklus lalu tersedia {scope.previousDays} hari</span>}
      {comparison.previousFullCycle && <span>Sebelumnya · penuh: {measuredLabel(comparison.previousFullCycle)}</span>}
      <span>{comparison.median3Available ? "Median 3 siklus tersedia" : `Median belum tersedia · ${comparison.eligibleCycles}/3 siklus`}</span>
    </div>
    <dl className="comparison-bars" aria-label="Perbandingan pengeluaran bersih">
      {rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd><span aria-hidden="true" className="comparison-track"><i data-negative={String(value).startsWith("-") || undefined} style={{ width: maximum ? `${Math.abs(Number(value)) / maximum * 100}%` : "0%" }}/></span><strong>{amountLabel(value)}</strong></dd></div>)}
    </dl>
    <dl className="comparison-deltas">
      <Metric label="Selisih vs sebelumnya (penuh)" value={`${signedMoney(comparison.expense.deltaVsPreviousFullCycle)} · ${ratioLabel(comparison.expense.relativeDeltaVsPreviousFullCycle)}`}/>
      {elapsed && <Metric label="Selisih vs sebelumnya" value={signedMoney(comparison.expense.deltaVsPrevious)}/>}
      <Metric label={elapsed ? "Selisih vs median · hari yang sama" : "Selisih vs median"} value={signedMoney(comparison.expense.deltaVsMedian3)}/>
    </dl>
  </div>;
}

export function ChangesTable({ items, comparison, selected, select, colors = null, scope = null }) {
  if (!items.length) return <p className="empty compact">Belum ada pengeluaran kategori pada periode ini atau pembandingnya.</p>;
  const elapsed = comparison.mode === "ELAPSED_DAYS";
  const prevLabel = elapsed ? `Sebelumnya · ${scope?.previousDays ? `${scope.previousDays} hari` : "hari yang sama"}` : "Sebelumnya · penuh";
  const medianLabel = elapsed ? "Median 3 siklus · hari yang sama" : "Median 3 siklus";
  const deltaLabel = "Selisih vs sebelumnya";
  const medianDeltaLabel = elapsed ? "Selisih vs median · hari yang sama" : "Selisih vs median";
  const contribLabel = elapsed ? "Kontribusi selisih" : "Kontribusi selisih total";
  return <>
    <div className="review-table-wrap" tabIndex={0} role="region" aria-label="Perbandingan kategori lengkap, geser untuk semua kolom"><table className="changes-table">
    <caption>Perubahan kategori. Persentase tanpa pembanding positif ditampilkan sebagai —.{comparison.previousFullCycle ? ` Sebelumnya · penuh: ${measuredLabel(comparison.previousFullCycle)}.` : ""}{scope?.shorter ? ` Siklus lalu tersedia ${scope.previousDays} hari.` : ""}</caption>
    <thead><tr><th scope="col">Kategori / bukti</th><th scope="col">Siklus ini</th><th scope="col">{prevLabel}</th><th scope="col">{medianLabel}</th><th scope="col">{deltaLabel}</th><th scope="col">{medianDeltaLabel}</th><th scope="col">{contribLabel}</th>{elapsed && <><th scope="col">Sebelumnya · penuh</th><th scope="col">Selisih vs penuh</th></>}</tr></thead>
    <tbody>{items.map(item => { const key = categoryKey(item); const color = colors?.get(key) || OTHER_CATEGORY_COLOR; const swatch = colors ? <i className="heat-swatch" aria-hidden="true" style={{ "--cat": color }}/> : null; return <tr key={key} data-selected={selected === key}>
      <th scope="row"><button className="change-button" type="button" aria-haspopup="dialog" aria-controls="category-drawer" onClick={event => select(key, event.currentTarget)}>{swatch}<span>{item.name}</span></button></th>
      <td data-label="Siklus ini">{money(item.amount)}</td><td data-label={prevLabel}>{amountLabel(item.previous)}</td><td data-label={medianLabel}>{amountLabel(item.median3)}</td>
      <td data-label={deltaLabel}><span>{signedMoney(item.deltaVsPrevious)}<small>{ratioLabel(item.relativeDeltaVsPrevious)}</small></span></td>
      <td data-label={medianDeltaLabel}><span>{signedMoney(item.deltaVsMedian3)}<small>{ratioLabel(item.relativeDeltaVsMedian3)}</small></span></td>
      <td data-label={contribLabel}>{ratioLabel(item.contributionToExpenseChange)}</td>
      {elapsed && <><td data-label="Sebelumnya · penuh">{amountLabel(item.previousFullCycle)}</td><td data-label="Selisih vs penuh"><span>{signedMoney(item.deltaVsPreviousFullCycle)}<small>{ratioLabel(item.relativeDeltaVsPreviousFullCycle)}</small></span></td></>}
    </tr>; })}</tbody>
  </table></div></>;
}

export function CategoryHeatmap({ facts, mode = "FULL", colors = null, selectedCategory = "", onSelectCategory }) {
  const sameDay = facts.categoryHistory?.sameDay;
  const scope = comparisonScope(facts);
  const heat = buildHeatmap(facts.categoryHistory, facts.history, mode, { selectedCategory, selectable: facts.categoryChanges.map(item => item.id || "uncategorized") });
  if (!heat) return <p className="empty compact">Matriks kategori belum tersedia untuk siklus ini.</p>;
  const deltaLabel = heat.mode === "SAME_DAY" ? "Selisih vs siklus lalu, hari yang sama" : "Selisih vs siklus lalu";
  const runningColumn = heat.columns.find(column => column.running);
  const selectedColumn = heat.columns.find(column => column.selected);
  const measured = heat.columns.map(column => column.measuredDays).filter(day => day != null);
  const daysVary = heat.mode === "SAME_DAY" && new Set(measured).size > 1;
  const scopeNotes = heat.mode === "SAME_DAY"
    ? [
      selectedColumn && selectedColumn === runningColumn
        ? selectedColumn.measuredDays != null ? `Siklus berjalan (ditinjau): ${selectedColumn.measuredDays} hari pertama` : ""
        : [selectedColumn?.measuredDays != null ? `Siklus ditinjau: ${selectedColumn.measuredDays} hari pertama` : "", runningColumn?.measuredDays != null ? `Siklus berjalan: ${runningColumn.measuredDays} hari pertama` : ""].filter(Boolean).join(" · "),
      !selectedColumn?.measuredDays && !runningColumn?.measuredDays && scope.currentDays ? `Dipotong hingga ${scope.currentDays} hari pertama` : "",
      daysVary ? "h = hari yang diukur" : "",
    ].filter(Boolean)
    : [];
  const narrowNote = heat.mode === "SAME_DAY" ? (scopeNotes.length ? `${scopeNotes.join(" · ")}.` : "") : (runningColumn ? "Kolom berjalan belum penuh." : "");
  return <div className="heat-section">
    <p className="review-description">{heat.mode === "SAME_DAY" ? `${scope.label}${scope.shorter ? ` · siklus lalu tersedia ${scope.previousDays} hari` : ""}. Tiap siklus dipotong menurut hari tersedia.` : "Total akhir tiap siklus. Kolom berjalan ditandai garis putus-putus dan tidak ikut pewarnaan karena belum selesai."}</p>
    {narrowNote && <p className="heat-narrow-note">{narrowNote}</p>}
    <div className="heat-wrap" tabIndex={0} role="region" aria-label="Pengeluaran per kategori dan siklus, geser untuk semua kolom">
      <table className="heat-table">
        <caption className="visually-hidden">Pengeluaran bersih per kategori untuk setiap siklus gaji, dalam jutaan rupiah. {deltaLabel}.</caption>
        <thead><tr>
          <th scope="col" className="heat-unit">Rp juta · {heat.mode === "SAME_DAY" ? scope.label : "total siklus"}</th>
          {heat.columns.map(column => <th key={column.start} scope="col" data-selected={column.selected || undefined} data-running={column.untinted || undefined} aria-current={column.selected ? "true" : undefined}>
            <b>{columnMonth(column.start)}</b><small>{column.subhead}</small>
            {daysVary && column.measuredDays != null && <span className="heat-col-days" aria-hidden="true">{column.measuredDays} h</span>}
          </th>)}
          <th scope="col" className="heat-delta-head">{deltaLabel}</th>
        </tr></thead>
        <tbody>
          {heat.rows.map(row => {
            const color = row.muted ? OTHER_CATEGORY_COLOR : (colors?.get(row.key) || OTHER_CATEGORY_COLOR);
            const swatch = row.muted || colors ? <i className="heat-swatch" aria-hidden="true" style={{ "--cat": color }}/> : null;
            return <tr key={row.key} data-selected-row={row.selected || undefined}>
              <th scope="row">
                {row.selectable && onSelectCategory
                  ? <button type="button" className="heat-row-button" aria-pressed={row.selected} aria-label={`Buka bukti ${row.name}`} onClick={() => onSelectCategory(row.id)}>{swatch}<span>{row.name}</span></button>
                  : <span className="heat-name" data-muted={row.muted || undefined}>{swatch}{row.name}</span>}
                <small className="heat-row-delta"><Delta value={row.delta} label={deltaLabel}/></small>
              </th>
              {heat.columns.map((column, index) => <td key={column.start} className="heat-amount" data-selected={column.selected || undefined} data-running={column.untinted || undefined}>
                <span className="heat-cell" title={money(row.amounts[index])} style={{ "--tint": row.tints[index] }}>{compactMillions(row.amounts[index])}</span>
              </td>)}
              <td className="heat-delta"><Delta value={row.delta}/></td>
            </tr>;
          })}
        </tbody>
        <tfoot><tr>
          <th scope="row">Total pengeluaran bersih</th>
          {heat.columns.map((column, index) => <td key={column.start} className="heat-amount" data-selected={column.selected || undefined} data-running={column.untinted || undefined} title={money(heat.total.amounts[index])}>{compactMillions(heat.total.amounts[index])}</td>)}
          <td className="heat-delta"><Delta value={heat.total.delta}/></td>
        </tr></tfoot>
      </table>
    </div>
    <p className="heat-legend">Warna sel: besar relatif dalam satu baris (lebih gelap = lebih besar), bukan baik atau buruk. Klik baris untuk membuka kategori (tempat belanja &amp; transaksi).</p>
  </div>;
}

function MerchantDelta({ value }) {
  const delta = deltaView(value ?? null, { lowerIsBetter: true });
  if (delta.empty) return <span className="merchant-row-delta" data-tone="none">—</span>;
  if (delta.zero) return <span className="merchant-row-delta" data-tone="none">sama</span>;
  return <span className="merchant-row-delta" data-tone={delta.tone}>
    {delta.mark && <span aria-hidden="true">{delta.mark} </span>}
    {delta.word && <span className="visually-hidden">{delta.word} </span>}
    {delta.text}
  </span>;
}

export function MerchantCard({ facts = null, items = null, hrefFor = null, caption = "", emptyMessage = "Belum ada tempat belanja pendukung pada siklus ini.", stale = false, scopeKey = "", showAll = false }) {
  const hasFacts = Boolean(facts);
  const comparison = comparisonScope(facts || {});
  const early = hasFacts && isComparisonTooEarly(facts);
  const basisField = facts?.period?.state === "ACTIVE" ? "previous" : "previousFullCycle";
  const hasBaseline = hasFacts && Boolean(facts.comparison?.[basisField]);
  const showDelta = hasFacts && hasBaseline && !early;
  const list = hasFacts ? merchantBars(facts.merchantRanking) : merchantBars({ rows: Array.isArray(items) ? items : [] });
  const rows = list?.rows || [];
  const other = hasFacts ? merchantOther(list?.other) : null;
  const entries = other ? [...rows, { ...other, key: "other", other: true }] : rows;
  const empty = !list || !entries.length;
  const totalNumber = Number(hasFacts ? (facts.merchantRanking?.total?.amount ?? facts.cashflow?.expense) : undefined);
  const scopeLabel = hasFacts
    ? (showDelta ? `Pengeluaran bersih menurut tempat belanja, dibandingkan ${comparison.shorter ? `siklus lalu (${comparison.previousDays} hari tersedia)` : (list?.compareLabel || "siklus lalu").toLowerCase()}.` : "Pengeluaran bersih menurut tempat belanja, dari terbesar.")
    : "";
  const linkFor = item => {
    if (!item.id) return "";
    if (hasFacts) return transactionHref(facts.period, { merchantId: item.id });
    return hrefFor ? hrefFor(item) : "";
  };
  const width = item => hasFacts ? shareWidth(item, totalNumber) : item.length;
  const listKey = hasFacts ? facts.period?.start || "" : scopeKey;
  return <section id="merchants" className={`surface dash-card merchant-card${!hasFacts ? " calendar-section" : ""}`} data-stale={stale ? "true" : undefined} aria-busy={stale || undefined} aria-labelledby="merchants-title">
    <div className="dash-card-head">
      <div>
        <SectionTitle id="merchants-title" title="Tempat belanja teratas"/>
        {scopeLabel && <p className="merchant-scope">{scopeLabel}</p>}
      </div>
    </div>
    {empty ? <p className="empty compact">{emptyMessage}</p> : <ListPreview key={listKey} items={entries} label="Tempat belanja teratas" showAll={showAll}>
      {(visible, id) => <ul id={id} className="merchant-list" aria-label="Tempat belanja teratas">
        {visible.map(item => {
          const href = item.other ? "" : linkFor(item);
          const name = item.other ? `Tempat belanja lain${other.merchantCount > 0 ? ` · ${other.merchantCount}` : ""}` : item.name;
          return <li key={item.key} className="merchant-item" data-other={item.other ? "" : undefined} data-no-delta={!showDelta || undefined}>
            <span className="merchant-item-name">
              {href ? <a href={href}>{name}</a> : <span>{name}</span>}
              {item.notNamed && <small>tanpa nama penerima</small>}
            </span>
            <span className="merchant-item-amount">{amountLabel(item.amount)}{!item.other && hasFacts && item.shareOfExpense != null && <small className="merchant-item-share">{ratioLabel(item.shareOfExpense)}</small>}</span>
            <span className="merchant-item-bar" aria-hidden="true"><i style={{ width: `${width(item) * 100}%` }}/></span>
            {showDelta && <MerchantDelta value={item.deltaVsPrevious}/>}
          </li>;
        })}
      </ul>}
    </ListPreview>}
    {caption && <p className="dash-caption">{caption}</p>}
  </section>;
}

export function HouseholdSection({ members = [], showHeading = true }) {
  const rows = householdRows(members);
  const hasCounts = rows.some(item => item.count != null);
  const content = <>
    <p className="review-description">Siapa yang memulai pencatatan, ketika diketahui. Bukan peringkat tanggung jawab atau perbandingan kebiasaan.</p>
    {rows.length ? <>
      {rows.some(item => item.share != null) && <div className="household-bar" role="img" aria-label="Porsi pengeluaran bersih menurut pencatat">
        {rows.map(item => <i key={item.key} data-tint={item.tint} style={{ flexGrow: item.share ?? 0 }}/>)}
      </div>}
      <ul className="household-list" data-no-count={!hasCounts || undefined}>
        {rows.map(item => <li key={item.key}>
          <span className="household-avatar" data-tint={item.tint} aria-hidden="true">{item.initial}</span>
          <span className="household-name">{item.name}{item.automatic && <small>otomatis</small>}</span>
          {hasCounts && <span className="household-count">{item.count != null ? `${item.count} transaksi` : ""}</span>}
          <span className="household-amount">{money(item.amount)}</span>
          <span className="household-share">{ratioLabel(item.shareOfExpense)}</span>
        </li>)}
      </ul>
      <p className="heat-legend">Urutan tetap: otomatis dulu, lalu anggota menurut nama. Tanpa perbandingan antar siklus.</p>
    </> : <p className="empty compact">Belum ada pengeluaran yang dapat diatribusikan.</p>}
  </>;
  if (!showHeading) return content;
  return <section id="household" className="family-talk-part" aria-labelledby="household-title">
    <h3 id="household-title">Catatan keluarga</h3>
    {content}
  </section>;
}
