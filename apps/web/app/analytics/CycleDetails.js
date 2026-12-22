import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { chartViewForHash, sparseComparison } from "../lib/cycleKpi";
import { DailyCard, DailyTable } from "./CycleWhere";
import { KpiStrip, PaceCard } from "./CycleDashboard";
import { SectionTitle } from "./shared";

function SparseDaily({ facts, step, comparison, title, controls }) {
  return <section id="daily" className="dash-card daily-card sparse-daily" aria-labelledby="daily-title">
    <div className="dash-card-head">
      <div className="dash-card-heading">
        <SectionTitle id="daily-title" title={title}/>
        <p className="sparse-baseline">{comparison.baseline}</p>
      </div>
      {controls}
    </div>
    <dl className="sparse-bars" aria-label={comparison.active ? `Perbandingan pengeluaran bersih ${comparison.prefix.toLowerCase()}` : "Perbandingan pengeluaran bersih siklus"}>
      {comparison.rows.map(row => <div key={row.key} data-series={row.key}>
        <dt>{row.label}</dt>
        <dd>
          <span className="sparse-track" aria-hidden="true"><i style={{ width: `${row.width}%` }}/></span>
          <strong>{row.text}</strong>
        </dd>
      </div>)}
    </dl>
    {comparison.note && <p className="sparse-note">{comparison.note}</p>}
    <div className="sparse-daily-table">
      <DailyTable facts={facts} step={step}/>
    </div>
  </section>;
}

export function CycleDetails({ facts, step = "", updated = 0 }) {
  const daily = Array.isArray(facts.daily) ? facts.daily : [];
  const empty = daily.length === 0;
  const sparse = daily.length > 0 && daily.length <= 3;
  const comparison = sparse ? sparseComparison(facts) : null;
  const [view, setView] = useState(() => typeof window === "undefined" ? "daily" : chartViewForHash(window.location.hash));
  const [hashSignal, setHashSignal] = useState(0);
  const pendingFocus = useRef(false);
  const dailyView = useRef(null);
  const cumulativeView = useRef(null);
  const title = step === "spending-shape" ? "Belanja harian" : "Ritme harian";

  useEffect(() => {
    const sync = () => {
      const hash = window.location.hash;
      if (hash !== "#daily" && hash !== "#spending-shape") return;
      setView(current => chartViewForHash(hash, current));
      setHashSignal(value => value + 1);
    };
    window.addEventListener("hashchange", sync);
    return () => window.removeEventListener("hashchange", sync);
  }, []);

  useEffect(() => {
    if (!hashSignal) return;
    const id = window.location.hash.slice(1);
    if (id !== "daily" && id !== "spending-shape") return;
    document.getElementById(id)?.scrollIntoView({ block: "start" });
  }, [hashSignal, view]);

  useLayoutEffect(() => {
    if (!pendingFocus.current) return;
    pendingFocus.current = false;
    const target = (view === "daily" ? dailyView : cumulativeView).current;
    target?.querySelector(`button[data-view="${view}"]`)?.focus({ preventScroll: true });
  }, [view]);

  const choose = (next, event) => {
    pendingFocus.current = event?.currentTarget === document.activeElement;
    setView(next);
    const hash = next === "cumulative" ? "#spending-shape" : "#daily";
    if (typeof window !== "undefined" && window.location.hash !== hash && window.history?.replaceState) {
      window.history.replaceState(null, "", `${window.location.pathname}${window.location.search}${hash}`);
    }
  };

  const controls = <div className="cycle-chart-switch" role="group" aria-label="Tampilan grafik belanja">
    <button type="button" data-view="daily" aria-pressed={view === "daily"} onClick={event => choose("daily", event)}>Harian</button>
    <button type="button" data-view="cumulative" aria-pressed={view === "cumulative"} onClick={event => choose("cumulative", event)}>Kumulatif</button>
  </div>;

  return <div className="cycle-overview-band">
    <KpiStrip facts={facts} updated={updated}/>
    <section className="cycle-chart" aria-label="Grafik belanja siklus">
      <div className="cycle-chart-view" ref={dailyView} hidden={view !== "daily"}>
        {empty
          ? <section id="daily" className="dash-card daily-card cycle-chart-empty" aria-labelledby="daily-title">
            <div className="dash-card-head">
              <div className="dash-card-heading"><SectionTitle id="daily-title" title={title}/></div>
              {controls}
            </div>
            <p className="empty compact">Belum ada data harian pada periode ini. Angka per hari tampil setelah transaksi tercatat.</p>
          </section>
          : sparse
            ? <SparseDaily facts={facts} step={step} comparison={comparison} title={title} controls={controls}/>
            : <DailyCard facts={facts} step={step} controls={controls}/>}
      </div>
      <div className="cycle-chart-view" ref={cumulativeView} hidden={view !== "cumulative"}>
        {empty
          ? <section id="spending-shape" className="dash-card pace-card cycle-chart-empty" aria-labelledby="shape-title">
            <div className="dash-card-head">
              <div className="dash-card-heading"><SectionTitle id="shape-title" title="Laju pengeluaran"/></div>
              {controls}
            </div>
            <p className="empty compact">Belum ada data harian untuk grafik kumulatif.</p>
          </section>
          : <PaceCard facts={facts} step={step} controls={controls}/>}
      </div>
    </section>
  </div>;
}
