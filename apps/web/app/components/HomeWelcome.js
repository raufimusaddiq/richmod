import { Camera, Plus } from "@phosphor-icons/react";

export default function HomeWelcome({ onRecord, onPhoto }) {
  return <section className="home-welcome-open" aria-labelledby="home-welcome-title">
    <span className="eyebrow">Selamat datang</span>
    <h2 id="home-welcome-title">Mulai catat keuangan keluarga</h2>
    <p>Catat satu transaksi atau foto struk, slip gaji, dan bukti transfer. Ringkasan siklus muncul di sini begitu ada data.</p>
    <div className="home-welcome-actions"><button type="button" onClick={onRecord}><Plus aria-hidden="true"/> Catat transaksi pertama</button><button type="button" className="secondary" onClick={onPhoto}><Camera aria-hidden="true"/> Foto bukti</button></div>
  </section>;
}
