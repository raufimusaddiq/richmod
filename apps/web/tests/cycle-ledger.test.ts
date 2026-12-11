import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { adjacentCycles, buildLedger, buildMatrix, directionMark, directionText, hasPace, mapPace, millionTickFormatter, paceAxis, paceCeiling, paceCurves, paceEndLabels, paceMarkerNote, paceReferences, paceTicks, provisionalDays, compactMillions, signedMillions } from "../app/lib/cycleLedger.js";
import { readReviewSelection, selectionHref } from "../app/lib/cycleReview.js";
import { cycleFacts, stableCycleFacts } from "./fixtures/cycle-review.mjs";

const amountGen = gen.oneOf(
  gen.int({ min: -999999999, max: 999999999 }).map(value => String(value)),
  gen.int({ min: -999999999, max: 999999999 }).map(value => `${value}.00`),
  gen.constant(null),
  gen.constant("abc"),
  gen.constant("0"),
);

function oracleMillions(value) {
  if (value == null) return "—";
  const number = Number(value) / 1e6;
  if (!Number.isFinite(number)) return "—";
  const rounded = new Intl.NumberFormat("id-ID", { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(Math.abs(number));
  return `${number < 0 && Number(rounded.replace(",", ".")) !== 0 ? "−" : number < 0 ? "−" : ""}${rounded}`;
}

propTest("compactMillions and signedMillions mirror the display oracle, never invent a value", property(amountGen, (value) => {
  if (value == null || !Number.isFinite(Number(value))) {
    expect(compactMillions(value)).toBe("—");
    expect(signedMillions(value)).toBe("—");
  } else {
    expect(compactMillions(value)).toBe(oracleMillions(String(value)));
    const compact = compactMillions(value);
    const expectedSigned = compact === "—" || compact.startsWith("−") || compact === "0,0" ? compact : `+${compact}`;
    expect(signedMillions(value)).toBe(expectedSigned);
    if (Number(value) === 0) expect(compact).toBe("0,0");
    if (Number(value) > 0 && Math.abs(Number(value)) >= 50000) expect(signedMillions(value).startsWith("+")).toBe(true);
  }
}));

propTest("compact amounts pin the original cases", property(gen.constant(0), () => {
  expect(compactMillions("12500000")).toBe("12,5");
  expect(compactMillions("-600000")).toBe("−0,6");
  expect(compactMillions(null)).toBe("—");
  expect(compactMillions("abc")).toBe("—");
  expect(signedMillions("4600000")).toBe("+4,6");
  expect(signedMillions("-700000")).toBe("−0,7");
  expect(signedMillions("0")).toBe("0,0");
  expect(signedMillions("40000")).toBe("0,0");
  expect(signedMillions(null)).toBe("—");
}));

const directionGen = gen.oneOf(
  gen.constant(null),
  gen.int({ min: -100000, max: 100000 }).map(value => String(value)),
  gen.int({ min: -1000, max: 1000 }).map(value => `${value}.00`),
  gen.constant("0.00"),
  gen.constant("abc"),
  gen.constant("-abc"),
);

function oracleMark(value) {
  if (value == null) return "";
  const text = String(value);
  if (text.startsWith("-")) return "▼";
  return /^0+(\.0+)?$/.test(text) ? "" : "▲";
}

propTest("direction is a neutral marker, text follows the signed money", property(directionGen, (value) => {
  expect(directionMark(value)).toBe(oracleMark(value));
  const text = directionText(value);
  if (value == null) expect(text).toBe("—");
  else expect(text.startsWith(directionMark(value))).toBe(true);
}));

propTest("direction pins the original cases", property(gen.constant(0), () => {
  expect(directionMark("-1")).toBe("▼");
  expect(directionMark("5")).toBe("▲");
  expect(directionMark("0")).toBe("");
  expect(directionMark("0.00")).toBe("");
  expect(directionMark(null)).toBe("");
}));

const historyRowGen = gen.record({
  start: gen.constantFrom("2026-07-26", "2026-08-26", "2026-09-26"),
  end: gen.option(gen.constantFrom("2026-08-26", "2026-09-26", "2026-10-26")),
  state: gen.constantFrom("CLOSED", "ACTIVE"),
  expense: gen.int({ min: 0, max: 20000000 }).map(value => String(value)),
  netCashflow: gen.int({ min: -10000000, max: 10000000 }).map(value => String(value)),
});

propTest("buildLedger passes expenses through, scales lengths to the peak, marks the running column", property(gen.array(historyRowGen, { maxLength: 5 }), gen.constantFrom("", "2026-08-26", "2026-09-26"), (history, selected) => {
  const { columns } = buildLedger(history, selected);
  expect(columns.length).toBe(history.length);
  const peak = Math.max(0, ...history.map(row => Number(row.expense)).filter(Number.isFinite));
  history.forEach((row, index) => {
    const column = columns[index];
    expect(column.expense).toBe(row.expense);
    expect(column.start).toBe(row.start);
    expect(column.selected).toBe(row.start === selected);
    expect(column.running).toBe(row.state === "ACTIVE");
    if (row.state === "ACTIVE") expect(column.until).toBe("berjalan");
    const expectedLength = peak > 0 ? Math.min(1, Math.max(0, Number(row.expense)) / peak) : 0;
    expect(Math.abs(column.expenseLength - expectedLength) < 1e-9).toBe(true);
  });
  expect(buildLedger([], "").columns.length).toBe(0);
}));

propTest("history columns pin the served expense and bar length case", property(gen.constant(0), () => {
  const history = [
    { start: "2026-07-26", end: "2026-08-26", state: "CLOSED", expense: "7200000", netCashflow: "5300000" },
    { start: "2026-08-26", end: "2026-09-26", state: "CLOSED", expense: "8600000", netCashflow: "3900000" },
    { start: "2026-09-26", end: null, state: "ACTIVE", expense: "2900000", netCashflow: "9600000" },
  ];
  const { columns } = buildLedger(history, "2026-08-26");
  expect(columns.length).toBe(3);
  expect(columns[1].expense).toBe("8600000");
  expect(columns[1].expenseLength).toBe(1);
  expect(Math.abs(columns[0].expenseLength - 7200000 / 8600000) < 1e-9).toBe(true);
  expect(columns[2].running).toBe(true);
  expect(columns[2].until).toBe("berjalan");
  expect(columns[1].selected).toBe(true);
}));

propTest("history columns carry stacked segments from the shared colour map, folding off-palette rows", property(gen.constant(0), () => {
  const facts = cycleFacts();
  const colors = new Map(facts.categoryRanking.rows.map((row, index) => [row.id || "uncategorized", `var(--chart-category-${index + 1})`]));
  const order = facts.categoryRanking.rows.map(row => row.id || "uncategorized");
  const { columns } = buildLedger(facts.history, facts.period.start, facts.categoryHistory, { colors, order });
  expect(columns.length).toBe(facts.history.length);
  const latest = columns.at(-1);
  expect(latest.segments.map(seg => seg.key)).toEqual(order);
  expect(latest.segments.map(seg => seg.color)).toEqual(order.map((_, index) => `var(--chart-category-${index + 1})`));
  const earlier = columns[0];
  expect(earlier.segments.at(-1).key).toBe("other");
  expect(earlier.segments.at(-1).color).toBe("var(--chart-category-other)");

  const partialColors = new Map([
    [order[0], "var(--chart-category-1)"],
    [order[1], "var(--chart-category-2)"],
    [order[2], "var(--chart-category-other)"],
  ]);
  const folded = buildLedger(facts.history, facts.period.start, facts.categoryHistory, { colors: partialColors, order }).columns.at(-1);
  expect(folded.segments.map(seg => seg.key)).toEqual([order[0], order[1], "other"]);
  expect(folded.segments.at(-1).color).toBe("var(--chart-category-other)");
  expect(folded.segments.at(-1).weight).toBe(Number(facts.categoryHistory.rows[2].amounts.at(-1)) + Number(facts.categoryHistory.other.amounts.at(-1)));
}));

const cycleGen = gen.array(gen.record({ start: gen.constantFrom("2026-07-26", "2026-08-26", "2026-09-26") }), { maxLength: 4 });

propTest("previous and next follow the served newest-first cycle list", property(cycleGen, gen.constantFrom("2026-07-26", "2026-08-26", "2026-09-26", "unknown", ""), (cycles, start) => {
  const result = adjacentCycles(cycles, start);
  const index = cycles.findIndex(item => item.start === start);
  if (index < 0) expect(result).toEqual({ older: "", newer: "" });
  else {
    expect(result.older).toBe(cycles[index + 1]?.start || "");
    expect(result.newer).toBe(index > 0 ? cycles[index - 1].start : "");
  }
  expect(adjacentCycles(undefined, "2026-09-26")).toEqual({ older: "", newer: "" });
}));

propTest("adjacentCycles pins the original cases", property(gen.constant(0), () => {
  const cycles = [{ start: "2026-09-26" }, { start: "2026-08-26" }, { start: "2026-07-26" }];
  expect(adjacentCycles(cycles, "2026-09-26")).toEqual({ older: "2026-08-26", newer: "" });
  expect(adjacentCycles(cycles, "2026-08-26")).toEqual({ older: "2026-07-26", newer: "2026-09-26" });
  expect(adjacentCycles(cycles, "2026-07-26")).toEqual({ older: "", newer: "2026-08-26" });
  expect(adjacentCycles(cycles, "unknown")).toEqual({ older: "", newer: "" });
  expect(adjacentCycles(undefined, "2026-09-26")).toEqual({ older: "", newer: "" });
}));

const nullableAmount = gen.oneOf(gen.constant(null), gen.int({ min: 0, max: 10000000 }).map(value => String(value)));

propTest("pace references are the served comparison totals with the right shapes", property(gen.constantFrom("ACTIVE", "CLOSED"), nullableAmount, nullableAmount, nullableAmount, (state, previous, median3, previousFullCycle) => {
  const refs = paceReferences({ period: { state }, comparison: { expense: { previous, median3, previousFullCycle } } });
  if (state === "ACTIVE") {
    const expected = [
      ...(previous != null ? [["previous-same-day", "marker", previous]] : []),
      ...(median3 != null ? [["median-same-day", "marker", median3]] : []),
      ...(previousFullCycle != null ? [["previous-full", "line", previousFullCycle]] : []),
    ];
    expect(refs.map(item => [item.key, item.shape, item.value])).toEqual(expected);
  } else {
    const full = previousFullCycle ?? previous;
    const expected = [
      ...(full != null ? [["previous-full", "line", full]] : []),
      ...(median3 != null ? [["median", "line", median3]] : []),
    ];
    expect(refs.map(item => [item.key, item.shape, item.value])).toEqual(expected);
  }
}));

propTest("pace references pin the original cases", property(gen.constant(0), () => {
  const active = paceReferences({ period: { state: "ACTIVE" }, comparison: { expense: { previous: "1700000", median3: "1900000", previousFullCycle: "8600000" } } });
  expect(active.map(item => [item.key, item.shape])).toEqual([["previous-same-day", "marker"], ["median-same-day", "marker"], ["previous-full", "line"]]);
  const closed = paceReferences({ period: { state: "CLOSED" }, comparison: { expense: { previous: "7200000", previousFullCycle: "7200000", median3: "7900000" } } });
  expect(closed.map(item => [item.key, item.shape, item.value])).toEqual([["previous-full", "line", "7200000"], ["median", "line", "7900000"]]);
  expect(paceReferences({ period: { state: "CLOSED" }, comparison: { expense: { previous: null, previousFullCycle: null, median3: null } } })).toEqual([]);
  expect(paceReferences({ period: { state: "CLOSED" }, comparison: {} })).toEqual([]);
}));

const dailyGen = gen.array(gen.record({
  period: gen.constantFrom("2026-09-29", "2026-09-30", "2026-10-01"),
  cumulativeExpense: gen.option(gen.int({ min: 0, max: 1000000 }).map(value => String(value)), { nil: undefined }),
}), { maxLength: 4 });

propTest("the pace series uses the served running total and needs every row served", property(dailyGen, (daily) => {
  const expectedHas = daily.length > 0 && daily.every(row => row.cumulativeExpense != null && Number.isFinite(Number(row.cumulativeExpense)));
  expect(hasPace(daily)).toBe(expectedHas);
  const mapped = mapPace(daily);
  daily.forEach((row, index) => {
    expect(mapped[index].day).toBe(index + 1);
    expect(mapped[index].runningTotal).toBe(row.cumulativeExpense == null ? NaN : Number(row.cumulativeExpense));
    expect(mapped[index].exact).toBe(row.cumulativeExpense);
  });
  expect(hasPace([])).toBe(false);
}));

propTest("the pace series pins the original cases", property(gen.constant(0), () => {
  const daily = [{ period: "2026-09-29", cumulativeExpense: "100" }, { period: "2026-09-30", cumulativeExpense: "250" }, { period: "2026-10-01", cumulativeExpense: "400" }];
  expect(hasPace(daily)).toBe(true);
  expect(hasPace([{ period: "2026-09-29" }])).toBe(false);
  expect(hasPace([])).toBe(false);
  expect(mapPace(daily).map(item => [item.day, item.runningTotal, item.exact])).toEqual([[1, 100, "100"], [2, 250, "250"], [3, 400, "400"]]);
}));

propTest("the reviewed cycle survives a Calendar visit", property(gen.constantFrom("2026-08-26", "2026-07-26", ""), (cycle) => {
  const selection = readReviewSelection(`view=cycle&cycle=${cycle}&category=cat-1&review=drivers`);
  expect(selection.cycle).toBe(cycle);
  if (cycle) {
    expect(selectionHref({ ...selection, view: "calendar" })).toBe(`/analytics?view=calendar&range=6&cycle=${cycle}`);
    expect(readReviewSelection(`view=calendar&range=6&cycle=${cycle}`).cycle).toBe(cycle);
    expect(selectionHref({ ...readReviewSelection(`view=calendar&range=6&cycle=${cycle}`), view: "cycle" })).toBe(`/analytics?view=cycle&cycle=${cycle}`);
  }
  expect(selectionHref({ view: "calendar", range: "3", from: "", to: "" })).toBe("/analytics?view=calendar&range=3");
}));

propTest("synthetic facts mirror the served contract the ledger and pace chart read", property(gen.constant(0), () => {
  for (const facts of [cycleFacts(), cycleFacts("2026-08-26"), cycleFacts("2026-09-25"), stableCycleFacts()]) {
    expect(hasPace(facts.daily)).toBe(true);
    expect(facts.daily.at(-1).cumulativeExpense).toBe(String(facts.daily.reduce((sum, row) => sum + BigInt(row.expense), 0n)));
    expect(facts.history.length >= 5).toBe(true);
    expect(facts.history[0].expenseDelta).toBeNull();
    expect(facts.pace.previousFullCycle.length > 0 && facts.pace.median3.length === facts.daily.length).toBe(true);
    expect(facts.categoryHistory.cycleStarts).toEqual(facts.history.map(item => item.start));
    facts.history.forEach((item, index) => {
      const listed = facts.categoryHistory.rows.reduce((sum, row) => sum + BigInt(row.amounts[index]), 0n);
      expect(String(listed + BigInt(facts.categoryHistory.other.amounts[index]))).toBe(item.expense);
    });
    expect(facts.history.at(-1).start).toBe(facts.period.start);
  }
}));

const seriesGen = gen.oneOf(
  gen.constant(undefined),
  gen.constant(null),
  gen.constant([]),
  gen.array(gen.option(gen.int({ min: 0, max: 100 }).map(value => String(value))), { maxLength: 4 }),
);

propTest("served pace curves are used whole or not at all", property(seriesGen, seriesGen, (previousFullCycle, median3) => {
  const usable = series => Array.isArray(series) && series.length > 0 && series.every(value => value != null && Number.isFinite(Number(value)));
  const curves = paceCurves({ previousFullCycle, median3 });
  expect(curves.previous).toBe(usable(previousFullCycle) ? previousFullCycle : null);
  expect(curves.median).toBe(usable(median3) ? median3 : null);
}));

propTest("the pace series shares one day axis across served curves", property(gen.int({ min: 1, max: 4 }), gen.int({ min: 0, max: 5 }), gen.int({ min: 0, max: 4 }), (itemCount, previousLength, medianLength) => {
  const items = Array.from({ length: itemCount }, (_, index) => ({ period: `2026-09-0${index + 1}`, cumulativeExpense: String((index + 1) * 100) }));
  const previousFullCycle = Array.from({ length: previousLength }, (_, index) => String((index + 1) * 10));
  const median3 = Array.from({ length: medianLength }, (_, index) => String((index + 1) * 5));
  const data = mapPace(items, { previousFullCycle, median3 });
  const { previous, median } = paceCurves({ previousFullCycle, median3 });
  expect(data.length).toBe(Math.max(items.length, previous?.length ?? 0, median?.length ?? 0));
  data.forEach((point, index) => {
    expect(point.day).toBe(index + 1);
    expect(point.previousTotal).toBe(previous?.[index] == null ? null : Number(previous[index]));
    expect(point.medianTotal).toBe(median?.[index] == null ? null : Number(median[index]));
    if (index < items.length) {
      expect(point.runningTotal).toBe(Number(items[index].cumulativeExpense));
      expect(point.exact).toBe(items[index].cumulativeExpense);
    } else {
      expect(point.runningTotal).toBeNull();
      expect(point.period).toBeUndefined();
    }
  });
}));

propTest("served pace curves pin the original cases", property(gen.constant(0), () => {
  expect(paceCurves(undefined)).toEqual({ previous: null, median: null });
  expect(paceCurves({ previousFullCycle: ["1", "2"], median3: null })).toEqual({ previous: ["1", "2"], median: null });
  expect(paceCurves({ previousFullCycle: ["1", null] }).previous).toBeNull();
  expect(paceCurves({ previousFullCycle: [] }).previous).toBeNull();
  const items = [{ period: "2026-09-01", cumulativeExpense: "100" }, { period: "2026-09-02", cumulativeExpense: "250" }];
  const data = mapPace(items, { previousFullCycle: ["10", "20", "30", "40"], median3: ["5", "15"] });
  expect(data.length).toBe(4);
  expect(data.map(point => [point.day, point.runningTotal, point.previousTotal, point.medianTotal])).toEqual([[1, 100, 10, 5], [2, 250, 20, 15], [3, null, 30, null], [4, null, 40, null]]);
  expect(data[2].period).toBeUndefined();
  expect(mapPace(items).map(point => [point.previousTotal, point.medianTotal])).toEqual([[null, null], [null, null]]);
  expect(mapPace(items, { previousFullCycle: ["10", "20", "30"] })[1].exact).toBe("250");
}));

propTest("pace x ticks stay at three or four labels on any cycle length", property(gen.int({ min: 1, max: 366 }), (length) => {
  const ticks = paceTicks(length);
  if (length >= 6) expect(ticks.length >= 3 && ticks.length <= 5).toBe(true);
  expect(ticks[0]).toBe(1);
  expect(ticks.every(day => day <= length)).toBe(true);
  const stride = Math.max(1, Math.ceil(length / 4));
  const expected = [];
  for (let day = 1; day <= length; day += stride) expected.push(day);
  expect(ticks).toEqual(expected);
}));

propTest("pace ticks pin the original cases", property(gen.constant(0), () => {
  for (const length of [6, 28, 30, 31, 45]) {
    const ticks = paceTicks(length);
    expect(ticks.length >= 3 && ticks.length <= 5).toBe(true);
    expect(ticks[0]).toBe(1);
    expect(ticks.every(day => day <= length)).toBe(true);
  }
  expect(paceTicks(9, 4)).toEqual([1, 5, 9]);
}));

function oracleAxis(maxValue) {
  const number = Number(maxValue);
  if (!Number.isFinite(number) || number <= 0) return { domain: [0, 1], ticks: [0, 1] };
  const raw = number / 4;
  const magnitude = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map(multiplier => multiplier * magnitude).find(candidate => raw <= candidate) ?? 10 * magnitude;
  return { domain: [0, step * 4], ticks: [0, step, step * 2, step * 3, step * 4] };
}

propTest("a reference level that extends the axis gets round ticks, not raw served values", property(gen.int({ min: 0, max: 100000000 }), (maxValue) => {
  const axis = paceAxis(maxValue);
  expect(axis).toEqual(oracleAxis(maxValue));
  expect(axis.domain[0]).toBe(0);
  expect(axis.domain[1] >= maxValue || maxValue === 0).toBe(true);
  expect(axis.ticks.length).toBe(maxValue > 0 ? 5 : 2);
  if (maxValue > 0) {
    const step = axis.ticks[1];
    expect(axis.ticks.every(tick => tick % step === 0)).toBe(true);
  }
}));

propTest("the pace axis pins the original cases", property(gen.constant(0), () => {
  const axis = paceAxis(4300000);
  expect(axis.domain).toEqual([0, 8000000]);
  expect(axis.ticks).toEqual([0, 2000000, 4000000, 6000000, 8000000]);
  expect(paceAxis(0).domain).toEqual([0, 1]);
  expect(paceAxis(null).domain).toEqual([0, 1]);
  const small = paceAxis(700000);
  expect(small.domain[1]).toBe(800000);
  expect(small.ticks.length).toBe(5);
}));

propTest("the pace marker label names the day for active and closed cycles", property(gen.constantFrom("ACTIVE", "CLOSED", "OTHER"), gen.int({ min: 1, max: 31 }), (state, day) => {
  const expected = `${state === "CLOSED" ? "Data terakhir" : "Hari ini"} · hari ke-${day}`;
  expect(paceMarkerNote({ state }, { day })).toBe(expected);
}));

propTest("the pace marker label pins the original cases", property(gen.constant(0), () => {
  for (const day of [1, 15, 28, 30, 31]) expect(paceMarkerNote({ state: "ACTIVE" }, { day })).toBe(`Hari ini · hari ke-${day}`);
  expect(paceMarkerNote({ state: "CLOSED" }, { day: 31 })).toBe("Data terakhir · hari ke-31");
}));

function oracleTickFormatter(maxValue) {
  const max = Number(maxValue);
  const step = Number.isFinite(max) && max > 0 ? max / 5 : 0;
  const decimals = step > 0 ? Math.max(1, Math.ceil(-Math.log10(step / 1e6))) : 1;
  const format = new Intl.NumberFormat("id-ID", { minimumFractionDigits: decimals, maximumFractionDigits: decimals });
  return value => {
    const number = Number(value) / 1e6;
    if (!Number.isFinite(number)) return "—";
    return `${number < 0 ? "−" : ""}${format.format(Math.abs(number))}`;
  };
}

const tickMaxGen = gen.oneOf(
  gen.constant(0),
  gen.int({ min: 1, max: 100000000 }),
);

propTest("Rp-juta tick labels stay distinct when the tick step is small", property(tickMaxGen, gen.int({ min: 0, max: 5 }), (maxValue, slices) => {
  const formatter = millionTickFormatter(maxValue);
  const oracle = oracleTickFormatter(maxValue);
  const values = [0, maxValue / 4, maxValue / 2, (3 * maxValue) / 4, maxValue];
  values.forEach((value, index) => {
    if (index <= slices) expect(formatter(value)).toBe(oracle(value));
  });
  expect(formatter(0)).toBe(oracle(0));
  expect(formatter("abc")).toBe("—");
}));

propTest("Rp-juta tick labels pin the original cases", property(gen.constant(0), () => {
  const small = millionTickFormatter(100000);
  expect([0, 25000, 50000, 75000, 100000].map(small)).toEqual(["0,00", "0,03", "0,05", "0,08", "0,10"]);
  const large = millionTickFormatter(4000000);
  expect([0, 1000000, 2000000, 3000000, 4000000].map(large)).toEqual(["0,0", "1,0", "2,0", "3,0", "4,0"]);
  const tiny = millionTickFormatter(20000);
  expect([0, 5000, 10000, 15000, 20000].map(tiny)).toEqual(["0,000", "0,005", "0,010", "0,015", "0,020"]);
  expect(millionTickFormatter(0)(0)).toBe("0,0");
}));

propTest("the pace axis covers a comparison curve that ends far above the running cycle", property(gen.int({ min: 2, max: 30 }), gen.int({ min: 100000, max: 3000000 }), (days, perDay) => {
  const items = Array.from({ length: 2 }, (_, index) => ({ period: `2026-09-0${index + 1}`, cumulativeExpense: String((index + 1) * 100000) }));
  const previousFullCycle = Array.from({ length: days }, (_, index) => String((index + 1) * perDay));
  const data = mapPace(items, { previousFullCycle, median3: null });
  const ceiling = paceCeiling({ data, last: data.at(-1).exact });
  expect(ceiling).toBe(days * perDay);
  const axis = paceAxis(ceiling);
  expect(axis.domain[1] >= ceiling).toBe(true);
  expect(axis.ticks.every(tick => tick % axis.ticks[1] === 0)).toBe(true);
}));

propTest("the pace ceiling and axis pin the original far-curve case", property(gen.constant(0), () => {
  const items = [
    { period: "2026-09-01", cumulativeExpense: "120000" },
    { period: "2026-09-02", cumulativeExpense: "200000" },
  ];
  const pace = { previousFullCycle: Array.from({ length: 30 }, (_, index) => String((index + 1) * 1000000)), median3: null };
  const data = mapPace(items, pace);
  const ceiling = paceCeiling({ data, last: data.at(-1).exact });
  expect(ceiling).toBe(30000000);
  const axis = paceAxis(ceiling);
  expect(axis.domain[1] >= 30000000).toBe(true);
  expect(axis.ticks).toEqual([0, 10000000, 20000000, 30000000, 40000000]);
  expect(axis.ticks.every(tick => tick % 10000000 === 0)).toBe(true);
}));

const ramp = (count, end) => Array.from({ length: count }, (_, index) => ({ period: `2026-10-${String(index + 1).padStart(2, "0")}`, cumulativeExpense: String(Math.round((index + 1) * end / count)) }));
const series = (count, end) => Array.from({ length: count }, (_, index) => String(Math.round((index + 1) * end / count)));

propTest("pace end labels emit one label per series end and offset close endpoints", property(gen.constant(0), () => {
  const items = ramp(30, 10100000);
  const previousFullCycle = Array.from({ length: 31 }, (_, index) => (index >= 29 ? "11000000" : String(Math.round((index + 1) * 11000000 / 30))));
  const pace = { previousFullCycle, median3: null };
  const data = mapPace(items, pace);
  const curves = paceCurves(pace);
  const last = data[items.length - 1];
  const references = paceReferences({ period: { state: "ACTIVE" }, comparison: { expense: { previous: "11000000", previousFullCycle: "11000000", median3: null } } });
  const axis = paceAxis(paceCeiling({ data, last: last.exact }));
  const labels = paceEndLabels({ data, last, curves, references, axis, plotHeight: 126, minGapPx: 17 });
  expect(labels.map(item => [item.key, item.text])).toEqual([["current", "10,1"], ["previous", "11,0"]]);
  const pos = item => (1 - item.value / axis.domain[1]) * 126 + item.dy;
  expect(Math.abs(pos(labels[0]) - pos(labels[1])) >= 16).toBe(true);

  const sameEnd = paceEndLabels({
    data: mapPace(items, { previousFullCycle: items.map(() => "11000000"), median3: items.map(() => "10500000") }),
    last,
    curves: { previous: items.map(() => "11000000"), median: items.map(() => "10500000") },
    references: [],
    axis,
    plotHeight: 126,
    minGapPx: 17,
  });
  expect(sameEnd.length).toBe(3);
  const ys = sameEnd.map(pos).sort((a, b) => a - b);
  expect(ys[1] - ys[0] >= 16 && ys[2] - ys[1] >= 16).toBe(true);
}));

propTest("pace end labels separate close values, stay inside the plot, keep far values unshifted", property(gen.constant(0), () => {
  const items = ramp(28, 11000000);
  const previousFullCycle = series(30, 10100000);
  const data = mapPace(items, { previousFullCycle, median3: null });
  const curves = paceCurves({ previousFullCycle, median3: null });
  const last = data[items.length - 1];
  const axis = paceAxis(paceCeiling({ data, last: last.exact }));
  const plotHeight = 120;
  const close = paceEndLabels({ data, last, curves, references: [], axis, plotHeight });
  expect(close.map(item => [item.key, item.text, item.fill])).toEqual([["current", "11,0", "var(--ink)"], ["previous", "10,1", "var(--chart-axis)"]]);
  const yOf = item => (1 - item.value / axis.domain[1]) * plotHeight + item.dy;
  expect(close[0].dy < 0 && close[1].dy > 0).toBe(true);
  expect(yOf(close[1]) - yOf(close[0]) >= 20).toBe(true);
  for (const item of close) expect(yOf(item) >= 0 && yOf(item) <= plotHeight).toBe(true);

  const farPrevious = series(30, 3000000);
  const farData = mapPace(items, { previousFullCycle: farPrevious, median3: null });
  const far = paceEndLabels({
    data: farData,
    last: farData[items.length - 1],
    curves: paceCurves({ previousFullCycle: farPrevious, median3: null }),
    references: [],
    axis,
    plotHeight,
  });
  expect(far.map(item => item.dy)).toEqual([0, 0]);

  const fixedAxis = { domain: [0, 20000000], ticks: [0, 5000000, 10000000, 15000000, 20000000] };
  const nearTopItems = items.map((row, index) => (index === items.length - 1 ? { ...row, cumulativeExpense: "19900000" } : row));
  const topData = mapPace(nearTopItems, { previousFullCycle: Array.from({ length: 30 }, () => "19600000"), median3: null });
  const topLabels = paceEndLabels({
    data: topData,
    last: topData[nearTopItems.length - 1],
    curves: paceCurves({ previousFullCycle: Array.from({ length: 30 }, () => "19600000"), median3: null }),
    references: [],
    axis: fixedAxis,
    plotHeight: 100,
  });
  for (const item of topLabels) {
    const y = (1 - item.value / 20000000) * 100 + item.dy;
    expect(y >= 0 && y <= 100).toBe(true);
  }
  expect(((1 - topLabels[1].value / 20000000) * 100 + topLabels[1].dy) - ((1 - topLabels[0].value / 20000000) * 100 + topLabels[0].dy) >= 20).toBe(true);

  const nearBottomItems = items.map((row, index) => (index === items.length - 1 ? { ...row, cumulativeExpense: "100000" } : row));
  const bottomData = mapPace(nearBottomItems, { previousFullCycle: Array.from({ length: 30 }, () => "200000"), median3: null });
  const bottomLabels = paceEndLabels({
    data: bottomData,
    last: bottomData[nearBottomItems.length - 1],
    curves: paceCurves({ previousFullCycle: Array.from({ length: 30 }, () => "200000"), median3: null }),
    references: [],
    axis: fixedAxis,
    plotHeight: 100,
  });
  for (const item of bottomLabels) {
    const y = (1 - item.value / 20000000) * 100 + item.dy;
    expect(y >= 0 && y <= 100).toBe(true);
  }
}));

propTest("pace end labels keep generated close endpoints separated and inside the plot", property(gen.int({ min: 1000000, max: 20000000 }), gen.int({ min: 0, max: 900000 }), (currentEnd, gap) => {
  const items = ramp(28, currentEnd);
  const previousEnd = currentEnd - gap;
  const previousFullCycle = series(30, previousEnd);
  const data = mapPace(items, { previousFullCycle, median3: null });
  const currentLast = data[items.length - 1];
  const axis = paceAxis(paceCeiling({ data, last: currentLast.exact }));
  const plotHeight = 120;
  const labels = paceEndLabels({ data, last: currentLast, curves: paceCurves({ previousFullCycle, median3: null }), references: [], axis, plotHeight });
  expect(labels.map(item => item.key)).toEqual(["current", "previous"]);
  expect(labels[0].value).toBe(currentEnd);
  expect(labels[1].value).toBe(previousEnd);
  const yOf = item => (1 - item.value / axis.domain[1]) * plotHeight + item.dy;
  for (const item of labels) expect(yOf(item) >= 0 && yOf(item) <= plotHeight).toBe(true);
  if (gap * plotHeight / axis.domain[1] < 21) expect(Math.abs(yOf(labels[0]) - yOf(labels[1])) >= 19.5).toBe(true);
  else {
    expect(Math.abs(Math.abs(yOf(labels[0]) - yOf(labels[1])) - gap * plotHeight / axis.domain[1]) < 1.5).toBe(true);
    expect(Math.abs(labels[0].dy - labels[1].dy)).toBe(0);
  }
}));

propTest("buildLedger supports SAME_DAY totals and passes served per-day fields in FULL mode", property(gen.constant(0), () => {
  const facts = cycleFacts();
  const sameDay = buildLedger(facts.history, facts.period.start, facts.categoryHistory, null, "SAME_DAY");
  expect(sameDay.mode).toBe("SAME_DAY");
  expect(sameDay.columns.map(col => col.expense)).toEqual(facts.categoryHistory.sameDay.totals);
  expect(sameDay.columns[0].elapsedDays).toBe(6);
  const full = buildLedger(facts.history, facts.period.start, facts.categoryHistory, null, "FULL");
  expect(full.mode).toBe("FULL");
  expect(full.columns[0].days).toBe(facts.history[0].days);
  expect(full.columns[0].averageDailyExpenseRounded).toBe(facts.history[0].averageDailyExpenseRounded);
}));

const matrixRowGen = gen.record({
  id: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  name: gen.string({ minLength: 1, maxLength: 8, charset: "ascii_printable" }),
  amounts: gen.array(gen.int({ min: 0, max: 1000000 }).map(value => String(value)), { maxLength: 4 }),
});

propTest("buildMatrix aligns rows, tints to the row peak and appends the other row", property(gen.array(matrixRowGen, { maxLength: 3 }), gen.int({ min: 1, max: 3 }), (rows, width) => {
  const aligned = rows.map(row => ({ ...row, amounts: Array.from({ length: width }, (_, index) => row.amounts[index] ?? "0") }));
  const otherAmounts = Array.from({ length: width }, () => "100");
  const history = Array.from({ length: width }, (_, index) => ({ start: `2026-0${index + 1}-01` }));
  const categoryHistory = { cycleStarts: history.map(item => item.start), rows: aligned, other: { amounts: otherAmounts } };
  const matrix = buildMatrix(categoryHistory, history, aligned[0]?.id || "", aligned.map(row => row.id || "uncategorized"));
  if (!aligned.length) {
    expect(matrix).toEqual([]);
    return;
  }
  expect(matrix.length).toBe(aligned.length + 1);
  expect(matrix.at(-1)).toMatchObject({ key: "other", id: "", name: "Kategori lain", other: true, selected: false, selectable: false });
  aligned.forEach((row, index) => {
    const peak = Math.max(0, ...row.amounts.map(Number));
    const out = matrix[index];
    expect(out.key).toBe(row.id || "uncategorized");
    expect(out.selected).toBe((row.id || "uncategorized") === (aligned[0]?.id || ""));
    expect(out.tints).toEqual(row.amounts.map(value => (peak > 0 ? Math.max(0, Number(value)) / peak : 0)));
  });
  const misaligned = buildMatrix({ ...categoryHistory, cycleStarts: ["x"] }, history);
  expect(misaligned).toEqual([]);
}));

propTest("mapPace extends the x-domain using served provisionalDays on active cycles", property(gen.int({ min: 0, max: 40 }), gen.constantFrom("ACTIVE", "CLOSED"), (days, state) => {
  const period = { state, start: "2026-09-05", end: state === "CLOSED" ? "2026-10-05" : null, provisionalDays: days };
  const expected = state === "ACTIVE" && Number.isInteger(days) && days > 0 ? days : 0;
  expect(provisionalDays(period)).toBe(expected);
  const items = [{ period: "2026-09-05", cumulativeExpense: "100" }, { period: "2026-09-06", cumulativeExpense: "250" }];
  const extended = mapPace(items, null, period);
  expect(extended.length).toBe(Math.max(2, expected));
  if (extended.length > 1) expect(extended[1].runningTotal).toBe(250);
  if (extended.length > 2) expect(extended[2].runningTotal).toBeNull();
}));

propTest("provisionalDays pins the original cases", property(gen.constant(0), () => {
  expect(provisionalDays({ state: "ACTIVE", start: "2026-09-05", end: null, provisionalDays: 32 })).toBe(32);
  expect(provisionalDays({ state: "ACTIVE", start: "2026-09-05", end: null })).toBe(0);
  expect(provisionalDays({ state: "CLOSED", start: "2026-09-05", end: "2026-10-05", provisionalDays: 32 })).toBe(0);
  const items = [{ period: "2026-09-05", cumulativeExpense: "100" }, { period: "2026-09-06", cumulativeExpense: "250" }];
  const extended = mapPace(items, null, { state: "ACTIVE", start: "2026-09-05", end: null, provisionalDays: 32 });
  expect(extended.length).toBe(32);
  expect(extended[1].runningTotal).toBe(250);
  expect(extended[2].runningTotal).toBeNull();
}));
