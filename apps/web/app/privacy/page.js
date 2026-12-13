import { Link } from "../router";
import { PublicTheme } from "../components/ThemeToggle";

export default function PrivacyPage() {
  return <PublicTheme><main className="public-legal"><article className="surface public-legal-card">
    <Link className="public-brand public-legal-brand" href="/"><span className="brand-mark" aria-hidden="true"/><strong>Richmod</strong></Link>
    <h1>Kebijakan Privasi</h1>
    <p className="public-legal-updated">Terakhir diperbarui: 4 September 2026</p>
    <p>Richmod membantu keluarga mencatat dan memahami pemasukan serta pengeluaran. Halaman ini menjelaskan data yang kami proses dan cara kami menjaganya.</p>
    <nav className="legal-sections" aria-label="Bagian kebijakan privasi">
      <a href="#data">Data yang diproses</a><a href="#email">Notifikasi email</a><a href="#keamanan">Penyimpanan dan keamanan</a><a href="#kontak">Kontak</a>
    </nav>
    <h2 id="data">Data yang diproses</h2>
    <p>Kami memproses data akun, data keluarga, transaksi, dokumen yang kamu kirimkan, serta integrasi email atau Telegram yang kamu aktifkan. Data tersebut digunakan hanya untuk menyediakan fitur pencatatan, tinjauan, dan analisis keuangan.</p>
    <h2 id="email">Notifikasi email keuangan</h2>
    <p>Richmod dapat memberi kamu alamat penerusan khusus untuk notifikasi keuangan. Email yang diteruskan disimpan sebagai bukti pada penyimpanan terpisah dan hanya diproses setelah pemeriksaan alamat, pengirim, dan autentikasi email lolos.</p>
    <h2 id="keamanan">Penyimpanan dan keamanan</h2>
    <p>Data keuangan disimpan dengan pembatasan berbasis keluarga. Dokumen dan cadangan disimpan terenkripsi pada penyimpanan terpisah. Kami tidak menjual data pribadi atau menggunakannya untuk iklan.</p>
    <h2 id="kontak">Kontak</h2>
    <p>Untuk pertanyaan privasi atau permintaan penghapusan akun, hubungi admin keluarga melalui kanal dukungan Richmod.</p>
    <nav className="public-legal-links"><Link href="/terms">Ketentuan Layanan</Link><Link href="/">Kembali ke Richmod</Link></nav>
  </article></main></PublicTheme>;
}
