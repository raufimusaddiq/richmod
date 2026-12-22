import { Link } from "../router";
import ListPreview from "./ListPreview";
import { money } from "../lib/format";
import { OTHER_CATEGORY_COLOR, categoryColorFor, categoryKey } from "../lib/categoryColors";
import { categoryLedgerHref } from "../lib/home";

export default function CategoryBars({ rows, colors, window, palette = null }) {
  if (!rows.length) return <p className="empty compact">Belum ada pengeluaran terkonfirmasi pada periode ini.</p>;
  return <ListPreview items={rows} label="kategori pengeluaran">{(visible, id) => <ul id={id} className="category-bars">{visible.map(row => {
    const color = row.other ? OTHER_CATEGORY_COLOR : colors.get(categoryKey(row)) || categoryColorFor(row, palette);
    const body = <>
      <span className="category-bars-name"><i style={{ background: color }} aria-hidden="true"/>{row.name}</span>
      <span className="category-bars-value"><small>{Math.round(row.share * 100)}%</small><b>{money(row.amount)}</b></span>
    </>;
    return <li key={row.id || row.name} data-other={row.other ? "true" : undefined}>{row.other ? <div className="category-bars-row">{body}</div> : <Link className="category-bars-row" href={categoryLedgerHref(row.id, window)} aria-label={`${row.name}, ${money(row.amount)}. Lihat transaksinya.`}>{body}</Link>}</li>;
  })}</ul>}</ListPreview>;
}
