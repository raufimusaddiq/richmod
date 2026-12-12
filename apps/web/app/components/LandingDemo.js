import { useState } from "react";
import { ArrowRight, ArrowUpRight, CaretDown, MagnifyingGlass, WarningCircle } from "@phosphor-icons/react";
import { Link } from "../router";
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
  return <article className="landing-beat" data-reveal>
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

export default function LandingDemo({ sceneRef }) {
  const reduced = usePrefersReducedMotion();
  const [days, setDays] = useState(12);
  const skip = () => {
    const target = sceneRef.current?.querySelectorAll(".landing-beat")[1];
    target?.scrollIntoView({ behavior: reduced ? "instant" : "smooth", block: "center" });
  };
  const jumpTour = () => {
    document.getElementById("jelajahi")?.scrollIntoView({ behavior: reduced ? "instant" : "smooth", block: "start" });
  };
  return <>
    <article className="landing-beat landing-beat-hero" data-reveal>
      <div>
        <h1 id="landing-title">Uang belanja<br />sampai gajian</h1>
        <p>Richmod membantu keluarga mencatat pengeluaran dan menghitung berapa yang bisa kamu belanjakan tiap hari.</p>
        <div className="landing-hero-actions">
          <Link className="landing-light" href="/login">Masuk <ArrowUpRight aria-hidden="true" /></Link>
          <button type="button" className="landing-tour-jump" onClick={jumpTour}>Coba demo keluarga <CaretDown aria-hidden="true" /></button>
        </div>
        <button type="button" className="landing-skip" onClick={skip}>Gulir untuk membuka buku <CaretDown aria-hidden="true" /></button>
        <p className="landing-demo-note">Contoh keluarga Putra. Angka di halaman ini hanya untuk mencoba.</p>
      </div>
    </article>
    <ReceiptBeat />
    <DailyBeat days={days} setDays={setDays} />
    <SavingsBeat days={days} />
    <TrendBeat />
  </>;
}



const demoTransactions = [
  ["Pasar Santa", "Belanja harian", "12 Des · 10.24", -185000],
  ["Gaji keluarga", "Pemasukan", "25 Nov · 08.00", 18500000],
  ["Listrik rumah", "Rumah dan tagihan", "8 Des · 19.10", -320000],
  ["Transfer ke tabungan", "Tabungan", "28 Nov · 21.05", -5000000],
  ["Bensin motor", "Transportasi", "10 Des · 07.40", -75000],
];

const homeBars = [
  ["Sen", 120000],
  ["Sel", 85000],
  ["Rab", 210000],
  ["Kam", 60000],
  ["Jum", 185000],
  ["Sab", 340000],
  ["Min", 150000],
];

function TourHome() {
  const max = Math.max(...homeBars.map(([, value]) => value));
  const total = homeBars.reduce((sum, [, value]) => sum + value, 0);
  const breakdown = [
    ["Belanja harian", 620000],
    ["Makan di luar", 310000],
    ["Transportasi", 220000],
  ];
  const breakMax = Math.max(...breakdown.map(([, value]) => value));
  return <div data-tour-screen="home">
    <div className="landing-tour-figure">
      <div><small>Sisa uang belanja</small><strong>{money(4880000)}</strong><span>sampai gajian 25 Desember · 12 hari lagi</span></div>
      <div><small>Belanja minggu ini</small><strong>{money(total)}</strong><span>7 hari terakhir</span></div>
    </div>
    <div className="landing-tour-chart" role="img" aria-label={`Grafik belanja minggu ini, total ${money(total)}. Tertinggi hari Sabtu ${money(340000)}.`}>
      {homeBars.map(([day, value]) => <div key={day} className="landing-tour-bar">
        <i style={{ height: `${Math.round(value / max * 100)}%` }} />
        <small>{day}</small>
      </div>)}
    </div>
    <ul className="landing-tour-breakdown">
      {breakdown.map(([name, value]) => <li key={name}>
        <span>{name}</span>
        <span className="landing-tour-track"><i style={{ width: `${Math.round(value / breakMax * 100)}%` }} /></span>
        <b>{money(value)}</b>
      </li>)}
    </ul>
  </div>;
}

function TourBook() {
  const [query, setQuery] = useState("");
  const needle = query.trim().toLowerCase();
  const visible = demoTransactions.filter(([title, category]) => !needle || `${title} ${category}`.toLowerCase().includes(needle));
  return <div data-tour-screen="book">
    <label className="landing-tour-search">
      <MagnifyingGlass aria-hidden="true" />
      <span className="visually-hidden">Cari catatan</span>
      <input type="search" placeholder="Cari catatan, misalnya pasar" value={query} onChange={event => setQuery(event.target.value)} aria-label="Cari catatan" />
    </label>
    {visible.length ? <ul className="landing-tour-list">
      {visible.map(([title, category, when, amount]) => <li key={title}>
        <span><b>{title}</b><small>{category} · {when}</small></span>
        <strong className={amount > 0 ? "is-positive" : ""}>{money(amount)}</strong>
      </li>)}
    </ul> : <p className="landing-tour-empty" role="status">Tidak ada catatan yang cocok. Coba kata lain, misalnya “pasar”.</p>}
    <small className="landing-tour-meta">{visible.length} dari {demoTransactions.length} catatan contoh</small>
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

function TourReport() {
  const [category, setCategory] = useState("Belanja harian");
  const [previous, current] = trendPairs[category];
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
  { id: "home", label: "Hari ini", copy: "Sisa uang sampai gajian, grafik belanja minggu ini, dan rincian per kategori.", Component: TourHome },
  { id: "book", label: "Catatan", copy: "Semua catatan keluarga dalam satu daftar. Coba cari “pasar”.", Component: TourBook },
  { id: "check", label: "Periksa", copy: "Catatan yang belum jelas menunggu keputusanmu di Kotak Tinjauan.", Component: TourCheck },
  { id: "report", label: "Pola", copy: "Bandingkan belanja dua periode untuk melihat perubahan.", Component: TourReport },
  { id: "assets", label: "Kekayaan", copy: "Total aset dikurangi sisa pinjaman menjadi kekayaan bersih.", Component: TourAssets },
];

export function LandingTour() {
  const [active, setActive] = useState(0);
  const screen = tourScreens[active];
  const ActiveScreen = screen.Component;
  const name = screen.label;
  const copy = screen.copy;
  return <section className="landing-tour" id="jelajahi" aria-labelledby="landing-tour-title" data-reveal>
    <div className="landing-tour-head">
      <div>
        <h2 id="landing-tour-title">Jelajahi Richmod</h2>
        <p>Pilih tampilan dan coba langsung di contoh ini. Contoh di bawah terpisah dari hitungan di buku.</p>
      </div>
      <Link className="landing-light landing-tour-open" href="/login">Masuk <ArrowUpRight aria-hidden="true" /></Link>
    </div>
    <div className="landing-modes" role="group" aria-label="Tampilan demo Richmod">
      {tourScreens.map((item, index) => <button key={item.id} type="button" aria-pressed={active === index} onClick={() => setActive(index)}>{item.label}</button>)}
    </div>
    <div className="landing-tour-copy" aria-live="polite">{copy}</div>
    <div className="landing-demo-frame" data-landing-demo-frame>
      <div className="landing-demo-bar" aria-hidden="true"><span /><span /><span /><small>Richmod · Keluarga Putra</small></div>
      <div className="landing-dashboard" aria-label={`Contoh tampilan ${name} keluarga Putra`}>
        <div className="landing-dashboard-head">
          <div><small>Keluarga Putra</small><h3>{name}</h3></div>
          <span className="landing-tour-badge">Contoh</span>
        </div>
        <ActiveScreen />
      </div>
    </div>
    <p className="landing-demo-note">Demo lokal dengan data contoh. Masuk membuka akun keluarga kamu sendiri.</p>
  </section>;
}
