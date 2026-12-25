import { Plus } from "@phosphor-icons/react";
import CountUp from "./CountUp";
import { money } from "../lib/format";
import { toRupiahInt } from "../lib/home";

export default function HomeBalance({ overview, periodLabel, remaining, dailyEstimate, expensesOnly, onRecord, chart }) {
  return <div>
    {overview ? <details className="home-balance-details">
      <summary className="home-balance-summary">
        <span id="home-balance-title" className="home-balance-title">Sisa uang setelah menabung</span>
        <span className="home-balance-calc-label">Cara menghitung</span>
      </summary>
      <p className="home-open-calc">Pemasukan dikurangi pengeluaran dan tabungan. Transfer antar-akun tidak dihitung. Perkiraan per hari adalah sisa dibagi hari tersisa.</p>
      <dl className="home-open-breakdown">
        <div><dt>Masuk</dt><dd><CountUp text={money(overview.income)}/></dd></div>
        <div><dt>Keluar</dt><dd><CountUp text={money(overview.expense)}/></dd></div>
        <div><dt>Sudah ditabung</dt><dd><CountUp text={money(overview.savingsAllocated)}/></dd></div>
        <div><dt>Belum dialokasikan</dt><dd><CountUp text={money(remaining)}/></dd></div>
      </dl>
    </details> : <h2 id="home-balance-title" className="home-balance-title">Sisa uang setelah menabung</h2>}
    <strong className="home-open-balance home-hero-amount" aria-labelledby="home-balance-title">{overview ? <CountUp text={money(remaining)}/> : "—"}</strong>
    {overview && dailyEstimate && <p className="home-open-below"><span className="home-estimate">Sekitar {money(dailyEstimate.amount)} per hari</span> · {dailyEstimate.days} hari tersisa</p>}
    {overview && !dailyEstimate && toRupiahInt(remaining) < 0n && <p className="home-open-below">Uang yang tersisa setelah menabung belum cukup untuk menutup pengeluaran.</p>}
    {expensesOnly && overview && <><p className="home-open-prompt">Belum ada pemasukan tercatat {periodLabel}. Catat gaji atau pemasukan lain supaya sisa uang terlihat.</p><div className="home-open-actions"><button type="button" onClick={onRecord}><Plus aria-hidden="true"/> Catat transaksi</button></div></>}
    {chart}
  </div>;
}
