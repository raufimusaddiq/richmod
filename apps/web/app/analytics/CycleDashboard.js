import { useEffect, useState } from "react";
import { CyclePaceChart } from "../components/Charts";
import CountUp from "../components/CountUp";
import HomeChart from "../components/HomeChart";
import { paceCurves, paceReferences } from "../lib/cycleLedger";
import { baselineFor, deltaView, isComparisonTooEarly, kpiCells, shouldShowLastCycleCard, unsignedPercentText } from "../lib/cycleKpi";
import { cycleRangeLabel } from "../lib/cycleDates";
import { isBlockingQuality, measuredLabel, qualityCopy, splitDataQuality, transactionHref } from "../lib/cycleReview";
import { categoryKey } from "../lib/cycleWhere";
import { dayLabel } from "../lib/chartData";
import { money } from "../lib/format";
import { SectionTitle } from "./shared";

const qualityHref = (blocker, period) => blocker.kind === "UNCATEGORIZED_EXPENSE" ? transactionHref(period, { type: "EXPENSE", categoryId: "uncategorized" }) : blocker.action === "/wealth" ? "/analytics?view=wealth" : ["/inbox", "/inbox?view=actions", "/settings"].includes(blocker.action) ? blocker.action : "/inbox";
const counted = ["OPEN_REVIEWS", "UNCATEGORIZED_EXPENSE", "PROCESSING_INCOMPLETE"];

export function NoticeStrip({ facts }) {
  const calendar = facts.period.kind !== "SALARY_CYCLE";
  const { blocking } = splitDataQuality(facts.dataQuality);
  if (!blocking.length && !calendar) return null;
  return <aside className="notice-strip" aria-label="Data belum lengkap">
    <h2>Data belum lengkap</h2>
    <ul>
      {calendar && <li><span>Menampilkan bulan kalender sementara. Belum ada gaji utama terkonfirmasi untuk menentukan siklus.</span></li>}
      {blocking.map(blocker => {
        const [label, action] = qualityCopy[blocker.kind] || ["Data tinjauan perlu dilengkapi", "Buka Kotak Tinjauan"];
        return <li key={blocker.kind}><span>{counted.includes(blocker.kind) ? `${blocker.count} ` : ""}{label}{blocker.amount != null && ` (${money(blocker.amount)})`}</span><a href={qualityHref(blocker, facts.period)}>{action}</a></li>;
      })}
    </ul>
  </aside>;
}

export function QualityFooter({ facts, step, openTrigger = 0 }) {
  const [open, setOpen] = useState(step === "quality");
  const calendar = facts.period.kind !== "SALARY_CYCLE";
  const items = facts.dataQuality || [];
  const { blocking, advisory } = splitDataQuality(items);
  const totalCount = items.length + (calendar ? 1 : 0);

  useEffect(() => {
    setOpen(step === "quality");
  }, [step]);

  useEffect(() => {
    if (openTrigger > 0) setOpen(true);
  }, [openTrigger]);

  useEffect(() => {
    const reveal = () => {
      if (window.location.hash === "#quality") setOpen(true);
    };
    reveal();
    window.addEventListener("hashchange", reveal);
    return () => window.removeEventListener("hashchange", reveal);
  }, []);

  const summaryNote = totalCount === 0
    ? "Tidak ada kendala"
    : blocking.length && advisory.length
      ? `${blocking.length + (calendar ? 1 : 0)} kendala · ${advisory.length} informasi`
      : blocking.length || calendar
        ? `${blocking.length + (calendar ? 1 : 0)} hal · perlu ditinjau`
        : `${advisory.length} hal · informasi`;

  return <section id="quality" className="review-section" aria-labelledby="quality-title">
    <details className="report-disclosure" open={open} onToggle={event => setOpen(event.currentTarget.open)}>
      <summary><h2 id="quality-title" tabIndex={-1}>{step === "quality" ? "Catatan yang perlu diperiksa" : "Kelengkapan data"}</h2><span>{summaryNote}</span></summary>
      <div className="report-disclosure-body">
        {totalCount === 0
          ? <p>Tidak ada catatan yang perlu diperiksa untuk periode ini.</p>
          : <>
            <ul className="review-quality">
              {calendar && <li>
                <div><strong className="quality-tag" data-severity="block">Menghalangi</strong><p>Menampilkan bulan kalender sementara. Belum ada gaji utama terkonfirmasi untuk menentukan siklus.</p></div>
                <a href="/settings">Buka pengaturan</a>
              </li>}
              {items.map(item => {
                const [label, action] = qualityCopy[item.kind] || ["Data tinjauan perlu dilengkapi", "Buka Kotak Tinjauan"];
                const block = isBlockingQuality(item.kind);
                return <li key={item.kind}>
                  <div>
                    <strong className="quality-tag" data-severity={block ? "block" : "info"}>{block ? "Menghalangi" : "Info"}</strong>
                    <p>{counted.includes(item.kind) ? `${item.count} ` : ""}{label}{item.amount != null && ` (${money(item.amount)})`}</p>
                  </div>
                  <a href={qualityHref(item, facts.period)}>{action}</a>
                </li>;
              })}
            </ul>
            <p className="dash-caption">Cocokkan setiap catatan dengan buktinya sebelum mengambil keputusan.</p>
          </>}
      </div>
    </details>
  </section>;
}

export function LastCycleCard({ facts, meeting = false, onReviewPrevious }) {
  if (meeting || !shouldShowLastCycleCard(facts)) return null;
  const prev = facts.previousCycle;
  const delta = deltaView(prev.deltaVsPreviousFullCycle ?? null, { relative: prev.relativeDeltaVsPreviousFullCycle ?? null, lowerIsBetter: true });
  const percent = unsignedPercentText(prev.relativeDeltaVsPreviousFullCycle);
  const range = cycleRangeLabel({ start: prev.start, end: prev.end });
  return <section id="last-cycle" className="surface dash-card last-cycle-card" aria-labelledby="last-cycle-title">
    <div className="dash-card-head">
      <div>
        <SectionTitle id="last-cycle-title" title="Siklus lalu sudah ditutup"/>
        <p className="takeaway">Minggu pertama siklus baru: tutup dulu siklus {range}.</p>
      </div>
    </div>
    <dl className="last-cycle-facts">
      <div>
        <dt>Pengeluaran bersih</dt>
        <dd>{money(prev.expense)}</dd>
        {prev.days != null && <small>{prev.days} hari</small>}
      </div>
      <div>
        <dt>vs siklus sebelumnya</dt>
        <dd data-tone={delta.tone}>
          {delta.empty ? "—" : delta.zero ? "Sama" : <>{delta.mark && <span aria-hidden="true">{delta.mark} </span>}{delta.word && <span className="visually-hidden">{delta.word} </span>}{percent || delta.text}</>}
        </dd>
        {!delta.empty && !delta.zero && percent && <small>{delta.text} (total)</small>}
      </div>
      <div>
        <dt>Ditabung</dt>
        <dd>{money(prev.savingsAllocated)}</dd>
      </div>
      <div>
        <dt>Sisa belum dialokasikan</dt>
        <dd>{money(prev.unallocatedSurplus)}</dd>
        <small>Sisa setelah ditabung dan pengeluaran. Belum tentu perlu tindakan.</small>
      </div>
    </dl>
    <div className="last-cycle-actions">
      <button type="button" onClick={() => onReviewPrevious(prev.start)}>Tinjau siklus lalu · 7 langkah</button>
      <span className="kpi-sub">Kartu ini tampil di hari ke-1 sampai ke-7.</span>
    </div>
  </section>;
}

export function KpiStrip({ facts, updated = 0 }) {
  const cells = kpiCells(facts);
  return <section id="position" className="kpi-strip" aria-labelledby="position-title" data-updated={updated || undefined}>
    <h2 id="position-title" className="visually-hidden" tabIndex={-1}>Posisi siklus</h2>
    <dl key={updated} className="surface">
      {cells.map(cell => <div key={cell.key} className="kpi-cell" data-lead={cell.lead || undefined}>
        <dt>{cell.label}</dt>
        <dd><CountUp text={cell.value}/></dd>
        {cell.verdict && <p className="kpi-verdict">{cell.verdict}</p>}
        {cell.chips?.length > 0 && <div className="kpi-chips">
          {cell.chips.map(chip => <span key={chip.key} className="kpi-chip" data-tone={chip.tone}>
            {chip.mark && <span aria-hidden="true">{chip.mark} </span>}
            {chip.word && <span className="visually-hidden">{chip.word} </span>}
            {chip.text}
          </span>)}
        </div>}
        {cell.emptyComparison && <p className="kpi-sub">{cell.emptyComparison}</p>}
        {cell.sub && <p className="kpi-sub">{cell.sub}</p>}
        {cell.footnote && <p className="kpi-sub">{cell.footnote}</p>}
      </div>)}
    </dl>
  </section>;
}

export function MoneyCell({ facts, meeting = false }) {
  const { cashflow } = facts;
  const surplus = cashflow.unallocatedSurplus;
  const titleId = meeting ? "position-title" : "money-title";
  const calcRows = [
    ["Pemasukan", money(cashflow.income)],
    ["Pengeluaran bersih", money(cashflow.expense)],
    ["Ditabung", money(cashflow.savingsAllocated)],
    ["Arus kas bersih", money(cashflow.netCashflow)],
    ["Sisa belum dialokasikan", money(surplus)],
  ];
  return <section id={meeting ? "position" : "money"} className="money-cell" aria-labelledby={titleId}>
    <div className="money-cell-head">
      <h2 id={titleId} tabIndex={-1}>{meeting ? "Sisa uang" : "Sisa uang periode ini"}</h2>
      <details className="calc-disclosure">
        <summary>Cara menghitung</summary>
        <dl className="calc-rows">{calcRows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
        <p className="dash-caption">Sisa belum dialokasikan adalah pemasukan dikurangi pengeluaran bersih dan tabungan yang sudah dialokasikan. Transfer antar-akun tidak masuk pengeluaran.</p>
      </details>
    </div>
    <p className="money-cell-amount"><CountUp text={money(surplus)}/></p>
    <p className="money-cell-note">{facts.period.state === "CLOSED" ? `Periode ${measuredLabel(facts.period)} sudah berakhir.` : `Berjalan${facts.spendingShape?.days ? ` · hari ke-${facts.spendingShape.days}` : ""} · ${measuredLabel(facts.period)}.`} Sisa setelah menabung dan membayar pengeluaran.</p>
    {facts.daily.length > 0 && facts.daily.every(day => day.netCashflow != null) && <HomeChart key={facts.period.start} items={facts.daily} summaryOnly/>}
  </section>;
}

export function MoneyBreakdown({ facts, onOpenCategory, meeting = false }) {
  const { cashflow } = facts;
  const basis = baselineFor(facts.period, facts.spendingShape?.days);
  const early = isComparisonTooEarly(facts);
  const hasBaseline = Boolean(facts.comparison?.previousFullCycle || facts.comparison?.previous);
  const total = expenseDeltaView(facts, basis);
  const top = !early && hasBaseline ? changesTop(facts, basis) : null;
  return <section id="money-breakdown" className="paired-cell">
      <h3>Ke mana uangnya?</h3>
      <dl className="paired-rows">
        <div><dt>Pemasukan</dt><dd>{money(cashflow.income)}</dd></div>
        <div><dt>Ditabung</dt><dd>{money(cashflow.savingsAllocated)}</dd></div>
        <div><dt>Pengeluaran bersih</dt><dd>{money(cashflow.expense)}</dd></div>
      </dl>
      {!meeting && <><h3>{early ? "Belanja" : total.empty ? "Belanja" : total.zero ? "Belanja tetap sama" : <>Belanja <span className="paired-direction" data-tone={total.tone}><span aria-hidden="true">{total.mark} </span>{total.word} {total.text}</span></>}</h3>
      {early
        ? <p className="paired-copy">Perbandingan kategori mulai hari ke-4.</p>
        : total.empty || !hasBaseline
          ? <p className="paired-copy">Belum ada pembanding untuk perubahan belanja.</p>
          : top
            ? <><p className="paired-copy">Perubahan terbesar ada di kategori {top.name.toLowerCase()}. Pengeluaran <span className="paired-direction" data-tone={top.view.tone}><span aria-hidden="true">{top.view.mark} </span>{top.view.word} {top.view.text}</span> {basis.label}.</p>
              {top.selectable && <button type="button" className="paired-open" aria-haspopup="dialog" aria-controls="category-drawer" onClick={event => onOpenCategory?.(categoryKey(top), event.currentTarget)}>Lihat {top.name.toLowerCase()} →</button>}</>
            : <p className="paired-copy">{total.zero ? "Total pengeluaran sama dengan pembanding ini." : "Belum ada perubahan kategori pada pembanding ini."}</p>}
      </>}
  </section>;
}

const absBig = value => {
  try { const n = BigInt(String(value).trim().split(".")[0] || "0"); return n < 0n ? -n : n; } catch { return null; }
};
const isZeroBig = value => { const n = absBig(value); return n === 0n; };

function expenseDeltaView(facts, basis) {
  const value = facts.comparison?.expense?.[basis.delta];
  if (value == null) return { empty: true, tone: "none", mark: "", word: "", text: "—" };
  if (isZeroBig(value)) return { zero: true, tone: "none", mark: "", word: "tetap sama", text: money("0") };
  const negative = String(value).trim().startsWith("-");
  return { tone: negative ? "good" : "bad", mark: negative ? "▼" : "▲", word: negative ? "lebih rendah" : "lebih tinggi", text: money(String(value).replace(/^-/, "").replace(/^\+/, "")), negative };
}

function changesTop(facts, basis) {
  const items = (facts.categoryChanges || []).filter(item => {
    const value = item?.[basis.delta];
    return value != null && absBig(value) != null && !isZeroBig(value);
  });
  items.sort((a, b) => {
    const x = absBig(b[basis.delta]), y = absBig(a[basis.delta]);
    return x > y ? 1 : x < y ? -1 : 0;
  });
  const item = items[0];
  if (!item) return null;
  const negative = String(item[basis.delta]).trim().startsWith("-");
  return { ...item, selectable: Boolean(item.merchants?.length || item.transactions?.length) || Boolean(item.id) && (facts.categoryChanges || []).some(candidate => categoryKey(candidate) === categoryKey(item) && (candidate.merchants?.length || candidate.transactions?.length)), view: { tone: negative ? "good" : "bad", mark: negative ? "▼" : "▲", word: negative ? "lebih rendah" : "lebih tinggi", text: money(String(item[basis.delta]).replace(/^-/, "").replace(/^\+/, "")) } };
}

export function PaceCard({ facts, step }) {
  const { comparison, period, pace, spendingShape } = facts;
  const median = pace?.median3 != null;
  const curves = paceCurves(pace);
  const previousCurve = curves.previous ?? [];
  const medianCurve = curves.median ?? [];
  const closed = period.state === "CLOSED";
  const prevStart = comparison?.previousFullCycle?.start;
  const prevDays = prevStart ? facts.history?.find(item => item.start === prevStart)?.days ?? null : null;
  return <section id="spending-shape" className="surface dash-card pace-card" aria-labelledby="shape-title">
    <div className="dash-card-head">
      <div>
        <SectionTitle id="shape-title" title="Laju pengeluaran"/>
        {facts.takeaways?.pace && <p className="takeaway">{facts.takeaways.pace}</p>}
      </div>
      <ul className="dash-legend" aria-label="Keterangan grafik">
        <li data-series="current"><i aria-hidden="true"/>Siklus ini{closed && spendingShape?.days ? ` (${spendingShape.days} hari)` : ""}</li>
        {comparison.previousFullCycle && <li data-series="previous"><i aria-hidden="true"/>Siklus lalu ({prevDays ? `${prevDays} hari` : measuredLabel(comparison.previousFullCycle)})</li>}
        {median && <li data-series="median"><i aria-hidden="true"/>Median 3 siklus</li>}
      </ul>
    </div>
    <CyclePaceChart items={facts.daily} references={paceReferences(facts)} pace={pace} period={period} height={210}/>
    <details className="review-daily" open={step === "spending-shape" || undefined}><summary>Tabel laju › <small>kumulatif per hari</small></summary>
      <p className="dash-caption">Total pengeluaran bersih kumulatif sejak awal siklus, setelah refund, dalam Rp juta; transfer tidak termasuk. Garis berhenti di data terakhir dan tidak ada proyeksi.{!comparison.median3Available && ` Median 3 siklus tampil setelah 3 siklus penuh (${comparison.eligibleCycles}/3).`}</p>
      <div className="review-table-wrap" tabIndex={0} role="region" aria-label="Nilai laju pengeluaran, geser untuk semua kolom"><table>
        <caption className="visually-hidden">Total pengeluaran bersih sampai setiap hari siklus</caption>
        <thead><tr><th scope="col">Hari</th><th scope="col">Tanggal</th><th scope="col">Siklus ini</th>{previousCurve.length > 0 && <th scope="col">Siklus lalu</th>}{medianCurve.length > 0 && <th scope="col">Median 3 siklus</th>}</tr></thead>
        <tbody>{facts.daily.map((day, index) => <tr key={day.period}>
          <th scope="row" data-row-prefix="Hari ">{index + 1}</th>
          <td data-label="Tanggal">{dayLabel(day.period)}</td>
          <td data-label="Siklus ini">{day.cumulativeExpense == null ? "—" : money(day.cumulativeExpense)}</td>
          {previousCurve.length > 0 && <td data-label="Siklus lalu">{previousCurve[index] == null ? "—" : money(previousCurve[index])}</td>}
          {medianCurve.length > 0 && <td data-label="Median 3 siklus">{medianCurve[index] == null ? "—" : money(medianCurve[index])}</td>}
        </tr>)}</tbody>
      </table></div>
    </details>
  </section>;
}
