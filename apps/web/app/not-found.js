import { Link } from "./router";
import { PublicNav } from "./components/PublicShell";

export default function NotFound() {
  return <>
    <PublicNav hideLogin />
    <main id="main" className="public-legal not-found"><section className="surface public-legal-card not-found-card">
      <span className="eyebrow">404</span>
      <h1>Halaman tidak ditemukan</h1>
      <p>Alamat yang kamu buka tidak ada atau sudah dipindahkan. Data keuanganmu tidak terpengaruh.</p>
      <nav className="public-legal-links"><Link className="button" href="/">Kembali ke Beranda</Link></nav>
    </section></main>
  </>;
}
