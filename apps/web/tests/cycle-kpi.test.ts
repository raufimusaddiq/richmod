import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { averageDailyText, baselineFor, deltaTone, deltaView, isComparisonTooEarly, isZero, kpiCells, shouldShowLastCycleCard } from "../app/lib/cycleKpi.js";
import { cycleFacts, earlyCycleFacts, firstCycleFacts, noSpendingFacts } from "./fixtures/cycle-review.mjs";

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
  expect(view.word).toBe(negative ? "turun" : "naik");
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


propTest("four KPI cells: active lead tile carries verdict and same-day plus median chips in neutral words", property(gen.constant(0), () => {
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
}));

propTest("closed KPI lead tile shows one full-cycle chip and a day-count footnote", property(gen.constant(0), () => {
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
}));


propTest("first cycle: the lead comparison is named as missing, never invented", property(gen.constant(0), () => {
  const cells = Object.fromEntries(kpiCells(firstCycleFacts()).map(cell => [cell.key, cell]));
  expect(cells.expense.chips).toEqual([]);
  expect(cells.expense.emptyComparison).toBe("Belum ada pembanding");
}));

propTest("a cycle with no spending shows zero everywhere and the served delta decides the tone", property(gen.constant(0), () => {
  const cells = Object.fromEntries(kpiCells(noSpendingFacts()).map(cell => [cell.key, cell]));
  expect(text(cells.expense.value)).toMatch(/^Rp\s?0$/);
  expect(cells.expense.chips[0].tone).toBe("good");
  expect(text(cells.net.value)).toMatch(/^Rp\s?0$/);
  expect(text(cells.saved.sub)).toMatch(/^Belum dialokasikan Rp\s?0$/);
}));
