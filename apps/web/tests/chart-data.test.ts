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

propTest("compactCategories pins the original cases", property(gen.constant(0), () => {
  const categories = count => Array.from({ length: count }, (_, index) => ({ id: String(index), name: `Kategori ${index}`, amount: String((count - index) * 100) }));
  expect(compactCategories(categories(0))).toEqual([]);
  expect(compactCategories(categories(1)).length).toBe(1);
  expect(compactCategories(categories(5)).length).toBe(5);
  expect(compactCategories(categories(6)).length).toBe(6);
  const compact = compactCategories(categories(10));
  expect(compact.slice(0, 5).map(item => item.name)).toEqual(["Kategori 0", "Kategori 1", "Kategori 2", "Kategori 3", "Kategori 4"]);
  expect(compact.at(-1).name).toBe("Kategori lain");
  expect(compact.at(-1).amount).toBe("1500");
  expect(Math.abs(compact.reduce((sum, item) => sum + item.share, 0) - 1) < 0.000001).toBe(true);
  expect(compactCategories([{ name: "Nol", amount: "0" }, { name: "Negatif", amount: "-1" }])).toEqual([]);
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

propTest("elapsedDaily pins the original cases", property(gen.constant(0), () => {
  const daily = Array.from({ length: 31 }, (_, index) => ({ period: `2026-08-${String(index + 1).padStart(2, "0")}` }));
  expect(elapsedDaily(daily, 6)).toEqual(daily.slice(0, 6));
  expect(elapsedDaily(daily, 0)).toEqual([]);
  expect(elapsedDaily(daily)).toBe(daily);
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

propTest("mapMonthlyCashflow pins the original cases", property(gen.constant(0), () => {
  const [month] = mapMonthlyCashflow([{ period: "2026-08", income: "1000", expense: "250", netCashflow: "750" }]);
  expect(month.incomeValue).toBe(1000);
  expect(month.expenseValue).toBe(250);
  expect(month.netValue).toBe(750);
  expect(month.label).toMatch(/Agu/);
  expect(mapMonthlyCashflow([])).toEqual([]);
  const items = [{ period: "2026-08", income: "1", expense: "1", netCashflow: "0" }, { period: "2026-09", income: "1", expense: "1", netCashflow: "0" }];
  expect(mapMonthlyCashflow(items, "2026-09").map(row => row.partial)).toEqual([false, true]);
  expect(mapMonthlyCashflow(items).map(row => row.partial)).toEqual([false, false]);
  expect(dayLabel("2026-08-29")).toMatch(/2026/);
  expect(dayLabel(null)).toBe("");
  const blank = [
    { period: "2026-06", income: "0", expense: "0", refund: "0", netCashflow: "0" },
    { period: "2026-07", income: "0", expense: "0", refund: "0", netCashflow: "0" },
    { period: "2026-08", income: "1000", expense: "250", refund: "0", netCashflow: "750" },
  ];
  expect(mapMonthlyCashflow(blank).map(row => row.period)).toEqual(["2026-08"]);
  expect(mapMonthlyCashflow(blank.map(item => ({ ...item, income: "0", expense: "0" })))).toEqual([]);
  expect(mapMonthlyCashflow([{ period: "2026-08", income: "0", expense: "0", refund: "250", netCashflow: "-250" }]).map(row => row.period)).toEqual(["2026-08"]);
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

propTest("net worth history pins the original cases", property(gen.constant(0), () => {
  const rows = netWorthHistoryRows([
    { observedAt: "2026-09-09T15:00:00+07:00", netWorthIdr: "300" },
    { observedAt: "2026-09-09T09:00:00+07:00", netWorthIdr: "200" },
    { observedAt: "2026-09-08T10:00:00+07:00", netWorthIdr: "100" },
  ]);
  expect(rows.map(row => row.value)).toEqual([100, 200, 300]);
  expect(rows.map(row => row.label)).toEqual(["8 Sep", "9 Sep", ""]);
  expect(rows.map(row => row.day)).toEqual(["8 Sep", "9 Sep", "9 Sep"]);
  expect(netWorthHistoryRows([])).toEqual([]);
  const spanned = netWorthHistoryRows([
    { observedAt: "2026-09-09T10:00:00+07:00", netWorthIdr: "200" },
    { observedAt: "2025-09-09T10:00:00+07:00", netWorthIdr: "100" },
  ]);
  expect(spanned.map(row => row.label)).toEqual(["9 Sep 2025", "9 Sep 2026"]);
  expect(spanned.map(row => row.day)).toEqual(["9 Sep 2025", "9 Sep 2026"]);
  const summary = netWorthHistorySummary(spanned);
  expect(summary).toMatch(/9 Sep 2025 sampai 9 Sep 2026/);
  expect(summary).toMatch(/tertinggi Rp\s200/);
  const single = netWorthHistoryRows([
    { observedAt: "2026-09-09T10:00:00+07:00", netWorthIdr: "200" },
    { observedAt: "2026-08-09T10:00:00+07:00", netWorthIdr: "100" },
  ]);
  expect(single.map(row => row.day)).toEqual(["9 Agu", "9 Sep"]);
  expect(netWorthHistorySummary(single)).not.toMatch(/2026/);
}));

propTest("dayLabel formats a full Indonesian date or empty for null", property(gen.int({ min: 2020, max: 2030 }), gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 }), (year, month, day) => {
  const value = `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
  expect(dayLabel(value)).toMatch(new RegExp(String(year)));
  expect(dayLabel(null)).toBe("");
}));
