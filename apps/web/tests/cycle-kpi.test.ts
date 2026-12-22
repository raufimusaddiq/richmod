import { expect } from "bun:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { component } from "./support/component.mjs";
import { averageDailyText, baselineFor, chartViewForHash, deltaTone, deltaView, isComparisonTooEarly, isZero, kpiCells, shouldShowLastCycleCard, sparseComparison } from "../app/lib/cycleKpi.js";
import { dayLabel } from "../app/lib/chartData.js";
import { money } from "../app/lib/format.js";
import { cycleFacts, earlyCycleFacts, firstCycleFacts, noSpendingFacts } from "./fixtures/cycle-review.mjs";

const KpiStrip = component("app/analytics/CycleDashboard.js").KpiStrip;
const LastCycleCard = component("app/analytics/CycleDashboard.js").LastCycleCard;
const CycleDetails = component("app/analytics/CycleDetails.js").CycleDetails;
const DailyTable = component("app/analytics/CycleWhere.js").DailyTable;
const PaceCard = component("app/analytics/CycleDashboard.js").PaceCard;

const text = (value: string) => value.replace(/ /g, " ");
const signedMoneyGen = gen.int({ min: -2000000, max: 2000000 }).map(value => String(value));
const zeroGen = gen.constantFrom("0", "0.00", "-0", "-0.00", "+0", "00.0");
const moneyGen = gen.oneOf(signedMoneyGen, zeroGen, gen.constant(null));

function referenceIsZero(value: unknown) {
  return /^[-+]?0+(\.0+)?$/.test(String(value).trim());
}

propTest("deltaTone: lower spending is good, higher income is good, zero and null are neutral", property(moneyGen, gen.bool(), (value, lowerIsBetter) => {
  const expected = value == null || referenceIsZero(value)
    ? "none"
    : String(value).trim().startsWith("-") === lowerIsBetter
      ? "good"
      : "bad";
  expect(deltaTone(value as string, lowerIsBetter)).toBe(expected);
  expect(isZero(value as string)).toBe(value == null ? false : referenceIsZero(value));
}));


const relativeGen = gen.oneOf(gen.constant(null), gen.int({ min: -200, max: 200 }).map(value => String(value / 100)), gen.constant("abc"));

propTest("deltaView never invents a percentage and marks direction as text", property(moneyGen, relativeGen, gen.bool(), (value, relative, lowerIsBetter) => {
  const view = deltaView(value as string, { relative: relative as string, lowerIsBetter });
  if (value == null) {
    expect(view).toEqual({ tone: "none", empty: true, mark: "", text: "—", percent: "" });
    return;
  }
  if (referenceIsZero(value)) {
    expect(view.zero).toBe(true);
    expect(view.tone).toBe("none");
    expect(view.mark).toBe("");
    expect(view.text).not.toContain("+");
    return;
  }
  const negative = String(value).trim().startsWith("-");
  expect(view.mark).toBe(negative ? "▼" : "▲");
  expect(view.word).toBe(negative ? "lebih rendah" : "lebih tinggi");
  expect(view.tone).toBe(negative === lowerIsBetter ? "good" : "bad");
  expect(text(view.text)).not.toContain("-");
  if (relative == null || !Number.isFinite(Number(relative))) expect(view.percent).toBe("");
  else expect(view.percent.startsWith("(") && view.percent.endsWith(")")).toBe(true);
}));


const stateGen = gen.constantFrom("ACTIVE", "CLOSED", "OTHER");

propTest("baseline selection names the same elapsed day or the previous full cycle", property(stateGen, gen.int({ min: 0, max: 31 }), (state, days) => {
  const baseline = baselineFor({ state }, days);
  if (state === "ACTIVE") {
    expect([baseline.delta, baseline.relative, baseline.field]).toEqual(["deltaVsPrevious", "relativeDeltaVsPrevious", "previous"]);
    expect(baseline.label).toBe(days ? `vs siklus lalu di hari ke-${days}` : "vs siklus lalu di hari yang sama");
  } else {
    expect([baseline.delta, baseline.relative, baseline.field]).toEqual(["deltaVsPreviousFullCycle", "relativeDeltaVsPreviousFullCycle", "previousFullCycle"]);
    expect(baseline.label).toBe("vs siklus lalu (penuh)");
  }
}));


propTest("shouldShowLastCycleCard holds only for an active salary cycle on days 1-7 with a previous cycle", property(gen.int({ min: -1, max: 10 }), gen.bool(), gen.constantFrom("SALARY_CYCLE", "CALENDAR_MONTH"), gen.constantFrom("ACTIVE", "CLOSED"), (days, hasPrevious, kind, state) => {
  const facts = { spendingShape: { days }, previousCycle: hasPrevious ? { start: "2026-08-26" } : null, period: { kind, state } };
  const expected = kind === "SALARY_CYCLE" && state === "ACTIVE" && Number.isInteger(days) && days >= 1 && days <= 7 && hasPrevious;
  expect(shouldShowLastCycleCard(facts)).toBe(expected);
}));

propTest("isComparisonTooEarly holds only for an active cycle on days 1-3", property(gen.int({ min: -1, max: 8 }), gen.oneOf(gen.constant("ACTIVE"), gen.constant("CLOSED"), gen.constant(null)), (days, state) => {
  const facts = state === null ? null : { period: { state }, spendingShape: { days } };
  const expected = Boolean(state === "ACTIVE" && Number.isInteger(days) && days <= 3);
  expect(isComparisonTooEarly(facts)).toBe(expected);
}));


propTest("the daily average is the served rounded figure, never rounded in the browser", property(gen.oneOf(gen.constant("700000"), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), gen.constant(null), gen.constant(undefined)), (rounded) => {
  expect(averageDailyText({ averageDailyExpense: "700000.40", averageDailyExpenseRounded: rounded })).toBe(rounded ?? null);
}));


const kpiFixtureGen = gen.constantFrom("active", "closed", "first", "noSpending");

propTest("KPI cells follow the served cycle facts for active, closed, first and no-spending cycles", property(kpiFixtureGen, (kind) => {
  if (kind === "first") {
    const cells = Object.fromEntries(kpiCells(firstCycleFacts()).map(cell => [cell.key, cell]));
    expect(cells.expense.chips).toEqual([]);
    expect(cells.expense.emptyComparison).toBe("Belum ada pembanding");
    return;
  }
  if (kind === "noSpending") {
    const cells = Object.fromEntries(kpiCells(noSpendingFacts()).map(cell => [cell.key, cell]));
    expect(text(cells.expense.value)).toMatch(/^Rp\s?0$/);
    expect(cells.expense.chips[0].tone).toBe("good");
    expect(text(cells.net.value)).toMatch(/^Rp\s?0$/);
    expect(text(cells.saved.sub)).toMatch(/^Belum dialokasikan Rp\s?0$/);
    return;
  }
  if (kind === "closed") {
    const facts = cycleFacts("2026-08-26");
    const cells = kpiCells(facts);
    const expense = cells[0];
    expect(expense.chips.length).toBe(1);
    expect(expense.chips[0].text).toMatch(/vs siklus lalu \(penuh\)$/);
    expect(expense.footnote).toMatch(/6 hari · siklus lalu 31 hari · per hari ada di Siklus ke siklus/);
    expect(cells[2].label).toBe("Arus kas bersih");
    delete facts.takeaways.verdict;
    expect(kpiCells(facts)[0].verdict).toBe("");
    facts.comparison = { ...facts.comparison, previous: null, previousFullCycle: null, expense: { ...facts.comparison.expense, deltaVsPreviousFullCycle: null, relativeDeltaVsPreviousFullCycle: null, previousFullCycle: null } };
    const missing = kpiCells(facts)[0];
    expect(missing.chips).toEqual([]);
    expect(missing.emptyComparison).toBe("Belum ada pembanding");
    return;
  }
  const facts = cycleFacts();
  const cells = Object.fromEntries(kpiCells(facts).map(cell => [cell.key, cell]));
  expect(Object.keys(cells)).toEqual(["expense", "income", "net", "saved"]);
  expect(cells.expense.lead).toBe(true);
  expect(cells.expense.label).toMatch(/hari ke-6$/);
  expect(cells.expense.verdict).toBe(facts.takeaways.verdict);
  expect(cells.expense.chips.length).toBe(2);
  expect(cells.expense.chips[0].tone).toBe("bad");
  expect(cells.expense.chips[0].mark).toBe("▲");
  expect(cells.expense.chips[0].text).toMatch(/50% vs siklus lalu$/);
  expect(cells.expense.chips[1].text).toMatch(/10,5% vs median 3 siklus$/);
  expect(cells.income.chips).toBeUndefined();
  expect(cells.net.label).toBe("Arus kas bersih sejauh ini");
  expect(cells.net.footnote).toBe("belum final");
  expect(cells.saved.sub).toMatch(/^Belum dialokasikan Rp/);
  expect(JSON.stringify(kpiCells(facts))).not.toMatch(/hemat|boros/);
})
  .example(["active"])
  .example(["closed"])
  .example(["first"])
  .example(["noSpending"]));

const sparseAmountGen = gen.oneOf(gen.constant("0"), gen.constant("-500000"), gen.constant("1690000"), gen.constant("1980000"), gen.int({ min: 1, max: 90000000 }).map(String), gen.constant(null));

propTest("sparse comparison uses served like-for-like baselines and exact labels without verdicts", property(gen.int({ min: 1, max: 3 }), gen.bool(), gen.bool(), sparseAmountGen, sparseAmountGen, sparseAmountGen, (count, active, medianEligible, current, previous, median) => {
  const facts = {
    period: { state: active ? "ACTIVE" : "CLOSED" },
    daily: Array.from({ length: count }, (_, index) => ({ period: `2026-09-0${index + 1}`, expense: "0" })),
    cashflow: { expense: current },
    comparison: { median3Available: medianEligible, expense: { amount: "999999", previous: active ? previous : null, previousFullCycle: active ? null : previous, median3: median } },
    spendingShape: { averageDailyExpenseRounded: "100000" },
  };
  const view = sparseComparison(facts);
  expect(view.count).toBe(count);
  expect(view.rows[0].value).toBe(current);
  const keys = view.rows.map(row => row.key);
  const medianShown = medianEligible && median != null;
  expect(keys[0]).toBe("current");
  expect(keys.includes("previous")).toBe(previous != null);
  expect(keys.includes("median")).toBe(medianShown);
  if (active) {
    expect(view.rows.every(row => !row.label.includes("hari 1–"))).toBe(true);
    expect(view.baseline.startsWith(count === 1 ? "Hari 1" : `Hari 1–${count}`)).toBe(true);
  } else {
    expect(view.baseline).toBe("Siklus penuh");
    if (previous != null) expect(view.rows.find(row => row.key === "previous")?.label).toBe("Siklus lalu · penuh");
  }
  expect(view.baseline).not.toContain("Hari 1–1");
  for (const row of view.rows) {
    expect(row.width).toBeGreaterThanOrEqual(0);
    expect(row.width).toBeLessThanOrEqual(100);
    if (Number(row.value) < 0) expect(row.width).toBe(0);
    if (row.value == null) expect(text(row.text)).toBe("—");
    if (row.value === "0") expect(text(row.text)).toMatch(/^Rp\s?0$/);
  }
  expect(view.hasComparison).toBe(previous != null || medianShown);
  if (!view.hasComparison) expect(view.note).toMatch(/^Belum ada pembanding/);
  expect(JSON.stringify(view)).not.toMatch(/lebih tinggi|lebih rendah|boros|hemat/);
})
  .example([2, true, true, "1690000", "1980000", null])
  .example([2, true, true, "-500000", "1980000", "300000"])
  .example([2, true, false, "100000", "200000", "300000"])
  .example([1, true, false, "0", null, null])
  .example([3, false, true, "0", "0", "0"]));

propTest("chart deep links pick daily or cumulative views and ignore unrelated hashes", property(gen.constantFrom("#daily", "#spending-shape", "#quality", "#position", "", null), gen.constantFrom("daily", "cumulative"), (hash, fallback) => {
  expect(chartViewForHash(hash, fallback)).toBe(hash === "#spending-shape" ? "cumulative" : hash === "#daily" ? "daily" : fallback);
})
  .example(["#spending-shape", "daily"])
  .example(["#daily", "cumulative"])
  .example(["#quality", "daily"]));

propTest("missing money renders as a dash while served zero stays zero", property(gen.bool(), (zero) => {
  const facts = cycleFacts();
  const value = zero ? "0" : null;
  facts.cashflow = { ...facts.cashflow, expense: value, income: value, netCashflow: value, savingsAllocated: value, unallocatedSurplus: value };
  const cells = Object.fromEntries(kpiCells(facts).map(cell => [cell.key, cell]));
  if (zero) {
    expect(text(cells.expense.value)).toMatch(/^Rp\s?0$/);
    expect(text(cells.income.value)).toMatch(/^Rp\s?0$/);
    expect(text(cells.saved.value)).toMatch(/^Rp\s?0$/);
    expect(text(cells.saved.sub)).toMatch(/^Belum dialokasikan Rp\s?0$/);
  } else {
    expect(cells.expense.value).toBe("—");
    expect(cells.income.value).toBe("—");
    expect(cells.saved.value).toBe("—");
    expect(cells.saved.sub).toBe("Belum dialokasikan —");
    expect(cells.net.value).toBe("—");
  }
})
  .example([true])
  .example([false]));

propTest("KpiStrip renders exact headline and phase-appropriate deltas for every cycle state", property(gen.constantFrom("early", "active", "closed", "first", "zero", "shorter"), (kind) => {
  const shorter = () => {
    const facts = cycleFacts();
    facts.spendingShape = { ...facts.spendingShape, days: 31 };
    facts.comparison = { ...facts.comparison, median3Available: false, previous: { ...facts.comparison.previous, measuredUntil: "2026-09-24" } };
    return facts;
  };
  const facts = kind === "early" ? earlyCycleFacts() : kind === "active" ? cycleFacts() : kind === "closed" ? cycleFacts("2026-08-26") : kind === "first" ? firstCycleFacts() : kind === "zero" ? noSpendingFacts() : shorter();
  const html = text(renderToStaticMarkup(React.createElement(KpiStrip, { facts, updated: 1 })));
  expect(html).toContain('id="position"');
  expect(html).toContain("Pengeluaran bersih");
  expect(html).toContain("Pemasukan");
  expect(html).toContain("Sisa belum dialokasikan");
  expect(html).not.toContain("undefined");
  expect(html).not.toContain("NaN");
  if (facts.takeaways.verdict) expect(html).not.toContain(facts.takeaways.verdict);
  if (kind === "early") {
    expect(html).not.toContain("vs siklus lalu");
    expect(html).not.toContain("Perbandingan mulai hari ke-4.");
  }
  if (kind === "active") {
    expect(html).toContain("vs siklus lalu");
    expect(html).toContain("vs median 3 siklus");
  }
  if (kind === "closed") expect(html).toContain("vs siklus lalu (penuh)");
  if (kind === "first") expect(html).toContain("Belum ada pembanding");
  if (kind === "zero") expect(html).toMatch(/Rp 0/);
  if (kind === "shorter") {
    expect(html).toContain("31 vs 29 hari");
    expect(html).not.toContain("vs median 3 siklus");
    const baseline = baselineFor(facts.period, 31, facts.comparison);
    expect(baseline.label).toContain("31 vs 29 hari");
    expect(baseline.label).not.toContain("hari ke-");
    expect(baseline.same).toContain("31 vs 29 hari");
  }
})
  .example(["early"])
  .example(["active"])
  .example(["closed"])
  .example(["first"])
  .example(["zero"])
  .example(["shorter"]));

propTest("CycleDetails renders sparse comparison bars and clean states for early, closed, first, zero and empty cycles", property(gen.constantFrom("early", "active", "closed", "first", "zero", "empty"), (kind) => {
  let facts;
  if (kind === "early") facts = earlyCycleFacts();
  else if (kind === "active") facts = cycleFacts();
  else if (kind === "closed") facts = cycleFacts("2026-08-26");
  else if (kind === "first") facts = firstCycleFacts();
  else if (kind === "zero") facts = noSpendingFacts();
  else {
    facts = cycleFacts();
    facts.daily = [];
    facts.spendingShape = { ...facts.spendingShape, days: 0, averageDailyExpenseRounded: null, peakDay: null, peakExpense: null, peakShareOfExpense: null };
    facts.pace = { previousFullCycle: null, median3: null };
  }
  const html = text(renderToStaticMarkup(React.createElement(CycleDetails, { facts, updated: 1 })));
  expect(html).toContain('id="daily"');
  expect(html).toContain('id="spending-shape"');
  expect(html).toContain('aria-pressed="true">Harian');
  expect(html).toContain('aria-pressed="false">Kumulatif');
  expect(html).toContain("Laju pengeluaran");
  expect(html).not.toContain("undefined");
  expect(html).not.toContain("NaN");
  if (kind === "early") {
    expect(html).toContain("Hari 1–2 · siklus lalu pada hari yang sama");
    expect(html).toContain("Siklus ini");
    expect(html).toContain("Siklus lalu");
    expect(html).toContain("Rp 1.690.000");
    expect(html).toContain("Rp 1.980.000");
    expect(html).toContain("/transactions?from=2026-09-05&amp;to=2026-09-05");
    expect(html).not.toContain("Hari 1–1");
    expect(html).not.toContain("Siklus ini · hari");
    expect(html).not.toContain("vs siklus lalu");
  } else {
    expect(html).not.toContain("Hari 1–");
  }
  if (kind === "closed") expect(html).toContain("vs siklus lalu (penuh)");
  if (kind === "first") expect(html).toContain("Belum ada pembanding");
  if (kind === "zero") {
    expect(html).toContain("Belum ada pengeluaran bersih");
    expect(html).toContain("6 Sep 2026");
    expect(html).toContain("Total sampai hari ini");
    expect(html).toContain("Lihat 4 lainnya");
  }
  if (kind === "empty") {
    expect(html).toContain("Belum ada data harian pada periode ini.");
    expect(html).toContain("Belum ada data harian untuk grafik kumulatif.");
  }
})
  .example(["early"])
  .example(["active"])
  .example(["closed"])
  .example(["first"])
  .example(["zero"])
  .example(["empty"]));

propTest("zero net days keep a transaction link when gross or refund exists", property(gen.constantFrom("gross", "refund", "none"), (kind) => {
  const facts = noSpendingFacts();
  const index = facts.daily.length - 1;
  const day = facts.daily[index].period;
  if (kind === "gross") facts.daily[index] = { ...facts.daily[index], grossExpense: "500000" };
  if (kind === "refund") facts.daily[index] = { ...facts.daily[index], refund: "500000" };
  const html = text(renderToStaticMarkup(React.createElement(CycleDetails, { facts, updated: 1 })));
  expect(html.includes(`/transactions?from=${day}&amp;to=${day}`)).toBe(kind !== "none");
})
  .example(["gross"])
  .example(["refund"])
  .example(["none"]));

propTest("daily and pace previews show the latest two rows, count the rest and keep original indexes and full meeting tables", property(gen.constantFrom("six", "seven"), gen.bool(), (kind, meeting) => {
  const facts = kind === "six" ? cycleFacts() : cycleFacts("2026-09-25");
  const step = meeting ? "spending-shape" : "";
  const last = facts.daily.length - 1;
  const dailyHtml = text(renderToStaticMarkup(React.createElement(DailyTable, { facts, step })));
  for (const day of facts.daily.slice(-2)) expect(dailyHtml).toContain(dayLabel(day.period));
  expect(dailyHtml).toContain(text(money(facts.daily[last].cumulativeExpense)));
  if (meeting) {
    for (const day of facts.daily) expect(dailyHtml).toContain(dayLabel(day.period));
    expect(dailyHtml).not.toContain("list-preview-toggle");
    expect(dailyHtml).not.toContain("lainnya");
  } else {
    expect(dailyHtml).not.toContain(dayLabel(facts.daily[0].period));
    expect(dailyHtml).toContain(`Lihat ${facts.daily.length - 2} lainnya`);
  }
  const paceHtml = text(renderToStaticMarkup(React.createElement(PaceCard, { facts, step, controls: null })));
  expect(paceHtml).toContain(`data-row-prefix="Hari ">${last + 1}<`);
  expect(paceHtml).toContain(`data-row-prefix="Hari ">${last}<`);
  expect(paceHtml).toContain(text(money(facts.daily[last].cumulativeExpense)));
  expect(paceHtml).toContain(text(money(facts.pace.previousFullCycle[last])));
  if (facts.pace.median3) expect(paceHtml).toContain(text(money(facts.pace.median3[last])));
  if (meeting) {
    expect(paceHtml).toContain(`data-row-prefix="Hari ">1<`);
    expect(paceHtml).not.toContain("list-preview-toggle");
    expect(paceHtml).not.toContain("lainnya");
  } else {
    expect(paceHtml).not.toContain(`data-row-prefix="Hari ">1<`);
    expect(paceHtml).toContain(`Lihat ${facts.daily.length - 2} lainnya`);
  }
})
  .example(["six", false])
  .example(["six", true])
  .example(["seven", false])
  .example(["seven", true]));

propTest("the compact previous-cycle card keeps its review action gated to the first week", property(gen.bool(), (hasPrevious) => {
  const facts = earlyCycleFacts();
  if (!hasPrevious) facts.previousCycle = null;
  const html = text(renderToStaticMarkup(React.createElement(LastCycleCard, { facts, meeting: false, onReviewPrevious() {} })));
  if (!hasPrevious) {
    expect(html).toBe("");
    return;
  }
  expect(html).toContain('id="last-cycle"');
  expect(html).toContain("Siklus lalu");
  expect(html).toContain("26 Agu 2026");
  expect(html).toContain("Rp 10.960.000");
  expect(html).toContain("Tinjau siklus lalu");
  expect(html).not.toContain("sudah ditutup");
  expect(html).not.toContain("tutup dulu");
})
  .example([true])
  .example([false]));
