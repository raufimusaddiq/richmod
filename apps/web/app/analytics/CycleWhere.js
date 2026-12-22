import { useEffect, useRef, useState } from "react";
import { CycleSpendingPatternChart } from "../components/Charts";
import ListPreview from "../components/ListPreview";
import { averageDailyText, baselineFor, isComparisonTooEarly, signedValue } from "../lib/cycleKpi";
import { buildLedger } from "../lib/cycleLedger";
import { amountLabel, ratioLabel, transactionHref } from "../lib/cycleReview";
import { categoryColorFor, categoryColorMap, categoryKey, comparisonScope, partialDay } from "../lib/cycleWhere";
import { trapKeyDown } from "../lib/focusTrap";
import { dayLabel } from "../lib/chartData";
import { dateTime, money, typeLabel } from "../lib/format";
import { SectionTitle } from "./shared";
import { CategoryHeatmap } from "./CycleSections";

export function DailyTable({ facts, step = "" }) {
  const rows = Array.isArray(facts.daily) ? facts.daily : [];
  if (!rows.length) return null;
  const period = { ...facts.period, reviewStep: step };
  const hasActivity = item => [item.expense, item.grossExpense, item.refund].some(value => Number(value || 0) !== 0);
  return <>
    <p className="dash-caption">Pengeluaran bersih setelah pengembalian dana.{facts.period?.state === "ACTIVE" ? " Hari berjalan belum penuh." : ""}</p>
    <ListPreview key={facts.period?.start || ""} items={rows} label="Pengeluaran harian" tail showAll={step === "spending-shape"}>
      {(visible, id) => <div id={id} className="review-table-wrap" tabIndex={0} role="region" aria-label="Nilai pengeluaran harian"><table className="preview-table">
        <caption className="visually-hidden">Pengeluaran bersih harian</caption>
        <thead><tr><th scope="col">Tanggal</th><th scope="col">Pengeluaran</th><th scope="col">Pengembalian dana</th><th scope="col">Total sampai hari ini</th></tr></thead>
        <tbody>{visible.map(item => <tr key={item.period}>
          <th scope="row">{hasActivity(item) ? <a href={transactionHref(period, { from: item.period, to: item.period })} aria-label={`Lihat pengeluaran ${dayLabel(item.period)}`}>{dayLabel(item.period)}</a> : dayLabel(item.period)}</th>
          <td className="preview-amount" data-label="Pengeluaran">{amountLabel(item.expense)}</td>
          <td className="preview-refund" data-label="Pengembalian dana">{amountLabel(item.refund)}</td>
          <td className="preview-total" data-label="Total sampai hari ini">{item.cumulativeExpense == null ? "—" : amountLabel(item.cumulativeExpense)}</td>
        </tr>)}</tbody>
      </table></div>}
    </ListPreview>
  </>;
}

export function DailyCard({ facts, step, controls = null }) {
  const average = averageDailyText(facts.spendingShape);
  const shape = facts.spendingShape;
  const partial = partialDay(facts.period, facts.daily);
  const hasBars = facts.daily.some(item => Number(item.expense || 0) !== 0);

  return <section id="daily" className="surface dash-card daily-card" aria-labelledby="daily-title">
    <div className="dash-card-head">
      <div className="dash-card-heading">
        <SectionTitle id="daily-title" title={step === "spending-shape" ? "Belanja harian" : "Ritme harian"}/>
      </div>
      {controls}
    </div>
    <div className="daily-meta">
      <dl className="daily-facts cycle-daily-facts" aria-label="Ringkasan harian">
        <div><dt>Rata-rata</dt><dd>{average != null ? amountLabel(average) : "—"}</dd></div>
        <div><dt>Hari terbesar</dt><dd>{shape?.peakDay ? <>{amountLabel(shape.peakExpense)}<small> · {dayLabel(shape.peakDay)}{shape.peakShareOfExpense != null && ` · ${ratioLabel(shape.peakShareOfExpense)}`}</small></> : "—"}</dd></div>
        <div><dt>Tanpa pengeluaran</dt><dd>{shape?.zeroSpendDays != null ? `${shape.zeroSpendDays} hari` : "—"}</dd></div>
      </dl>
      {hasBars && <ul className="dash-legend" aria-label="Keterangan grafik">
        <li data-series="current"><i aria-hidden="true"/>Pengeluaran</li>
        {shape?.peakDay && <li data-series="peak"><i aria-hidden="true"/>Hari tertinggi</li>}
        {average != null && <li data-series="average"><i aria-hidden="true"/>Rata-rata</li>}
        {partial && <li data-series="partial"><i aria-hidden="true"/>Hari ini, belum penuh</li>}
      </ul>}
    </div>
    <CycleSpendingPatternChart items={facts.daily} period={{ ...facts.period, reviewStep: step }} average={average} partialDay={partial} peakDay={shape?.peakDay ?? ""} height={150}/>
    {facts.daily.length > 0 && <div className="review-daily">
      <DailyTable facts={facts} step={step}/>
    </div>}
  </section>;
}

export function HistoryCard({ facts, step, selectedCategory, onSelect, onSelectCategory, palette = null }) {
  const sameDay = facts.categoryHistory?.sameDay;
  const early = isComparisonTooEarly(facts);
  const defaultMode = sameDay && !early ? "SAME_DAY" : "FULL";
  const [mode, setMode] = useState(defaultMode);
  const resetMode = useRef(defaultMode);
  resetMode.current = defaultMode;
  useEffect(() => { setMode(resetMode.current); }, [facts.period.start, defaultMode]);

  const effectiveMode = sameDay && !early ? mode : "FULL";
  const colorMap = categoryColorMap(facts, palette);
  const ledger = buildLedger(facts.history, facts.period.start, facts.categoryHistory, colorMap, effectiveMode);
  const columns = ledger.columns;
  const detail = useRef(null);
  useEffect(() => {
    const reveal = () => { if (detail.current && ["#history", "#matrix"].includes(window.location.hash)) detail.current.open = true; };
    reveal();
    window.addEventListener("hashchange", reveal);
    return () => window.removeEventListener("hashchange", reveal);
  }, []);
  if (!columns.length) return null;
  const scope = comparisonScope(facts);
  const isSameDay = ledger.mode === "SAME_DAY";
  const anyRunning = columns.some(column => column.running);
  const alignedDays = columns.every(column => column.elapsedDays === columns[0].elapsedDays);
  const historyScope = isSameDay
    ? `${scope.label}${scope.shorter ? ` · siklus lalu tersedia ${scope.previousDays} hari` : ""}.`
    : anyRunning
      ? "Pengeluaran bersih sepanjang siklus. Siklus berjalan dihitung hingga hari ini."
      : "Pengeluaran bersih sepanjang siklus.";
  return <section id="history" className="surface dash-card history-card" aria-labelledby="history-title">
    <div className="history-head">
      <div>
        <SectionTitle id="history-title" title="Siklus ke siklus"/>
        <p className="history-scope">{historyScope}</p>
      </div>
      {sameDay && !early && <div className="segmented" data-slide role="group" aria-label="Rentang siklus ke siklus">
        <button type="button" className={isSameDay ? "active" : "secondary"} aria-pressed={isSameDay} onClick={() => setMode("SAME_DAY")}>Hingga {scope.currentDays ?? sameDay.elapsedDays ?? "?"} hari</button>
        <button type="button" className={!isSameDay ? "active" : "secondary"} aria-pressed={!isSameDay} onClick={() => setMode("FULL")}>Siklus penuh</button>
      </div>}
    </div>
    <div className="history-table" data-mode={ledger.mode} role="group" aria-label="Pengeluaran bersih per siklus">
      <div className="history-head-row" aria-hidden="true">
        <span>Siklus</span>
        <span>Pengeluaran bersih</span>
        {!isSameDay && <><span>Rata-rata/hari</span><span>Arus kas bersih</span></>}
      </div>
      <ol className="history-rows" aria-label="Pengeluaran bersih per siklus">
        {columns.map(column => {
          const range = isSameDay ? (column.label || column.startLabel) : (column.shortRangeLabel || column.rangeLabel || column.label);
          const label = column.running ? `${column.startLabel || column.label}, berjalan` : (column.rangeLabel || column.label);
          const metrics = isSameDay ? "" : `, rata-rata per hari ${amountLabel(column.averageDailyExpenseRounded)}, arus kas bersih ${signedValue(column.net)}`;
          const cutTag = isSameDay && column.elapsedDays != null && !alignedDays ? `${column.elapsedDays} hari` : null;
          return <li key={column.start} className="history-row" data-selected={column.selected || undefined} data-running={column.running || undefined}>
            <button type="button" aria-pressed={column.selected} aria-label={`Buka siklus ${label}: pengeluaran ${amountLabel(column.expense)}${metrics}`} onClick={() => onSelect(column.start)}>
              <span className="history-cycle">
                <b>{range}</b>
                {(column.running || column.selected || cutTag) && <span className="history-tags">
                  {column.running && <span className="history-tag">berjalan</span>}
                  {column.selected && <span className="history-tag">ditinjau</span>}
                  {cutTag && <span className="history-tag">{cutTag}</span>}
                </span>}
              </span>
              <span className="history-figure">
                <strong>{amountLabel(column.expense)}</strong>
                <span className="history-track" aria-hidden="true">
                  <span key={`${column.start}:${ledger.mode}:${column.expense}:${column.expenseLength}`} className="history-fill" style={{ width: `${column.expenseLength * 100}%` }}>
                    {column.segments.length
                      ? column.segments.map(segment => <i key={segment.key} style={{ flexGrow: segment.weight, background: segment.color }}/>)
                      : <i style={{ flexGrow: 1 }}/>}
                  </span>
                </span>
              </span>
              {!isSameDay && <span className="history-metrics">
                <span className="history-metric"><small>Rata-rata/hari</small><span>{amountLabel(column.averageDailyExpenseRounded)}</span></span>
                <span className="history-metric"><small>Arus kas bersih</small><span>{signedValue(column.net)}</span></span>
              </span>}
            </button>
          </li>;
        })}
      </ol>
    </div>
    <details className="review-daily" ref={detail} open={step === "position" || undefined}>
      <summary>Angka per kategori <small>kategori × siklus, Rp juta</small></summary>
      <div id="matrix" className="matrix-detail">
        <h3 id="matrix-title">Angka per kategori</h3>
        <p className="review-description">{facts.history.length} siklus · {facts.categoryHistory?.rows?.length || 0} kategori + kategori lain</p>
        <CategoryHeatmap key={facts.period.start} facts={facts} mode={ledger.mode} colors={colorMap.colors} selectedCategory={selectedCategory} onSelectCategory={onSelectCategory}/>
      </div>
    </details>
  </section>;
}

export function CategoryDrawer({ item, facts, period, close, triggerRef, palette = null }) {
  const ref = useRef(null);
  const closeRef = useRef(close);
  closeRef.current = close;
  useEffect(() => {
    const opener = triggerRef?.current instanceof HTMLElement ? triggerRef.current : document.activeElement;
    const drawer = ref.current;
    drawer?.focus();
    const onKeyDown = event => trapKeyDown(event, drawer, () => closeRef.current());
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      const active = document.activeElement;
      if (active && active !== document.body && !drawer?.contains(active)) return;
      const target = opener instanceof HTMLElement && opener !== document.body && opener.isConnected ? opener : document.getElementById("where-title");
      target?.focus?.();
    };
  }, [triggerRef]);
  const basis = baselineFor(period, facts.spendingShape?.days);
  const scope = comparisonScope({ ...facts, period });
  const previousLabel = scope.active
    ? (scope.shorter ? `Sebelumnya, ${scope.previousDays} hari tersedia` : `Sebelumnya, ${scope.label.toLowerCase()}`)
    : basis.label.replace(/^vs /, "Sebelumnya, ");
  const key = categoryKey(item);
  const swatchColor = categoryColorMap(facts, palette).colors.get(key) || categoryColorFor(item, palette);
  return <div id="drivers" className="drawer-backdrop category-backdrop" onClick={() => close()}>
    <aside ref={ref} id="category-drawer" tabIndex={-1} className="detail-drawer category-drawer" role="dialog" aria-modal="true" aria-labelledby="drivers-title" onClick={event => event.stopPropagation()}>
      <button type="button" className="drawer-close" aria-label="Tutup rincian kategori" onClick={() => close()}>×</button>
      <h2 id="drivers-title" tabIndex={-1} className="category-drawer-title">{swatchColor && <i className="cat-swatch" aria-hidden="true" style={{ "--cat": swatchColor }}/>}{item.name}</h2>
      <p className="detail-amount">{money(item.amount)}</p>
      <dl className="drawer-facts">
        <div><dt>Porsi pengeluaran</dt><dd>{ratioLabel(item.shareOfExpense)}</dd></div>
        <div><dt>Transaksi</dt><dd>{item.count}</dd></div>
        <div><dt>{previousLabel}</dt><dd>{amountLabel(item[basis.field])}</dd></div>
        <div><dt>Selisih</dt><dd>{amountLabel(item[basis.delta])} · {ratioLabel(item[basis.relative])}</dd></div>
      </dl>
      {scope.shorter && <p className="dash-caption">{scope.label} · siklus lalu tersedia {scope.previousDays} hari.</p>}
      <h3>Tempat belanja</h3>
      {item.merchants.length ? <ul className="drawer-list">{item.merchants.map((merchant, index) => <li key={`${merchant.id}:${index}`}>{merchant.id ? <a href={transactionHref(period, { merchantId: merchant.id, categoryId: key })}>{merchant.name}</a> : <span>{merchant.name}</span>}<strong>{money(merchant.amount)}</strong></li>)}</ul> : <p className="empty compact">Belum ada tempat belanja pendukung.</p>}
      <h3>Transaksi terbesar</h3>
      {item.transactions.length ? <ul className="drawer-list">{item.transactions.map(transaction => <li key={transaction.id}><span>{transaction.merchant}<small>{dateTime(transaction.transactionAt)} · {typeLabel[transaction.type]}</small></span><strong>{money(transaction.amount)}</strong><a className="drawer-open" href={transactionHref(period, { categoryId: key, id: transaction.id })} aria-label={`Buka transaksi ${transaction.merchant}`}>Buka transaksi</a></li>)}</ul> : <p className="empty compact">Tidak ada transaksi terkonfirmasi kategori ini pada periode terpilih.</p>}
      <a className="card-link" href={transactionHref(period, { categoryId: key })}>Lihat transaksi {item.name} dalam periode ini →</a>
    </aside>
  </div>;
}
