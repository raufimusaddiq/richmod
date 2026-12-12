import { Link } from "../router";
import { ArrowRight } from "@phosphor-icons/react";
import CountUp from "./CountUp";
import { money, dateTime, amountTone } from "../lib/format";

export default function HomeWealth({ latestWealth }) {
  const wealthDate = latestWealth?.observedAt ? dateTime(latestWealth.observedAt) : null;
  const wealthItems = latestWealth?.items || [];
  const wealthAssetCount = wealthItems.filter(item => item.side === "ASSET").length;
  const wealthLiabilityCount = wealthItems.filter(item => item.side === "LIABILITY").length;
  return <Link className="home-wealth-open overview-wealth" href={latestWealth?.id ? `/wealth?snapshotId=${latestWealth.id}` : "/wealth"} aria-labelledby="home-wealth-title">
    <div className="home-cell-head no-link"><h2 id="home-wealth-title">Posisi kekayaan</h2></div>
    <strong className="home-wealth-total">{latestWealth ? <CountUp text={money(latestWealth.netWorthIdr)}/> : "—"}</strong>
    {latestWealth && <div className="home-wealth-rows" aria-label="Ringkasan aset dan kewajiban">
      <div><div><b>Total aset</b><small>{wealthAssetCount} akun</small></div><strong className={amountTone(latestWealth.assetTotalIdr)}><CountUp text={money(latestWealth.assetTotalIdr)}/></strong></div>
      <div><div><b>Total kewajiban</b><small>{wealthLiabilityCount} akun</small></div><strong className={amountTone(latestWealth.liabilityTotalIdr, true)}><CountUp text={money(latestWealth.liabilityTotalIdr)}/></strong></div>
    </div>}
    <small className="home-open-below">{wealthDate ? `Diamati ${wealthDate}` : "Saldo kekayaan belum dicatat"}</small>
    <span className="home-head-link" style={{ marginTop: 12 }}>Buka Kekayaan <ArrowRight aria-hidden="true"/></span>
  </Link>;
}
