import { useState } from "react";
import { ArrowRight, ArrowUpRight, CaretDown, MagnifyingGlass, WarningCircle } from "@phosphor-icons/react";
import HomeChart from "./HomeChart";
import { Link } from "../router";
import { reportMoney } from "../lib/reportMoney";
import { money } from "../lib/format.js";
import { usePrefersReducedMotion } from "../lib/useMotion.js";

const categories = ["Belanja harian", "Makan di luar", "Lainnya"];
const trendPairs = {
  "Belanja harian": [1490000, 1960000],
  "Makan di luar": [980000, 1130000],
  Transportasi: [710000, 804000],
  Lainnya: [675000, 831000],
  "Rumah dan tagihan": [3895000, 3895000],
};

function ReceiptBeat() {
  const [category, setCategory] = useState(categories[0]);
  const [confirmed, setConfirmed] = useState(false);
  return <article id="cara-kerja" className="landing-beat" data-reveal>
    <div>
      <h2>Dari struk ke catatan</h2>
      <p>Keluarga Putra baru pulang dari pasar. Cocokkan jumlah di struk dengan catatan belanja mereka.</p>
      <div className="landing-sample" data-ui>
        <div className="landing-spread"><b>Pasar Santa</b><b>{money(185000)}</b></div>
        <small>12 Desember 2026, 10.24</small>
        <label>Kategori<select value={category} disabled={confirmed} onChange={event => setCategory(event.target.value)}>{categories.map(name => <option key={name}>{name}</option>)}</select></label>
        <button type="button" className="landing-primary" onClick={() => setConfirmed(value => !value)}>{confirmed ? "Batalkan catatan" : "Catat pengeluaran"}</button>
        <div className="landing-note" role="status">{confirmed ? `Tercatat di ${category}. Sisa uang: Rp4,88 juta.` : "Sisa sebelum belanja: Rp5.065.000"}</div>
      </div>
    </div>
  </article>;
}

function DailyBeat({ days, setDays }) {
  const daily = Math.round(4880000 / days);
  return <article className="landing-beat" data-reveal>
    <div>
      <h2>Belanja per hari</h2>
      <p>Setelah belanja di pasar, keluarga Putra punya sisa Rp4,88 juta. Geser penanda untuk melihat perkiraan belanja per hari.</p>
      <div className="landing-sample" data-ui>
        <div className="landing-spread"><b>Sisa uang</b><b>{money(4880000)}</b></div>
        <div className="landing-num" aria-live="polite">{money(daily)}</div>
        <small>Per hari jika dibagi rata selama {days} hari.</small>
        <label>Jumlah hari sampai gajian<input aria-label="Jumlah hari sampai gajian" type="range" min="1" max="30" value={days} onChange={event => setDays(Number(event.target.value))} /></label>
      </div>
    </div>
  </article>;
}

function SavingsBeat({ days }) {
  const [extra, setExtra] = useState(0);
  const available = 4880000 - extra;
  return <article className="landing-beat" data-reveal>
    <div>
      <h2>Rencana tabungan</h2>
      <p>Jika keluarga Putra menambah tabungan hari ini, berapa sisa uang belanja mereka?</p>
      <div className="landing-sample" data-ui>
        <label>
          Tambahan tabungan
          <select aria-label="Tambahan tabungan" value={extra} onChange={event => setExtra(Number(event.target.value))}>
            <option value="0">Tanpa tambahan</option>
            <option value="250000">Rp250.000</option>
            <option value="500000">Rp500.000</option>
            <option value="1000000">Rp1 juta</option>
          </select>
        </label>
        <div className="landing-spread"><span>Tabungan</span><b>{money(5000000 + extra)}</b></div>
        <div className="landing-spread"><span>Sisa belanja</span><b>{money(available)}</b></div>
        <div className="landing-note" aria-live="polite">Sekitar {money(Math.round(available / days))} per hari selama {days} hari.</div>
      </div>
    </div>
  </article>;
}

function TrendBeat() {
  const [category, setCategory] = useState("Belanja harian");
  const [previous, current] = trendPairs[category];
  const max = Math.max(previous, current);
  const changed = current !== previous;
  return <article className="landing-beat" data-reveal>
    <div>
      <h2>Perubahan belanja</h2>
      <p>Dalam 18 hari pertama setelah gajian, pengeluaran naik Rp870.000 dari periode sebelumnya. Pilih kategori untuk melihat selisihnya.</p>
      <div className="landing-sample" data-ui>
        <label>
          Kategori belanja
          <select aria-label="Kategori belanja" value={category} onChange={event => setCategory(event.target.value)}>{Object.keys(trendPairs).map(name => <option key={name}>{name}</option>)}</select>
        </label>
        <div aria-live="polite">
          <div className="landing-spread"><span>Sebelumnya</span><b>{money(previous)}</b></div>
          <div className="landing-tracks"><i style={{ width: `${previous / max * 100}%` }} /></div>
          <div className="landing-spread"><span>Periode ini</span><b>{money(current)}</b></div>
          <div className="landing-tracks"><i style={{ width: `${current / max * 100}%`, background: "#2859e8" }} /></div>
          <b className={changed ? (current > previous ? "landing-delta is-up" : "landing-delta is-down") : "landing-delta"}>{changed ? (current > previous ? `▲ lebih tinggi ${money(current - previous)}` : `▼ lebih rendah ${money(previous - current)}`) : "Tidak berubah"}</b>
        </div>
        <Link className="landing-report-link" href="/login">Masuk untuk melihat laporan <ArrowRight aria-hidden="true" /></Link>
      </div>
    </div>
  </article>;
}

export default function LandingDemo({ sceneRef, openSample }) {
  const reduced = usePrefersReducedMotion();
  const [days, setDays] = useState(12);
  const skip = () => {
    const target = sceneRef.current?.querySelectorAll(".landing-beat")[1];
    target?.scrollIntoView({ behavior: reduced ? "instant" : "smooth", block: "center" });
  };
  return <>
    <article className="landing-beat landing-beat-hero" data-reveal>
      <div>
        <h1 id="landing-title">Uang belanja<br />sampai gajian</h1>
        <p>Richmod membantu keluarga mencatat pengeluaran dan menghitung berapa yang bisa kamu belanjakan tiap hari.</p>
        <button type="button" className="landing-light" onClick={openSample}>Coba dengan data contoh <ArrowUpRight aria-hidden="true" /></button>
        <button type="button" className="landing-skip" onClick={skip}>Gulir untuk membuka buku <CaretDown aria-hidden="true" /></button>
      </div>
    </article>
    <ReceiptBeat />
    <DailyBeat days={days} setDays={setDays} />
    <SavingsBeat days={days} />
    <TrendBeat />
  </>;
}



const demoToday = new Date("2026-12-12T00:00:00Z");
const demoHeading = demoToday.toLocaleDateString("id-ID", { dateStyle: "full", timeZone: "Asia/Jakarta" });
const demoTransactions = [
  ["Pasar Santa", "Belanja harian", "12 Des · 10.24", -185000, "market"],
  ["Gaji keluarga", "Pemasukan", "25 Nov · 08.00", 18500000, "salary"],
  ["Listrik rumah", "Rumah dan tagihan", "8 Des · 19.10", -320000, "electricity"],
  ["Transfer ke tabungan", "Tabungan", "28 Nov · 21.05", -5000000, "savings"],
  ["Bensin motor", "Transportasi", "10 Des · 07.40", -75000, "fuel"],
];

function TourBook({ entries = [] }) {
  const [query, setQuery] = useState("");
  const needle = query.trim().toLowerCase();
  const rows = [...entries, ...demoTransactions];
  const visible = rows.filter(([title, category]) => !needle || `${title} ${category}`.toLowerCase().includes(needle));
  return <div data-tour-screen="book">
    <label className="landing-tour-search">
      <MagnifyingGlass aria-hidden="true" />
      <span className="visually-hidden">Cari catatan</span>
      <input type="search" placeholder="Cari catatan, misalnya pasar" value={query} onChange={event => setQuery(event.target.value)} aria-label="Cari catatan" />
    </label>
    {visible.length ? <ul className="landing-tour-list">
      {visible.map(([title, category, when, amount, id]) => <li key={id}>
        <span><b>{title}</b><small>{category} · {when}</small></span>
        <strong className={amount > 0 ? "is-positive" : ""}>{money(amount)}</strong>
      </li>)}
    </ul> : <p className="landing-tour-empty" role="status">Tidak ada catatan yang cocok. Coba kata lain, misalnya “pasar”.</p>}
    <small className="landing-tour-meta">{visible.length} dari {rows.length} catatan contoh</small>
  </div>;
}

function TourCheck() {
  const [done, setDone] = useState(false);
  const [amountOk, setAmountOk] = useState(true);
  const [category, setCategory] = useState("Belanja harian");
  return <div data-tour-screen="check">
    <div className={done ? "landing-tour-check is-done" : "landing-tour-check"}>
      <span className="landing-tour-check-icon"><WarningCircle aria-hidden="true" /></span>
      <div>
        <b>Struk Pasar Santa · {money(185000)}</b>
        <p>Pastikan jumlah dan kategori sudah benar sebelum disimpan sebagai catatan keluarga.</p>
      </div>
    </div>
    <div className="landing-tour-check-fields">
      <label>Jumlah di struk
        <select aria-label="Jumlah di struk" value={amountOk ? "sama" : "beda"} disabled={done} onChange={event => setAmountOk(event.target.value === "sama")}>
          <option value="sama">{money(185000)} — sama dengan struk</option>
          <option value="beda">Berbeda dari struk</option>
        </select>
      </label>
      <label>Kategori
        <select aria-label="Kategori catatan" value={category} disabled={done} onChange={event => setCategory(event.target.value)}>
          {categories.map(name => <option key={name}>{name}</option>)}
        </select>
      </label>
    </div>
    <div className="landing-tour-check-actions">
      <button type="button" className="landing-tour-primary" disabled={done || !amountOk} onClick={() => setDone(true)}>{done ? "Sudah tersimpan di contoh" : "Simpan sebagai catatan"}</button>
      {done && <button type="button" className="landing-tour-secondary" onClick={() => setDone(false)}>Ulangi contoh</button>}
    </div>
    <p className="landing-tour-status" role="status" aria-live="polite">
      {done ? `Tersimpan di contoh sebagai ${category} dengan jumlah yang sama.` : amountOk ? "Jumlah sudah cocok. Tinggal simpan." : "Jumlah belum cocok — simpan tidak aktif sampai jumlahnya sama dengan struk."}
    </p>
  </div>;
}

function TourReport({ entries = [] }) {
  const [category, setCategory] = useState("Belanja harian");
  const [previous, base] = trendPairs[category];
  const current = entries.reduce((sum, row) => row[1] === category ? sum - row[3] : sum, base);
  const max = Math.max(previous, current);
  const diff = current - previous;
  return <div data-tour-screen="report">
    <label className="landing-tour-field">Kategori
      <select aria-label="Kategori laporan" value={category} onChange={event => setCategory(event.target.value)}>{Object.keys(trendPairs).map(name => <option key={name}>{name}</option>)}</select>
    </label>
    <div className="landing-tour-compare" aria-live="polite">
      <div className="landing-tour-row"><span>Siklus gaji lalu · 18 hari pertama</span><b>{money(previous)}</b></div>
      <div className="landing-tour-track"><i style={{ width: `${Math.round(previous / max * 100)}%` }} /></div>
      <div className="landing-tour-row"><span>Siklus gaji ini · 18 hari pertama</span><b>{money(current)}</b></div>
      <div className="landing-tour-track"><i className="is-current" style={{ width: `${Math.round(current / max * 100)}%` }} /></div>
      <p className={diff > 0 ? "landing-tour-verdict is-up" : diff < 0 ? "landing-tour-verdict is-down" : "landing-tour-verdict"}>
        {diff > 0 ? `▲ Belanja ${category.toLowerCase()} lebih tinggi ${money(diff)}.` : diff < 0 ? `▼ Belanja ${category.toLowerCase()} lebih rendah ${money(-diff)}.` : `Belanja ${category.toLowerCase()} tidak berubah.`}
      </p>
    </div>
  </div>;
}

function TourAssets() {
  const [loanPaid, setLoanPaid] = useState(0);
  const baseAssets = [
    ["Tabungan", 5000000],
    ["Rekening", 4880000],
    ["Emas", 1250000],
  ];
  const assets = baseAssets.map(([name, value]) => name === "Rekening" ? [name, value - loanPaid] : [name, value]);
  const totalAssets = assets.reduce((sum, [, value]) => sum + value, 0);
  const loan = Math.max(0, 750000 - loanPaid);
  return <div data-tour-screen="assets">
    <div className="landing-tour-net">
      <small>Kekayaan bersih contoh</small>
      <strong>{money(totalAssets - loan)}</strong>
      <span>{money(totalAssets)} aset − {money(loan)} sisa pinjaman</span>
    </div>
    <ul className="landing-tour-assetlist">
      {assets.map(([name, value]) => <li key={name}><span>{name}</span><b>{money(value)}</b></li>)}
      <li className="is-loan"><span>Sisa pinjaman</span><b>−{money(loan)}</b></li>
    </ul>
    <label className="landing-tour-field">Contoh hitungan: bayar pinjaman dari Rekening
      <select aria-label="Contoh bayar pinjaman dari Rekening" value={loanPaid} onChange={event => setLoanPaid(Number(event.target.value))}>
        <option value="0">Belum ada pembayaran</option>
        <option value="250000">Bayar {money(250000)} dari Rekening</option>
        <option value="750000">Bayar {money(750000)} dari Rekening</option>
      </select>
    </label>
    <p className="landing-tour-status" role="status" aria-live="polite">
      Ini hanya contoh hitungan, bukan pembayaran sungguhan. Membayar pokok pinjaman dari Rekening mengurangi Rekening dan sisa pinjaman dengan jumlah yang sama, tanpa bunga, jadi kekayaan bersih tetap {money(10380000)}.
    </p>
  </div>;
}

const tourScreens = [
  { id: "home", label: "Hari ini", copy: "Sisa uang sampai gajian, catatan terbaru, dan rincian per kategori." },
  { id: "book", label: "Catatan", copy: "Semua catatan keluarga dalam satu daftar. Coba cari “pasar”.", Component: TourBook },
  { id: "check", label: "Periksa", copy: "Catatan yang belum jelas menunggu keputusanmu di Kotak Tinjauan.", Component: TourCheck },
  { id: "report", label: "Pola", copy: "Bandingkan belanja dua periode untuk melihat perubahan.", Component: TourReport },
  { id: "assets", label: "Kekayaan", copy: "Total aset dikurangi sisa pinjaman menjadi kekayaan bersih.", Component: TourAssets },
];

export function SampleDashboard({ close, active, setActive, entries, setEntries }) {
  const [recording, setRecording] = useState(false);
  const screen = tourScreens.find(item => item.id === active);
  const totals = Object.entries(trendPairs).map(([name, [, amount]]) => [name, entries.reduce((sum, row) => row[1] === name ? sum - row[3] : sum, amount)]);
  const spent = totals.reduce((sum, [, amount]) => sum + amount, 0);
  const remaining = 18500000 - 5000000 - spent;
  const expenses = [200000, 280000, 3580000, 85000, 60000, 135000, 260000, 70000, 140000, 185000, 540000, 175000, 225000, 320000, 190000, 75000, 435000];
  const last = spent - expenses.reduce((sum, value) => sum + value, 0);
  const days = [...expenses, last].map((expense, i) => ({
    period: new Date(demoToday.getTime() - (expenses.length - i) * 86400000).toISOString().slice(0, 10),
    netCashflow: String((i === 0 ? 18500000 : 0) - expense),
  }));
  const save = event => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const name = data.get("name").trim();
    if (!name) return;
    setEntries([[name, data.get("category"), "12 Des · contoh", -Number(data.get("amount")), crypto.randomUUID()], ...entries]);
    event.currentTarget.reset();
    setRecording(false);
    setActive("home");
  };
  return <div className="sample-app">
    {close && <><header><b>Richmod · Keluarga Putra</b><button type="button" onClick={close}>Tutup contoh</button></header>
    <nav className="landing-modes" aria-label="Dasbor contoh">{tourScreens.map(item => <button key={item.id} type="button" aria-pressed={active === item.id} onClick={() => setActive(item.id)}>{item.label}</button>)}</nav></>}
    <div className="landing-spread"><h2>{active === "home" ? demoHeading : screen.label}</h2><button className="landing-tour-primary" type="button" aria-expanded={recording} onClick={() => setRecording(!recording)}>{recording ? "Batal" : "+ Catat"}</button></div>
    {recording && <form className="sample-form" onSubmit={save}>
      <label>Nama pengeluaran<input name="name" required pattern=".*\S.*" maxLength={80}/></label>
      <label>Jumlah (Rp)<input name="amount" type="number" min="1" max="999999999" required/></label>
      <label>Kategori<select name="category">{totals.map(([name]) => <option key={name}>{name}</option>)}</select></label>
      <button type="submit">Simpan di contoh</button>
    </form>}
    {active === "home" ? <div className="sample-grid">
      <section>
        <div className="landing-spread"><h3>Sisa uang setelah menabung</h3></div>
        <strong title={money(remaining)}>{reportMoney(remaining)}</strong>
        <p>{remaining >= 0 ? `Sekitar ${money(Math.round(remaining / 12))} per hari · 12 hari sampai gajian` : "Pengeluaran melebihi sisa setelah menabung."}</p>
        <details><summary>Cara menghitung</summary>Pemasukan Rp18,5 juta dikurangi tabungan Rp5 juta dan pengeluaran {money(spent)}.</details>
        <HomeChart items={days} summaryOnly/>
      </section>
      <section><h3>Pengeluaran</h3><strong>{reportMoney(spent)}</strong>
        <div className="sample-stack" aria-hidden="true">{totals.map(([name, amount]) => <i key={name} style={{ flex: amount }}/>)}</div>
        {totals.map(([name, amount]) => <div className="landing-spread" key={name}>{name}<b>{money(amount)}</b></div>)}
        <button onClick={() => setActive("report")}>Rincian belanja →</button>
      </section>
      <section><h3>Catatan terbaru</h3>{[...entries, ...demoTransactions].slice(0, 4).map(([name,,, amount, id]) => <div key={id} className="landing-spread">{name}<b>{money(amount)}</b></div>)}<button onClick={() => setActive("book")}>Semua transaksi →</button></section>
      <section><h3>Perlu diperiksa</h3><p>Pastikan jumlah dan kategori pada struk Pasar Santa.</p><button onClick={() => setActive("check")}>Periksa struk →</button></section>
    </div> : <screen.Component entries={entries}/>}
    <p>Data contoh · Perubahan hanya berlaku di halaman ini.</p>
  </div>;
}

export function LandingTour({ openSample, entries, setEntries }) {
  const [active, setActive] = useState("home");
  const screen = tourScreens.find(item => item.id === active);

  const name = screen.label;
  const copy = screen.copy;
  return <section className="landing-tour" id="jelajahi" aria-labelledby="landing-tour-title" data-reveal>
    <div className="landing-tour-head">
      <div>
        <h2 id="landing-tour-title">Jelajahi Richmod</h2>
        <p>Coba catatan keluarga Putra. Perubahan di sini tidak memengaruhi akunmu.</p>
      </div>
      <button type="button" className="landing-light" onClick={() => openSample(active)}>Buka dasbor <ArrowUpRight aria-hidden="true" /></button>
    </div>
    <div className="landing-modes" role="group" aria-label="Tampilan demo Richmod">
      {tourScreens.map(item => <button key={item.id} type="button" aria-pressed={active === item.id} onClick={() => setActive(item.id)}>{item.label}</button>)}
    </div>
    <div className="landing-tour-copy" aria-live="polite">{copy}</div>
    <div className="landing-demo-frame" data-landing-demo-frame>
      <div className="landing-demo-bar" aria-hidden="true"><span /><span /><span /><small>Richmod · Keluarga Putra</small></div>
      <div className="landing-dashboard" aria-label={`Contoh tampilan ${name} keluarga Putra`}>
        <SampleDashboard active={active} setActive={setActive} entries={entries} setEntries={setEntries}/>
      </div>
    </div>
    <p className="landing-demo-note" id="kepercayaan">Struk, email bank, dan pesan Telegram tetap terhubung ke catatan. Jika ada yang belum jelas, kamu yang memutuskan di Kotak Tinjauan.</p>
  </section>;
}
