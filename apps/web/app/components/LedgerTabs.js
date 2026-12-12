import { Link } from "../router";

export const LEDGER_TABS = [
  ["transactions", "Transaksi", "/transactions"],
  ["documents", "Bukti", "/documents"],
];

export function ledgerTabForPathname(pathname) {
  return pathname === "/documents" ? "documents" : "transactions";
}

const SIMPLE_ID = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;

export function safePathId(value) {
  const id = String(value ?? "").trim();
  return SIMPLE_ID.test(id) ? id : "";
}

export function documentHref(id) {
  const safe = safePathId(id);
  return safe ? `/documents?open=${encodeURIComponent(safe)}` : "";
}

export function transactionHref(id) {
  const safe = safePathId(id);
  return safe ? `/transactions?open=${encodeURIComponent(safe)}` : "";
}

export function proofStatus(item) {
  if (!item) return { key: "unread", text: "Belum terbaca" };
  if (item.status === "FAILED" && !item.reprocessing) return { key: "unread", text: "Belum terbaca" };
  if (item.reprocessing || ["PENDING", "PROCESSING", "RECEIVED", "CLASSIFIED"].includes(item.status)) return { key: "processing", text: "Sedang dibaca" };
  if (item.needsReview || item.status === "NEEDS_REVIEW") return { key: "review", text: "Perlu diperiksa" };
  return { key: "read", text: "Terbaca" };
}

export function proofCounts(items) {
  const counts = { review: 0, read: 0, unread: 0, processing: 0 };
  for (const item of items || []) counts[proofStatus(item).key] += 1;
  return counts;
}

export function LedgerTabs({ active }) {
  return <nav className="ledger-tabs" data-slide aria-label="Bagian Catatan">
    {LEDGER_TABS.map(([key, text, href]) => <Link
      key={key}
      href={href}
      aria-current={active === key ? "page" : undefined}
      className={active === key ? "active" : undefined}
      data-ledger-tab={key}
    >{text}</Link>)}
  </nav>;
}

export default LedgerTabs;
