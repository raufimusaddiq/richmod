import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { compactCategories, dayLabel, elapsedDaily, mapMonthlyCashflow, netWorthHistoryRows, netWorthHistorySummary } from "../app/lib/chartData.js";

const categoryGen = gen.record({
  name: gen.string({ minLength: 1, maxLength: 12, charset: "ascii_printable" }),
  amount: gen.oneOf(gen.int({ min: -1000, max: 100000 }).map(value => String(value)), gen.constant("0"), gen.constant("")),
});

propTest("compactCategories keeps positives sorted descending and groups the tail", property(gen.array(categoryGen, { maxLength: 12 }), gen.int({ min: 1, max: 8 }), (items, limit) => {
  const compact = compactCategories(items, limit);
  const positives = items.filter(item => Number(item.amount || 0) > 0);
  const total = positives.reduce((sum, item) => sum + Number(item.amount || 0), 0);
  expect(compact.length).toBeLessThanOrEqual(limit + 1);
  const grouped = positives.length > limit;
  const body = grouped ? compact.slice(0, -1) : compact;
  for (let i = 1; i < body.length; i++) expect(Number(body[i - 1].amount) >= Number(body[i].amount)).toBe(true);
  if (positives.length > limit) {
    expect(compact.at(-1).name).toBe("Kategori lain");
    expect(compact.slice(0, -1).length).toBe(limit);
  } else {
    expect(compact.length).toBe(positives.length);
  }
  if (total > 0) expect(Math.abs(compact.reduce((sum, item) => sum + item.share, 0) - 1) < 0.000001).toBe(true);
  else expect(compact.every(item => item.share === 0)).toBe(true);
}));


const dailyGen = gen.array(gen.record({ period: gen.string({ minLength: 4, maxLength: 10, charset: "ascii" }) }), { maxLength: 31 });

propTest("elapsedDaily slices to elapsed days and keeps identity without a count", property(dailyGen, gen.option(gen.int({ min: -2, max: 40 })), gen.int({ min: 0, max: 31 }), (daily, days, probe) => {
  if (days == null) {
    expect(elapsedDaily(daily)).toBe(daily);
  } else {
    const result = elapsedDaily(daily, days);
    expect(result).toEqual(daily.slice(0, Math.max(days, 0)));
  }
  expect(elapsedDaily(daily, 0)).toEqual([]);
  expect(elapsedDaily(daily, probe).length).toBeLessThanOrEqual(Math.min(probe, daily.length));
}));


const monthGen = gen.record({
  period: gen.oneOf(gen.constant("2026-06"), gen.constant("2026-07"), gen.constant("2026-08"), gen.constant("2026-09")),
  income: gen.oneOf(gen.constant("0"), gen.constant("1000"), gen.constant("1"), gen.constant("")),
  expense: gen.oneOf(gen.constant("0"), gen.constant("250"), gen.constant("1"), gen.constant("")),
  refund: gen.oneOf(gen.constant("0"), gen.constant("250"), gen.constant("")),
  netCashflow: gen.oneOf(gen.constant("0"), gen.constant("750"), gen.constant("-250"), gen.constant("")),
});

propTest("mapMonthlyCashflow converts values, marks partial and trims leading blanks", property(gen.array(monthGen, { maxLength: 6 }), gen.oneOf(gen.constant(""), gen.constant("2026-08"), gen.constant("2026-09")), (items, partialPeriod) => {
  const rows = mapMonthlyCashflow(items, partialPeriod);
  for (const row of rows) {
    expect(row.incomeValue).toBe(Number(row.income || 0));
    expect(row.expenseValue).toBe(Number(row.expense || 0));
    expect(row.netValue).toBe(Number(row.netCashflow || 0));
    expect(row.partial).toBe(Boolean(partialPeriod) && row.period === partialPeriod);
  }
  const first = items.findIndex(item => Number(item.income || 0) !== 0 || Number(item.expense || 0) !== 0 || Number(item.refund || 0) !== 0);
  expect(rows.map(row => row.period)).toEqual(first < 0 ? [] : items.slice(first).map(item => item.period));
}));


const historyGen = gen.array(gen.record({
  observedAt: gen.oneOf(
    gen.constant("2026-09-09T15:00:00+07:00"),
    gen.constant("2026-09-09T09:00:00+07:00"),
    gen.constant("2026-09-08T10:00:00+07:00"),
    gen.constant("2025-09-09T10:00:00+07:00"),
    gen.constant("2026-08-09T10:00:00+07:00"),
  ),
  netWorthIdr: gen.int({ min: -100000, max: 1000000 }).map(value => String(value)),
}), { maxLength: 6 });

propTest("netWorthHistoryRows is oldest first with repeated days unlabelled", property(historyGen, (items) => {
  const rows = netWorthHistoryRows(items);
  expect(rows.length).toBe(items.length);
  expect(rows.map(row => row.value)).toEqual([...items].reverse().map(item => Number(item.netWorthIdr || 0)));
  const seen = new Map();
  rows.forEach((row, index) => {
    expect(row.slot).toBe(index);
    if (seen.has(row.day)) expect(row.label).toBe("");
    else { seen.set(row.day, true); expect(row.label).toBe(row.day); }
  });
}));


propTest("dayLabel formats a full Indonesian date or empty for null", property(gen.int({ min: 2020, max: 2030 }), gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 }), (year, month, day) => {
  const value = `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
  expect(dayLabel(value)).toMatch(new RegExp(String(year)));
  expect(dayLabel(null)).toBe("");
}));
