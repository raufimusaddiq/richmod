import { Link, usePathname, useSearchParams } from "../router";
import { useEffect, useId, useRef, useState, ViewTransition } from "react";
import { useInboxCount } from "./InboxCountProvider";
import { useQuickRecord } from "./QuickRecordProvider";
import { useAuthContext } from "./AuthProvider";
import BuildUpdateNotice from "./BuildUpdateNotice";
import NoHouseholdIntro from "./NoHouseholdIntro";
import Presence from "./Presence";
import useRouteReveal from "./useRouteReveal";
import useDrawerA11y from "./useDrawerA11y";
import { ThemeToggle } from "./ThemeToggle.js";
import { trackScreenView } from "../lib/telemetry";
import { ArrowsLeftRight, Bank, CaretDown, ChartLine, House, ListChecks, Plus, ShieldChevron, SignOut, UsersThree, X } from "@phosphor-icons/react";

const nav = [
  ["/", "Hari ini", House],
  ["/transactions", "Catatan", ArrowsLeftRight],
  ["/inbox", "Periksa", ListChecks],
  ["/analytics", "Pola", ChartLine],
  ["/wealth", "Kekayaan", Bank],
];
export function activeHref(pathname) {
  if (pathname === "/documents" || pathname.startsWith("/documents/")) return "/transactions";
  if (pathname === "/settings" || pathname.startsWith("/settings/")) return "/household";
  return pathname;
}
export function activeView(pathname, view) {
  if (pathname === "/wealth") return "/wealth";
  if (pathname === "/analytics" && view === "wealth") return "/wealth";
  return activeHref(pathname);
}

export default function AppShell({ user, title, eyebrow, actions, headerAside, children }) {
  const pathname = usePathname();
  const params = useSearchParams();
  const reviewCount = useInboxCount();
  const { open } = useQuickRecord();
  const { family } = useAuthContext();
  const main = useRef(null);
  useRouteReveal(main);
  useEffect(() => { trackScreenView(pathname); }, [pathname]);
  const current = activeView(pathname, params.get("view"));
  const isActive = href => href === "/" ? current === href : current === href || current.startsWith(`${href}/`);
  const [menuOpen, setMenuOpen] = useState(false);
  const closeMenu = () => setMenuOpen(false);
  const menuRefId = useId();
  const householdActive = current === "/household";
  const adminActive = pathname.startsWith("/admin");

  async function logout() {
    await fetch("/api/v1/auth/logout", { method: "POST" });
    window.location.href = "/";
  }

  if (user && !user.household && !pathname.startsWith("/admin")) return <NoHouseholdIntro user={user}/>;

  const householdName = (family && family.id === user?.household?.id && family.name) || user?.household?.name || user?.householdName || "Keuangan keluarga";
  const record = <button type="button" className="top-cta" onClick={() => open()}><Plus aria-hidden="true" weight="bold"/><span>Catat</span></button>;
  const initials = (user?.displayName || "U").trim().split(/\s+/).slice(0, 2).map(part => part[0]).join("").toUpperCase() || "U";
  const [homeLink, notesLink, , polaLink, wealthLink] = nav;

  return <div className="app-frame">
    <a className="skip-link" href="#main-content">Lewati ke konten</a>
    <Presence show={menuOpen}>
      {() => <ProfilePanel user={user} householdName={householdName} menuId={menuRefId} householdActive={householdActive} adminActive={adminActive} close={closeMenu} logout={logout}/>}
    </Presence>
    <header className="app-topbar">
      <Link className="brand" href="/" aria-label="Richmod Beranda"><span className="brand-mark" aria-hidden="true"/><span>Richmod</span></Link>
      <nav className="top-nav" data-slide data-slide-memory="top-nav" aria-label="Navigasi utama">
        {nav.map(item => <NavLink key={item[0]} item={item} active={isActive(item[0])} inboxCount={reviewCount}/>)}
      </nav>
      <div className="top-actions">
        {pathname !== "/" && pathname !== "/transactions" && record}
        <Link className="mobile-review" href="/inbox" aria-current={isActive("/inbox") ? "page" : undefined} aria-label={reviewCount > 0 ? `Periksa, ${reviewCount} menunggu` : "Periksa"}><ListChecks aria-hidden="true"/>{reviewCount > 0 && <span className="nav-badge" aria-hidden="true">{reviewCount}</span>}</Link>
        <ThemeToggle/>
        <button type="button" className="profile-button" aria-haspopup="dialog" aria-label="Menu profil" aria-expanded={menuOpen} aria-controls={menuRefId} onClick={() => setMenuOpen(value => !value)}>
          <span className="avatar" aria-hidden="true">{initials}</span>
          <span className="profile-name">{householdName}</span>
          <CaretDown aria-hidden="true"/>
        </button>
      </div>
    </header>
    <ViewTransition name="app-main" enter="page-swap" exit="page-swap" share="page-swap" default="none">
      <main ref={main} id="main-content" className="app-main">
        <div className="app-main-inner">
          <BuildUpdateNotice/>
          <header className="page-header">
            <div>
              {eyebrow && <span className="eyebrow">{eyebrow}</span>}
              <h1 title={title} className={pathname === "/" ? "page-title-home" : undefined}>{title}</h1>
            </div>
            {(headerAside || actions || pathname === "/") && <div className="page-actions">{headerAside}{actions}{pathname === "/" && record}</div>}
          </header>
          {children}
        </div>
      </main>
    </ViewTransition>
    <nav className="mobile-nav" data-slide data-slide-memory="mobile-nav" aria-label="Navigasi utama seluler">
      <NavLink item={homeLink} active={isActive(homeLink[0])} inboxCount={reviewCount}/>
      <NavLink item={notesLink} active={isActive(notesLink[0])} inboxCount={reviewCount}/>
      <button type="button" className="mobile-add" aria-label="Catat transaksi" onClick={() => open()}><span className="mobile-add-circle" aria-hidden="true"><Plus weight="bold"/></span><span>Catat</span></button>
      <NavLink item={polaLink} active={isActive(polaLink[0])} inboxCount={reviewCount}/>
      <NavLink item={wealthLink} active={isActive(wealthLink[0])} inboxCount={reviewCount}/>
    </nav>
  </div>;
}

function ProfilePanel({ user, householdName, menuId, householdActive, adminActive, close, logout }) {
  const ref = useDrawerA11y(true, close);
  const initials = (user?.displayName || "U").trim().split(/\s+/).slice(0, 2).map(part => part[0]).join("").toUpperCase() || "U";
  return <div className="profile-backdrop" onClick={close}>
    <div ref={ref} tabIndex={-1} id={menuId} className="profile-menu" role="dialog" aria-modal="true" aria-label="Menu profil" onClick={event => event.stopPropagation()}>
      <div className="profile-menu-head"><span className="avatar" aria-hidden="true">{initials}</span><div><b>{user?.displayName}</b><small>{householdName}</small><small>{user?.isSuperAdmin ? "Super admin" : "Anggota keluarga"}</small></div><button type="button" className="icon profile-close" aria-label="Tutup menu profil" onClick={close}><X aria-hidden="true"/></button></div>
      <Link className="profile-menu-item" href="/household" aria-current={householdActive ? "page" : undefined} onClick={close}><UsersThree aria-hidden="true"/><span>Keluarga</span></Link>
      {user?.isSuperAdmin && <Link className="admin-link profile-menu-item" href="/admin" aria-current={adminActive ? "page" : undefined} onClick={close}><ShieldChevron aria-hidden="true"/><span>Admin</span></Link>}
      <button type="button" className="profile-menu-item" onClick={logout}><SignOut aria-hidden="true"/><span>Keluar</span></button>
    </div>
  </div>;
}

function NavLink({ item, active, inboxCount, className = "", onClick }) {
  const [href, label, Icon] = item;
  const pending = href === "/inbox" && inboxCount > 0;
  return <Link href={href} className={`${active ? "active" : ""} ${className}`.trim()} aria-current={active ? "page" : undefined} aria-label={pending ? `${label}, ${inboxCount} item menunggu keputusan` : undefined} onClick={onClick}>
    <Icon aria-hidden="true" weight={active ? "fill" : "regular"}/><span>{label}</span>
    {pending && <b className="nav-badge" aria-hidden="true">{inboxCount}</b>}
  </Link>;
}
