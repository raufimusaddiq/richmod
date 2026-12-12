import { Link } from "../router";
import { PublicTheme } from "../components/ThemeToggle";

export default function TermsPage() {
  return <PublicTheme><main className="public-legal"><article className="surface public-legal-card">
    <Link className="public-brand public-legal-brand" href="/"><span className="brand-mark" aria-hidden="true"/><strong>Richmod</strong></Link>
    <h1>Ketentuan Layanan</h1>
    <p className="public-legal-updated">Terakhir diperbarui: 2 September 2026</p>
    <p>Dengan menggunakan Richmod, kamu menyetujui ketentuan ini. Richmod adalah alat bantu pencatatan keuangan keluarga, bukan penasihat keuangan, layanan pembayaran, atau pengganti pemeriksaan rekeningmu.</p>
    <nav className="legal-sections" aria-label="Bagian ketentuan layanan">
      <a href="#akun">Akun dan akses</a><a href="#data">Data dan keputusan</a><a href="#penggunaan">Penggunaan yang wajar</a><a href="#perubahan">Perubahan layanan</a>
    </nav>
    <h2 id="akun">Akun dan akses</h2>
    <p>Kamu bertanggung jawab menjaga kredensial akun dan hanya menghubungkan layanan yang kamu berwenang gunakan. Akses keluarga harus diberikan kepada anggota yang tepat.</p>
    <h2 id="data">Data dan keputusan</h2>
    <p>Richmod dapat menggunakan otomasi dan model bahasa untuk membantu membaca data yang kamu kirimkan. Hasilnya tidak selalu sempurna; periksa Kotak Tinjauan dan daftar Catatan sebelum mengandalkannya. Keputusan finansial tetap menjadi tanggung jawabmu.</p>
    <h2 id="penggunaan">Penggunaan yang wajar</h2>
    <p>Jangan menyalahgunakan layanan, mencoba mengakses data keluarga lain, mengirim konten ilegal, atau mengganggu operasional sistem. Kami dapat membatasi akses untuk melindungi pengguna dan data.</p>
    <h2 id="perubahan">Perubahan layanan</h2>
    <p>Kami dapat memperbarui fitur dan ketentuan ini. Perubahan material akan ditampilkan melalui layanan atau kanal komunikasi yang tersedia.</p>
    <nav className="public-legal-links"><Link href="/privacy">Kebijakan Privasi</Link><Link href="/">Kembali ke Richmod</Link></nav>
  </article></main></PublicTheme>;
}
