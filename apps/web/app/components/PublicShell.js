import { Link } from "../router";
import { ArrowUpRight, LockKey } from "@phosphor-icons/react";
import { PublicTheme } from "./ThemeToggle";

export function PublicNav({ hideLogin = false, waiting = false }) {
  return <PublicTheme><header className="public-nav-wrap"><nav className="public-nav" aria-label="Navigasi publik">
    <Link className="public-brand" href="/" aria-label="Richmod beranda"><span className="brand-mark" aria-hidden="true"/><strong>Richmod</strong></Link>
    <div className="public-nav-links"><a href="/#cara-kerja">Cara kerja</a>{waiting ? <a href="/#kepercayaan">Kepercayaan</a> : <a href="/#jelajahi">Jelajahi Richmod</a>}<Link href="/privacy">Privasi</Link></div>
    {!hideLogin && <Link className="public-nav-login" href="/login">Masuk <ArrowUpRight aria-hidden="true"/></Link>}
  </nav></header></PublicTheme>;
}

export function PublicFooter() {
  return <footer className="public-footer">
    <a className="public-brand" href="#landing-title" aria-label="Richmod beranda"><span className="brand-mark" aria-hidden="true"/><strong>Richmod</strong></a>
    <nav aria-label="Tautan publik">
      <Link href="/invite">Undangan</Link>
      <Link href="/privacy">Privasi</Link>
      <Link href="/terms">Ketentuan</Link>
    </nav>
  </footer>;
}

export function PublicTrustNote() {
  return <p className="public-trust-note"><LockKey aria-hidden="true"/> Catatan yang belum jelas menunggu keputusanmu di Kotak Tinjauan.</p>;
}
