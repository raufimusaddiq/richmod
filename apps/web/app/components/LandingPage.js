import { useEffect, useRef } from "react";
import { Link } from "../router";
import { ArrowUpRight, FileText, LockKey, TelegramLogo, WarningCircle } from "@phosphor-icons/react";
import { PublicFooter, PublicNav, PublicTrustNote } from "./PublicShell";
import LandingDemo, { LandingTour } from "./LandingDemo.js";
import LandingBook from "./LandingBook.js";
import { usePrefersReducedMotion } from "../lib/useMotion.js";

export default function LandingPage() {
  const sceneRef = useRef(null);
  const reduced = usePrefersReducedMotion();

  useEffect(() => {
    if (reduced) return undefined;
    const root = sceneRef.current;
    if (!root) return undefined;
    const targets = root.querySelectorAll(".landing-beat h2, .landing-beat p, .landing-sample, .landing-light, .landing-skip, .landing-tour h2, .landing-tour > p, .landing-tour-copy, .landing-modes, .landing-demo-frame, .landing-explain h2, .landing-explain p, .landing-explain-card");
    const reveal = new IntersectionObserver(entries => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        entry.target.classList.add("unfold");
        reveal.unobserve(entry.target);
      }
    }, { threshold: .12 });
    targets.forEach(target => reveal.observe(target));
    return () => reveal.disconnect();
  }, [reduced]);

  return <main className="public-shell landing-shell">
    <PublicNav />
    <div className="public-content landing-content" ref={sceneRef}>
      <div className="landing-scene" data-scene="ledger">
        <LandingBook sceneRef={sceneRef} />
        <LandingDemo sceneRef={sceneRef} />
      </div>

      <LandingTour />

      <section className="landing-explain" id="cara-kerja" aria-labelledby="explain-title">
        <span className="public-kicker">BUKTI DAN CATATAN</span>
        <h2 id="explain-title">Setiap angka bisa ditelusuri ke buktinya.</h2>
        <p>Contohnya struk Pasar Santa Rp185.000 di buku atas. Saat kamu menyimpannya, struk itu tetap terpasang pada catatan belanjanya. Email bank, pesan Telegram, dan dokumen yang kamu kirim bekerja dengan cara yang sama.</p>
        <div className="landing-explain-grid">
          <article className="landing-explain-card">
            <FileText aria-hidden="true" />
            <h3>Struk dan email tetap tersimpan</h3>
            <p>Catatan selalu menunjuk ke bukti asalnya, supaya totalnya bisa kamu cek kapan saja.</p>
          </article>
          <article className="landing-explain-card">
            <TelegramLogo aria-hidden="true" />
            <h3>Bisa dari Telegram</h3>
            <p>Kirim pesan atau foto struk lewat Telegram, lalu periksa hasilnya sebelum masuk catatan.</p>
          </article>
          <article className="landing-explain-card">
            <WarningCircle aria-hidden="true" />
            <h3>Belum jelas? Tunggu keputusanmu</h3>
            <p>Transfer tanpa keterangan yang jelas masuk Kotak Tinjauan. Kamu yang memilih cara mencatatnya.</p>
          </article>
        </div>
      </section>

      <section className="landing-explain" id="kepercayaan" aria-labelledby="trust-title">
        <span className="public-kicker">PRIVASI</span>
        <h2 id="trust-title">Data keluarga tetap milik keluarga.</h2>
        <p>Richmod hanya membaca bukti yang kamu kirim untuk membuat catatan. Hasil bacaan diperiksa aturan yang tetap sebelum disimpan, dan tidak ada akses langsung ke data keuanganmu dari luar proses itu.</p>
        <div className="landing-explain-grid">
          <article className="landing-explain-card">
            <LockKey aria-hidden="true" />
            <h3>Bukti hanya untuk catatanmu</h3>
            <p>Struk, email, dan pesan yang kamu kirim dipakai membuat catatan keluarga, bukan untuk keperluan lain.</p>
          </article>
          <article className="landing-explain-card">
            <WarningCircle aria-hidden="true" />
            <h3>Yang ragu tidak ditebak</h3>
            <p>Kalau keterangan belum cukup, catatan menunggu di Kotak Tinjauan sampai kamu memutuskan.</p>
          </article>
          <article className="landing-explain-card">
            <FileText aria-hidden="true" />
            <h3>Riwayat tidak hilang</h3>
            <p>Catatan yang dibatalkan tetap terlihat asal-usulnya, supaya tidak ada angka yang muncul begitu saja.</p>
          </article>
        </div>
        <Link className="landing-text-link" href="/privacy">Baca kebijakan privasi <ArrowUpRight aria-hidden="true" /></Link>
      </section>

      <section className="landing-cta"><h2>Mulai dari riwayat yang bisa kamu percaya.</h2><div className="landing-cta-actions"><Link className="landing-light" href="/login">Masuk <ArrowUpRight aria-hidden="true" /></Link><PublicTrustNote /></div></section>
    </div><PublicFooter />
  </main>;
}
