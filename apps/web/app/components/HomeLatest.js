import { Link } from "../router";
import { ArrowRight } from "@phosphor-icons/react";
import TransactionList from "./TransactionList";
import ListPreview from "./ListPreview";

export default function HomeLatest({ transactions = [], categoryColors, failed = false }) {
  return <div>
    <div className="home-cell-head">
      <h2 id="home-latest-title">Catatan terbaru</h2>
      <Link className="home-head-link" href="/transactions">Semua transaksi <ArrowRight aria-hidden="true"/></Link>
    </div>
    {failed ? <p className="home-empty">Catatan terbaru belum termuat. Coba lagi untuk melihatnya.</p> : transactions.length ? <ListPreview items={transactions} label="catatan terbaru">{(visible, id) => <div id={id}><TransactionList compact items={visible} categoryColors={categoryColors}/></div>}</ListPreview> : <p className="home-empty">Belum ada catatan. Catat transaksi pertamamu untuk melihatnya di sini.</p>}
  </div>;
}
