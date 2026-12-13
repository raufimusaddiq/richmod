import { Link } from "../router";
import { ArrowRight, Tray } from "@phosphor-icons/react";
import { useInboxCounts } from "./InboxCountProvider";
import { money } from "../lib/format";
import { transactionDisplayName } from "../lib/transactionView";

const plainType = {
  INCOME: "Pemasukan",
  EXPENSE: "Pengeluaran",
  REFUND: "Pengembalian dana",
  TRANSFER: "Transfer",
  UNCLASSIFIED: "Belum diklasifikasi",
};

export default function HomeChecks({ overview, transactions = [], failed = false }) {
  const { reviewCount: providerCount = 0 } = useInboxCounts();
  const needsReview = transactions.filter(item => item.status === "NEEDS_REVIEW").slice(0, 3);
  const overviewCount = overview?.reviewCount;
  const hasOverviewCount = typeof overviewCount === "number" && Number.isFinite(overviewCount);

  let status;
  if (failed && !needsReview.length && !hasOverviewCount) status = "unavailable";
  else if (needsReview.length) status = "items";
  else if (hasOverviewCount && overviewCount > 0) status = "count";
  else if (providerCount > 0) status = "provider";
  else if (hasOverviewCount) status = "clear";
  else status = "unavailable";

  const headCount = status === "provider" ? providerCount : hasOverviewCount && overviewCount > 0 ? overviewCount : status === "items" ? needsReview.length : 0;

  return <div>
    <div className="home-cell-head">
      <h2 id="home-checks-title">Perlu diperiksa</h2>
      {headCount > 0 && <Link className="home-head-link" href="/inbox?view=transactions">{status === "provider" ? `${headCount} hal` : `${headCount} catatan`} <ArrowRight aria-hidden="true"/></Link>}
    </div>
    {status === "clear" && <p className="home-empty">Kamu sudah memeriksa semua catatan.</p>}
    {status === "unavailable" && <p className="home-empty">Jumlah yang perlu diperiksa belum termuat. Buka Kotak Tinjauan untuk memeriksanya.</p>}
    {status === "provider" && <p className="home-empty">{headCount} hal menunggu keputusanmu di Kotak Tinjauan.</p>}
    {status === "count" && <p className="home-empty">{overviewCount} catatan perlu keputusanmu di Kotak Tinjauan. Catatan itu belum masuk hitungan sampai kamu memeriksanya.</p>}
    {status === "items" && <div className="home-review-list">
      {needsReview.map(item => {
        const kind = plainType[item.type] || "Catatan";
        const label = `${transactionDisplayName(item)}, ${kind}, ${money(item.amount)}, perlu diperiksa. Buka Kotak Tinjauan.`;
        return <Link key={item.id} className="home-review-open" href="/inbox?view=transactions" aria-label={label}>
          <span className="home-review-title"><Tray aria-hidden="true"/><span><b>{transactionDisplayName(item)}</b><small>{[item.categoryName || (item.type === "TRANSFER" ? "Transfer" : item.type === "INCOME" ? "Pemasukan" : "Belum dikategorikan"), item.accountName].filter(Boolean).join(" · ")}</small></span></span>
          <strong>{money(item.amount)} <ArrowRight aria-hidden="true"/></strong>
        </Link>;
      })}
    </div>}
  </div>;
}
