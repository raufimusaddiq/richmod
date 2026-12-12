import { Link } from "../router";
import { ArrowRight } from "@phosphor-icons/react";
import CategoryBars from "./CategoryBars";
import CountUp from "./CountUp";
import { money } from "../lib/format";
import { rankedCategories } from "../lib/home";
import { categoryColorMap, categoryKey } from "../lib/categoryColors";
import { useCategoryPalette } from "./CategoryPaletteProvider";

export default function HomeExpenses({ overview, categories = [], categoryWindow, palette: suppliedPalette, failed = false, compare }) {
  const sharedPalette = useCategoryPalette();
  const activePalette = suppliedPalette || sharedPalette;
  const rows = rankedCategories(categories, 6, activePalette);
  const colors = categoryColorMap(categories, activePalette).colors;
  return <div>
    <div className="home-cell-head">
      <h2 id="home-expenses-title">Pengeluaran</h2>
      <Link className="home-head-link" href="/analytics">Rincian belanja <ArrowRight aria-hidden="true"/></Link>
    </div>
    <strong className="home-open-amount" aria-labelledby="home-expenses-title">{overview ? <CountUp text={money(overview.expense)}/> : "—"}</strong>
    {compare}
    {rows.length > 0 && <div className="home-stack cat-stack" role="img" aria-label="Pembagian pengeluaran per kategori">
      {rows.map(row => <span key={row.id || row.name} style={{ flex: `${Math.max(Number(row.share) || 0, 0.0001)} 1 0`, background: row.other ? "var(--chart-category-other)" : colors.get(categoryKey(row)) || "var(--chart-category-other)" }}/>)}
    </div>}
    {failed ? <p className="home-empty">Rincian pengeluaran belum termuat. Coba lagi untuk melihatnya.</p> : <CategoryBars items={categories} window={categoryWindow} palette={activePalette}/>}
  </div>;
}
