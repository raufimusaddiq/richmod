import { useEffect, useRef, useState } from "react";
import useDrawerA11y from "../components/useDrawerA11y";
import { ErrorNotice, Skeleton } from "../components/Feedback";
import ListPreview from "../components/ListPreview";
import { LoadError, useDrawerRecord, useGuardedLoad } from "../lib/useLoadState";
import { money, dateTime, displayDate as shortDate, amountTone } from "../lib/format";
import { cycleRangeLabel } from "../lib/cycleDates";
import Presence from "../components/Presence";
import CountUp from "../components/CountUp";
import { usageRoleLabel, wealthTypeLabel, snapshotSourceLabel } from "../lib/labels";
import { jakartaDateTimeLocal, wealthSnapshotPayload } from "../lib/wealthSnapshot";

const empty = { accounts: [], snapshots: [], latest: null, previous: null, summary: null, currentCycle: null, cycleRecaps: [], observation: null, observations: [] };
const reviewStatusLabel = { CURRENT: "Perlu direkonsiliasi", RESOLVED: "Sudah direkonsiliasi", STALE: "Perlu diperbarui", LEFT_UNALLOCATED: "Dibiarkan belum dialokasikan", NO_LONGER_APPLICABLE: "Tidak berlaku", NOT_REVIEWED: "Belum ditinjau" };

function signedMoney(value) {
  try { return BigInt(value || "0") > 0n ? `+${money(value)}` : money(value); } catch { return money(value); }
}

function trendRows(snapshots) {
  const dayKey = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Jakarta", year: "numeric", month: "2-digit", day: "2-digit" });
  const rows = [...snapshots].reverse().filter(item => !Number.isNaN(Date.parse(item.observedAt))).map(item => {
    const at = new Date(item.observedAt);
    return { id: item.id, observedAt: item.observedAt, raw: String(item.netWorthIdr || "0").trim().split(".")[0] || "0", day: dayKey.format(at), label: dateTime(item.observedAt), timeLabel: at.toLocaleTimeString("id-ID", { timeZone: "Asia/Jakarta", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }), dayLabel: at.toLocaleDateString("id-ID", { timeZone: "Asia/Jakarta", day: "numeric", month: "short" }) };
  });
  const counts = rows.reduce((total, row) => total.set(row.day, (total.get(row.day) || 0) + 1), new Map());
  return rows.map(row => ({ ...row, shortLabel: counts.get(row.day) > 1 ? row.timeLabel : row.dayLabel }));
}

function bigValue(value) {
  try { return BigInt(value || "0"); } catch { return 0n; }
}

function WealthTrend({ rows, selectedId, onSelect }) {
  const scrollerRef = useRef(null), buttonRefs = useRef([]);
  const values = rows.map(row => bigValue(row.raw));
  const positiveMax = values.reduce((top, value) => value > top ? value : top, 0n);
  const negativeMax = values.reduce((top, value) => value < 0n && -value > top ? -value : top, 0n);
  const selected = rows.find(row => row.id === selectedId) || rows[rows.length - 1];
  const index = rows.indexOf(selected);
  const previous = index > 0 ? rows[index - 1] : null;
  const difference = previous ? (bigValue(selected.raw) - bigValue(previous.raw)).toString() : null;
  const baseline = positiveMax + negativeMax === 0n ? 1 : Number((positiveMax * 10000n) / (positiveMax + negativeMax)) / 10000;
  useEffect(() => {
    const scroller = scrollerRef.current, button = buttonRefs.current[index];
    if (!scroller || !button) return;
    const target = button.offsetLeft - (scroller.clientWidth - button.clientWidth) / 2;
    scroller.scrollTo({ left: Math.max(0, target), behavior: "auto" });
  }, [index, rows.length]);
  if (!rows.length) return null;
  return <div className="wealth-trend-chart">
    <div ref={scrollerRef} className="wealth-bars" role="group" aria-label="Catatan kekayaan bersih menurut waktu observasi Jakarta. Pilih catatan untuk melihat nilainya.">
      <span className="wealth-zero-line" aria-hidden="true" style={{ top: `calc((100% - 44px) * ${baseline})` }}/>
      {rows.map((row, rowIndex) => {
        const value = values[rowIndex];
        const fraction = value > 0n && positiveMax > 0n ? Number((value * 10000n) / positiveMax) / 10000 : value < 0n && negativeMax > 0n ? Number((-value * 10000n) / negativeMax) / 10000 : 0;
        const positive = value > 0n, negative = value < 0n;
        const height = positive ? `calc((100% - 44px) * ${baseline} * ${fraction})` : negative ? `calc((100% - 44px) * (1 - ${baseline}) * ${fraction})` : "3px";
        return <button key={row.id} ref={node => { buttonRefs.current[rowIndex] = node; }} type="button" className={`${negative ? "is-negative" : ""}${value === 0n ? " is-zero" : ""}`} aria-pressed={row.id === selected.id} aria-label={`${row.label} waktu Jakarta, kekayaan bersih ${money(row.raw)}`} title={`${row.label} · ${money(row.raw)}`} style={{ "--bar-index": rowIndex, "--trend-baseline": baseline }} onClick={() => onSelect(row.id)}><i aria-hidden="true" className={negative ? "is-below" : positive ? "is-above" : "is-zero-marker"} style={{ height }}/><small aria-hidden="true">{row.shortLabel}</small></button>;
      })}
    </div>
    <p className="wealth-trend-detail" aria-live="polite"><strong>{selected.label} · {money(selected.raw)}</strong>{difference !== null && <span> · {signedMoney(difference)} dibandingkan dengan {previous.label}</span>}{rows.length === 1 && <span> · Baru satu catatan. Perubahan akan tampil setelah catatan berikutnya disimpan.</span>}</p>
  </div>;
}

function accountMeta(item, accountMap) {
  const account = accountMap.get(item.wealthAccountId) || item;
  return [account.institution, wealthTypeLabel[account.wealthType], usageRoleLabel[account.usageRole]].filter(Boolean).join(" · ");
}

function WealthAccountList({ title, total, items, accountMap, liability = false }) {
  return <section className={`wealth-account-group ${liability ? "is-liability" : ""}`}>
    <header><div><span>{title}</span><small>{items.length} akun</small></div><strong className={amountTone(total, liability)}>{money(total)}</strong></header>
    <div className="wealth-account-list">
      <ListPreview key={liability ? "liabilities" : "assets"} items={items} label={`${liability ? "kewajiban" : "aset"} pada catatan ini`}>
        {(visible, id) => <ul id={id} className="wealth-plain-list">{visible.map(item => <li className="wealth-account-row" key={item.wealthAccountId}>
          <div><b>{item.name}</b><small>{accountMeta(item, accountMap) || "Akun kekayaan"}</small></div><strong>{money(item.valueIdr)}</strong>
        </li>)}</ul>}
      </ListPreview>
      {!items.length && <p className="empty compact">Belum ada {liability ? "kewajiban" : "aset"} pada catatan ini.</p>}
    </div>
  </section>;
}

function dropQueryParam(name) {
  const url = new URL(window.location.href);
  if (!url.searchParams.has(name)) return;
  url.searchParams.delete(name);
  window.history.replaceState(null, "", `${url.pathname}${url.search}`);
}

export default function WealthWorkspace({ user, updateSignal = 0 }) {
  const [data, setData] = useState(empty), [error, setError] = useState(""), [trendId, setTrendId] = useState(null);
  const [working, setWorking] = useState(false), [correcting, setCorrecting] = useState(false);
  const drawer = useDrawerRecord(async (id, signal) => {
    const response = await fetch(`/api/v1/wealth/snapshots/${id}`, { signal });
    if (!response.ok) throw new LoadError("Detail catatan posisi belum dapat dimuat.");
    return response.json();
  }, "Detail catatan posisi belum dapat dimuat.");
  const selected = drawer.status === "ready" ? drawer.data : null;
  const beforeSave = useRef(null);
  const drawerRef = useDrawerA11y(drawer.status !== "closed", () => closeSnapshot());
  const [snapshotOpen, setSnapshotOpen] = useState(false);
  const loader = useGuardedLoad(async ({ signal, current }) => {
    const observationId = new URLSearchParams(window.location.search).get("observationId");
    const [accountsResponse, summaryResponse, latestResponse, historyResponse, currentCycleResponse, cycleRecapsResponse, observationResponse, observationsResponse] = await Promise.all([
      fetch("/api/v1/wealth/accounts", { signal }), fetch("/api/v1/wealth/summary", { signal }), fetch("/api/v1/wealth/snapshots/latest", { signal }), fetch("/api/v1/wealth/history", { signal }), fetch("/api/v1/wealth/current-cycle-savings", { signal }), fetch("/api/v1/wealth/cycle-recaps", { signal }), observationId ? fetch(`/api/v1/wealth/observations/${observationId}`, { signal }) : Promise.resolve(null), fetch("/api/v1/wealth/observations", { signal }),
    ]);
    if (![accountsResponse, summaryResponse, latestResponse, historyResponse, currentCycleResponse, cycleRecapsResponse, observationsResponse].every(response => response.ok) || observationResponse && !observationResponse.ok) throw new LoadError("Data kekayaan belum dapat dimuat. Coba lagi.");
    const [accounts, summary, latest, snapshots, currentCycle, cycleRecaps, observation, observations] = await Promise.all([accountsResponse.json(), summaryResponse.json(), latestResponse.json(), historyResponse.json(), currentCycleResponse.json(), cycleRecapsResponse.json(), observationResponse ? observationResponse.json() : null, observationsResponse.json()]);
    if (!current()) return;
    setData({ ...empty, accounts: Array.isArray(accounts) ? accounts : [], snapshots: Array.isArray(snapshots) ? snapshots : [], latest: latest || summary?.latest || null, previous: summary?.previous || null, summary, currentCycle, cycleRecaps: Array.isArray(cycleRecaps) ? cycleRecaps : [], observation, observations: Array.isArray(observations) ? observations : [] });
  }, { fallback: "Data kekayaan belum dapat dimuat. Coba lagi." });
  const load = loader.run;
  const loading = loader.loading || loader.refreshing;
  useEffect(() => { if (user) load(); }, [user, load]);
  useEffect(() => {
    if (!loading && loader.hasLoaded) beforeSave.current = null;
  }, [loading, loader.hasLoaded, data]);
  useEffect(() => {
    const snapshotId = new URLSearchParams(window.location.search).get("snapshotId");
    if (user && snapshotId) openSnapshot(snapshotId);
  }, [user]);

  async function saveSnapshot(event) {
    event.preventDefault();
    if (working) return;
    const formEl = event.currentTarget, form = new FormData(formEl);
    setWorking(true); setError("");
    try {
      const response = await fetch("/api/v1/wealth/snapshots", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(wealthSnapshotPayload(data.accounts, data.observation, form)) });
      if (!response.ok) { setError("Catatan posisi belum dapat disimpan."); return; }
      beforeSave.current = latest ? [latest.netWorthIdr, latest.assetTotalIdr, latest.liabilityTotalIdr] : null; setSnapshotOpen(false); dropQueryParam("observationId");
      await load();
    } catch { setError("Koneksi terputus. Catatan posisi belum disimpan."); }
    finally { setWorking(false); }
  }

  function openSnapshot(id) {
    setError(""); setCorrecting(false);
    return drawer.open(id);
  }

  function closeSnapshot() {
    drawer.close(); setCorrecting(false); dropQueryParam("snapshotId");
  }

  async function correctSnapshot(event) {
    event.preventDefault();
    if (working || !selected) return;
    const form = new FormData(event.currentTarget);
    setWorking(true); setError("");
    try {
      const items = (selected.items || []).map(item => ({ wealthAccountId: item.wealthAccountId, valueIdr: form.get(`value-${item.wealthAccountId}`), quantity: form.get(`quantity-${item.wealthAccountId}`) || null, unit: form.get(`unit-${item.wealthAccountId}`) || null, unitPriceIdr: form.get(`unitPrice-${item.wealthAccountId}`) || null, source: form.get(`source-${item.wealthAccountId}`) || "MANUAL", note: form.get(`note-${item.wealthAccountId}`) || null }));
      const response = await fetch(`/api/v1/wealth/snapshots/${selected.id}`, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ observedAt: selected.observedAt, items }) });
      if (!response.ok) { setError("Koreksi catatan posisi belum dapat disimpan."); return; }
      beforeSave.current = latest ? [latest.netWorthIdr, latest.assetTotalIdr, latest.liabilityTotalIdr] : null; closeSnapshot();
      await load();
    } catch { setError("Koneksi terputus. Koreksi catatan posisi belum disimpan."); }
    finally { setWorking(false); }
  }

  const latest = data.latest || data.snapshots?.[0];
  const moved = (value, index) => Boolean(beforeSave.current) && beforeSave.current[index] !== value;
  const previous = data.summary?.previous || data.previous;
  const previousValues = new Map((latest?.items || []).map(item => [item.wealthAccountId, item.valueIdr]));
  if (data.observation?.resolvedWealthAccountId) previousValues.set(data.observation.resolvedWealthAccountId, data.observation.observedValueIdr);
  const assets = (latest?.items || []).filter(item => item.side === "ASSET");
  const liabilities = (latest?.items || []).filter(item => item.side === "LIABILITY");
  const accountMap = new Map(data.accounts.map(item => [item.id, item]));
  const activeAccounts = data.accounts.filter(item => item.active !== false);
  const showSnapshotForm = snapshotOpen || Boolean(data.observation);
  const rows = trendRows(data.snapshots);
  const owner = user?.household?.role === "OWNER";

  useEffect(() => {
    if (!updateSignal) return;
    setSnapshotOpen(true);
    requestAnimationFrame(() => {
      const section = document.getElementById("wealth-snapshot");
      section?.focus({ preventScroll: true });
      section?.scrollIntoView({ block: "start" });
    });
  }, [updateSignal]);

  return <>
    <div className="wealth-page">
      <div className="wealth-hero-head wealth-toolbar">{owner ? <a className="wealth-manage-link" href="/household?tab=akun#wealth-accounts">Kelola akun kekayaan</a> : <p className="wealth-manage-note">Akun kekayaan dikelola pemilik keluarga.</p>}</div>
      <ErrorNotice message={error || loader.error} retry={error ? undefined : () => load()}/>
      {!loader.hasLoaded && !loader.failed ? <Skeleton cards={3} rows={3}/> : !loader.hasLoaded ? null : <>
        {!latest ? <section className="surface wealth-empty"><span className="eyebrow">Mulai dari posisi sekarang</span><h2>Kekayaan belum diatur</h2><p>Tambahkan semua akun aset dan kewajiban, lalu simpan satu catatan lengkap untuk mulai melihat kekayaan bersih dan perubahannya.</p>{owner ? <a className="button secondary" href="/household?tab=akun#wealth-accounts">Siapkan akun kekayaan</a> : <p>Akun kekayaan perlu disiapkan pemilik keluarga terlebih dahulu. Kamu dapat melihat kekayaan bersih setelah catatan pertama disimpan.</p>}</section> : <>
          <section className="surface wealth-position wealth-hero">
            <div className="wealth-position-primary wealth-hero-main">
              <span className="eyebrow">Akun kekayaan · catatan terakhir</span>
              <h2>Kekayaan bersih</h2>
              <strong data-updated={moved(latest.netWorthIdr, 0) || undefined}><CountUp text={money(latest.netWorthIdr)}/></strong>
              <p>Diamati {dateTime(latest.observedAt)}.</p>
              <div className="wealth-hero-trend">{rows.length ? <><WealthTrend rows={rows} selectedId={trendId} onSelect={setTrendId}/><p className="wealth-trend-note">Kekayaan bersih adalah nilai aset dikurangi utang. Setiap batang adalah satu catatan tersimpan pada tanggal observasinya; garis waktu tidak mengisi tanggal yang kosong.</p></> : <p className="wealth-trend-note">Kekayaan bersih adalah nilai aset dikurangi utang. Riwayat akan menampilkan catatan tersimpan setelah tersedia.</p>}</div>
            </div>
            <div className="wealth-hero-side">
              <div className="section-title"><h2>Aset dan utang</h2></div>
              <div className="wealth-hero-accounts">
                <WealthAccountList title="Aset" total={latest.assetTotalIdr} items={assets} accountMap={accountMap}/>
                <WealthAccountList title="Utang" total={latest.liabilityTotalIdr} items={liabilities} accountMap={accountMap} liability/>
              </div>
            </div>
          </section>

          {previous && <section className="surface wealth-change">
            <div className="section-title"><div><span className="eyebrow">Sejak catatan sebelumnya</span><h2>Apa yang mengubah kekayaan bersih</h2></div><strong className={`wealth-change-total ${amountTone(data.summary?.netWorthChangeIdr)}`}>{signedMoney(data.summary?.netWorthChangeIdr)}</strong></div>
            <div className="wealth-change-equation">
              <div><span>Posisi sebelumnya</span><strong>{money(previous.netWorthIdr)}</strong><small>{dateTime(previous.observedAt)}</small></div><i aria-hidden="true">+</i>
              <div><span>Arus kas terkonfirmasi</span><strong className={amountTone(data.summary?.confirmedCashflowIdr)}>{signedMoney(data.summary?.confirmedCashflowIdr)}</strong><small>Dari catatan transaksi tercatat</small></div><i aria-hidden="true">+</i>
              <div><span>Lainnya di luar arus kas</span><strong className={amountTone(data.summary?.valuationAndOtherChangeIdr)}>{signedMoney(data.summary?.valuationAndOtherChangeIdr)}</strong><small>Selisih di luar arus kas dapat berasal dari perubahan nilai akun dan perubahan lain yang belum tercatat sebagai arus kas.</small></div><i aria-hidden="true">=</i>
              <div className="is-current"><span>Posisi sekarang</span><strong>{money(latest.netWorthIdr)}</strong><small>{dateTime(latest.observedAt)}</small></div>
            </div>
          </section>}
        </>}

        {data.currentCycle && <section className="surface wealth-disclosure wealth-surplus">
          <header className="wealth-disclosure-head">
            <div><span className="eyebrow">{data.currentCycle.periodKind === "CURRENT_CYCLE" ? "Siklus gaji" : "Bulan ini"}</span><h2>{data.currentCycle.periodKind === "CURRENT_CYCLE" ? "Tabungan siklus berjalan" : "Tabungan bulan ini"}</h2></div>
            <strong className="wealth-disclosure-value">{money(data.currentCycle.savingsAllocated)}</strong>
          </header>
          <div className="wealth-disclosure-body">
            <p className="wealth-disclosure-meta">{cycleRangeLabel({ start: data.currentCycle.periodStart, end: data.currentCycle.periodEnd, active: data.currentCycle.periodKind === "CURRENT_CYCLE" })}</p>
            <div className="wealth-cycle-destinations"><div className="section-title"><h3>Dialokasikan ke</h3><small>Transfer tabungan terkonfirmasi</small></div>
              <ListPreview key={`surplus-${data.currentCycle.periodStart}-${data.currentCycle.periodEnd}`} items={data.currentCycle.savingsByDestination || []} label="tujuan tabungan periode ini">
                {(visible, id) => <ul id={id} className="wealth-plain-list">{visible.map(item => <li className="wealth-allocation-row" key={item.wealthAccountId || item.name}><span>{item.name}</span><strong>{money(item.amountIdr)}</strong></li>)}</ul>}
              </ListPreview>
              {!data.currentCycle.savingsByDestination?.length && <p className="empty compact">Belum ada tujuan tabungan pada periode ini.</p>}
            </div>
          </div>
        </section>}

        <details className="surface wealth-disclosure wealth-snapshot" id="wealth-snapshot" tabIndex={-1} open={Boolean(showSnapshotForm)} onToggle={event => setSnapshotOpen(event.currentTarget.open)}>
          <summary>
            <div><span className="eyebrow">Catatan saldo</span><h2>{latest ? "Catatan posisi" : "Buat catatan posisi awal"}</h2></div>
            <span className="header-meta">Asia/Jakarta · waktu dipilih pengguna</span>
          </summary>
          <div className="wealth-disclosure-body">
            <p className="section-copy">Perbarui nilai setiap akun sebagai satu catatan posisi lengkap.</p>
            {data.observation?.observedDate && <div className="wealth-observation-note"><div><strong>Observasi dokumen siap digunakan</strong><span>{data.observation.institution || data.observation.accountHint || "Dokumen kekayaan"} · bertanggal {data.observation.observedDate}</span></div><b>{money(data.observation.observedValueIdr)}</b><p>Pilih waktu observasi sebelum menyimpan. Richmod tidak menebak waktu dari dokumen.</p></div>}
            {showSnapshotForm && <form id="wealth-snapshot-form" key={latest?.id || "initial"} className="wealth-snapshot-form" onSubmit={saveSnapshot}>
              <div className="wealth-snapshot-time"><label><span>Waktu observasi</span><input name="observedAt" type="datetime-local" required defaultValue={data.observation?.observedDate ? "" : jakartaDateTimeLocal()}/></label><p>Gunakan waktu ketika seluruh nilai di bawah benar-benar diamati.</p></div>
              <div className="wealth-snapshot-accounts">{activeAccounts.map(item => <fieldset className="wealth-snapshot-account" key={item.id}><legend><span>{item.name}</span><small>{[item.institution, wealthTypeLabel[item.wealthType], usageRoleLabel[item.usageRole]].filter(Boolean).join(" · ")}</small></legend><label><span>Nilai saat ini</span><input name={`value-${item.id}`} inputMode="numeric" pattern="[0-9]+" enterKeyHint="next" placeholder="Nilai IDR" required defaultValue={previousValues.get(item.id) || ""}/></label><label><span>Catatan</span><input name={`note-${item.id}`} autoCapitalize="sentences" enterKeyHint="next" placeholder="Opsional"/></label></fieldset>)}{!data.accounts.length && <p className="empty compact">Belum ada akun kekayaan. Tambahkan di Pengaturan.</p>}</div>
              <div className="wealth-snapshot-actions"><p>Menyimpan catatan lengkap untuk semua akun aktif.</p><button disabled={working || !data.accounts.length}>{working ? "Menyimpan…" : "Simpan catatan lengkap"}</button></div>
            </form>}
          </div>
        </details>

        {(data.observations.length > 0 || data.cycleRecaps.length > 0 || data.snapshots.length > 0) && <details className="surface wealth-disclosure wealth-records-disclosure">
          <summary>
            <div><span className="eyebrow">Riwayat</span><h2>Catatan, bukti, dan rekap</h2></div>
            <span className="header-meta">{data.snapshots.length} catatan</span>
          </summary>
          <div className="wealth-disclosure-body">
            {data.observations.length > 0 && <section className="wealth-record-section"><div className="section-title"><div><span className="eyebrow">Observasi per akun</span><h3>Bukti saldo yang diterima</h3><p className="section-copy">Observasi ini terikat ke akun, tetapi bukan snapshot lengkap dan tidak dihitung ke total kekayaan bersih.</p></div></div><ListPreview key="observations" items={data.observations} label="observasi saldo per akun">{(visible, id) => <ul id={id} className="wealth-history wealth-plain-list">{visible.map(item => <li className="wealth-history-row" key={item.id}><span>{item.name}{item.observedDate ? ` · ${shortDate(item.observedDate)}` : ""}</span><strong>{money(item.observedValueIdr)}</strong><small>Diterima {dateTime(item.createdAt)}</small></li>)}</ul>}</ListPreview></section>}
            {data.cycleRecaps.length > 0 && <section className="wealth-record-section"><div className="section-title"><div><span className="eyebrow">Siklus tabungan</span><h3>Rekap siklus tertutup</h3></div></div><ListPreview key="cycle-recaps" items={data.cycleRecaps} label="rekap siklus tertutup">{(visible, id) => <ul id={id} className="wealth-cycle-history wealth-plain-list">{visible.map(cycle => <li className="wealth-cycle-row" key={`${cycle.cycleStart}-${cycle.cycleEnd}`}><header><div><span>{cycleRangeLabel({ start: cycle.cycleStart, end: cycle.cycleEnd })}</span><small className={`wealth-review-status status-${String(cycle.residualReviewStatus || "").toLowerCase()}`}>{reviewStatusLabel[cycle.residualReviewStatus] || cycle.residualReviewStatus}</small></div><strong>Surplus {money(cycle.cashflowSurplus)}</strong></header><dl><div><dt>Dialokasikan</dt><dd>{money(cycle.savingsAllocated)}</dd></div><div><dt>Belum dialokasikan</dt><dd>{money(cycle.rawResidual)}</dd></div><div><dt>Tujuan tabungan</dt><dd>{(cycle.savingsByDestination || []).map(item => `${item.name} ${money(item.amountIdr)}`).join(" · ") || "Belum ada"}</dd></div></dl></li>)}</ul>}</ListPreview></section>}
            <section className="wealth-record-section"><div className="section-title"><div><span className="eyebrow">Riwayat</span><h3>Catatan posisi tersimpan</h3></div><span className="header-meta">{data.snapshots.length} catatan</span></div><ListPreview key="saved-snapshots" items={data.snapshots} label="catatan posisi tersimpan">{(visible, id) => <ul id={id} className="wealth-history wealth-plain-list">{visible.map(item => <li key={item.id}><button className="wealth-history-row" aria-label={`Buka rincian posisi ${dateTime(item.observedAt)} · ${money(item.netWorthIdr || "0")}`} onClick={() => openSnapshot(item.id)}><span>{dateTime(item.observedAt)}</span><strong>{money(item.netWorthIdr || "0")}</strong><small>Buka rincian akun</small></button></li>)}</ul>}</ListPreview>{!data.snapshots.length && <p className="empty compact">Belum ada catatan kekayaan.</p>}</section>
          </div>
        </details>}
      </>}
    </div>

    <Presence show={drawer.status !== "closed"}>{() => <div className="drawer-backdrop" onClick={closeSnapshot}><aside ref={drawerRef} tabIndex={-1} className="detail-drawer wealth-drawer" role="dialog" aria-modal="true" aria-labelledby="wealth-snapshot-title" onClick={event => event.stopPropagation()}><button className="drawer-close" aria-label="Tutup detail" onClick={closeSnapshot}>×</button><span className="eyebrow">Detail catatan posisi</span><h2 id="wealth-snapshot-title">{selected ? dateTime(selected.observedAt) : "Memuat catatan"}</h2><p className="muted">Waktu observasi tidak dapat diubah setelah catatan dibuat.</p>
      {drawer.status === "loading" ? <p role="status">Memuat detail…</p> : drawer.status === "error" ? <div role="alert"><p>{drawer.error}</p><button type="button" onClick={drawer.retry}>Coba lagi</button></div> : !correcting ? <>
        <div className="wealth-drawer-summary"><div><span>Kekayaan bersih</span><strong>{money(selected.netWorthIdr)}</strong></div><div><span>Aset</span><strong className={amountTone(selected.assetTotalIdr)}>{money(selected.assetTotalIdr)}</strong></div><div><span>Kewajiban</span><strong className={amountTone(selected.liabilityTotalIdr, true)}>{money(selected.liabilityTotalIdr)}</strong></div></div>
        <div className="wealth-drawer-items">{(selected.items || []).map(item => <div className="wealth-detail-row" key={item.id || item.wealthAccountId}><div><span>{item.name || item.accountName}</span><small>{[wealthTypeLabel[item.wealthType], usageRoleLabel[item.usageRole], snapshotSourceLabel[item.source]].filter(Boolean).join(" · ")}</small>{item.note && <small>{item.note}</small>}</div><strong>{money(item.valueIdr)}</strong></div>)}</div>
        <button className="button secondary" onClick={() => setCorrecting(true)}>Koreksi catatan</button>
      </> : <form className="wealth-correction-form" onSubmit={correctSnapshot}>
        {(selected.items || []).map(item => <fieldset className="wealth-correction-account" key={item.id || item.wealthAccountId}>
          <legend>{item.name || item.accountName}</legend>
          <label><span>Nilai</span><input name={`value-${item.wealthAccountId}`} inputMode="numeric" pattern="[0-9]+" required defaultValue={item.valueIdr}/></label>
          <div className="wealth-correction-grid">
            <label><span>Jumlah unit</span><input name={`quantity-${item.wealthAccountId}`} inputMode="decimal" defaultValue={item.quantity || ""}/></label>
            <label><span>Satuan</span><input name={`unit-${item.wealthAccountId}`} defaultValue={item.unit || ""}/></label>
            <label><span>Harga per unit</span><input name={`unitPrice-${item.wealthAccountId}`} inputMode="numeric" defaultValue={item.unitPriceIdr || ""}/></label>
            <label><span>Sumber</span><select name={`source-${item.wealthAccountId}`} defaultValue={item.source || "MANUAL"} required>
              {Object.entries(snapshotSourceLabel).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
            </select></label>
          </div>
          <label><span>Catatan</span><input name={`note-${item.wealthAccountId}`} autoCapitalize="sentences" defaultValue={item.note || ""}/></label>
        </fieldset>)}
        <div className="wealth-drawer-actions"><button type="button" className="secondary" onClick={() => setCorrecting(false)}>Batal</button><button disabled={working}>{working ? "Menyimpan…" : "Simpan koreksi"}</button></div>
      </form>}
    </aside></div>}</Presence>
  </>;
}
