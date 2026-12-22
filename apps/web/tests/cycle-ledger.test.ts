import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { adjacentCycles, buildLedger, directionMark, hasPace, mapPace, millionTickFormatter, paceAxis, paceCeiling, paceCurves, paceEndLabels, paceMarkerNote, paceReferences, paceTicks, provisionalDays, compactMillions, signedMillions } from "../app/lib/cycleLedger.js";
import { readReviewSelection, selectionHref } from "../app/lib/cycleReview.js";
import { cycleFacts, stableCycleFacts } from "./fixtures/cycle-review.mjs";

const amountGen = gen.oneOf(
  gen.int({ min: -999999999, max: 999999999 }).map(value => String(value)),
  gen.int({ min: -999999999, max: 999999999 }).map(value => `${value}.00`),
  gen.constant(null),
  gen.constant("abc"),
  gen.constant("0"),
);

propTest("compactMillions never invents a value and keeps one decimal; signedMillions prefixes positives", property(amountGen, (value) => {
  if (value == null || !Number.isFinite(Number(value))) {
    expect(compactMillions(value)).toBe("—");
    expect(signedMillions(value)).toBe("—");
  } else {
    const compact = compactMillions(value);
    expect(/^[−+]?\d{1,3}(\.\d{3})*,\d$/.test(compact)).toBe(true);
    expect(Number(String(value)) < 0 ? compact.startsWith("−") : !compact.startsWith("−")).toBe(true);
    const expectedSigned = compact === "—" || compact.startsWith("−") || compact === "0,0" ? compact : `+${compact}`;
    expect(signedMillions(value)).toBe(expectedSigned);
    if (Number(value) === 0) expect(compact).toBe("0,0");
    if (Number(value) > 0 && Math.abs(Number(value)) >= 50000) expect(signedMillions(value).startsWith("+")).toBe(true);
    const parsed = Number(compact.replace("−", "-").replace("+", "").replace(/\./g, "").replace(",", "."));
    expect(Math.abs(parsed * 1e6 - Number(value)) <= 50000).toBe(true);
  }
}));


propTest("history rows label their measured range and keep elapsed-day values separate from full cycles", property(gen.constantFrom("ACTIVE", "CLOSED"), gen.constantFrom("FULL", "SAME_DAY"), (state, mode) => {
  const facts = state === "ACTIVE" ? cycleFacts() : cycleFacts("2026-08-26");
  const ledger = buildLedger(facts.history, facts.period.start, facts.categoryHistory, null, mode);
  const active = ledger.columns.find(column => column.running);
  if (state === "ACTIVE") {
    expect(active.startLabel).toBe("1 Sep 2026");
    expect(active.rangeLabel).toBe("1 Sep 2026 – 6 Sep 2026");
    expect(active.shortRangeLabel).toBe("1–6 Sep");
    expect(active.until).toBe("berjalan");
  } else {
    expect(ledger.columns.every(column => !column.running)).toBe(true);
    expect(ledger.columns.at(-1).rangeLabel).toBe("26 Agu 2026 – 31 Agu 2026");
  }
  if (mode === "SAME_DAY" && state === "ACTIVE") {
    expect(ledger.mode).toBe("SAME_DAY");
    expect(ledger.columns.every(column => column.elapsedDays != null)).toBe(true);
    expect(ledger.columns.map(column => column.expense)).toEqual(facts.categoryHistory.sameDay.totals);
  } else if (mode === "SAME_DAY") {
    expect(ledger.mode).toBe("FULL");
    expect(ledger.columns.every(column => column.elapsedDays == null)).toBe(true);
  } else {
    expect(ledger.columns.every(column => column.elapsedDays == null)).toBe(true);
  }
})
  .example(["ACTIVE", "SAME_DAY"])
  .example(["CLOSED", "FULL"]));

const directionGen = gen.oneOf(
  gen.constant(null),
  gen.int({ min: -100000, max: 100000 }).map(value => String(value)),
  gen.int({ min: -1000, max: 1000 }).map(value => `${value}.00`),
  gen.constant("0.00"),
  gen.constant("abc"),
  gen.constant("-abc"),
);

propTest("direction is a neutral marker following signed money", property(directionGen, (value) => {
  const mark = directionMark(value);
  if (value == null) expect(mark).toBe("");
  else if (/^[-+]?0+(\.0+)?$/.test(String(value).trim())) expect(mark).toBe("");
  else if (String(value).startsWith("-")) expect(mark).toBe("▼");
  else expect(mark).toBe("▲");
}));


const historyRowGen = gen.record({
  start: gen.constantFrom("2026-07-26", "2026-08-26", "2026-09-26"),
  end: gen.option(gen.constantFrom("2026-08-26", "2026-09-26", "2026-10-26")),
  state: gen.constantFrom("CLOSED", "ACTIVE"),
  expense: gen.int({ min: 0, max: 20000000 }).map(value => String(value)),
  netCashflow: gen.int({ min: -10000000, max: 10000000 }).map(value => String(value)),
});

propTest("buildLedger passes expenses through, scales lengths to the peak, marks the running column", property(gen.array(historyRowGen, { maxLength: 5 }), gen.constantFrom("", "2026-08-26", "2026-09-26"), gen.constantFrom("SAME_DAY", "FULL"), (history, selected, mode) => {
  const facts = cycleFacts();
  const matrix = mode === "SAME_DAY"
    ? { ...facts.categoryHistory, sameDay: { ...facts.categoryHistory.sameDay, totals: facts.history.map((row, index) => String((index + 1) * 1000)) } }
    : facts.categoryHistory;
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
  const served = buildLedger(facts.history, facts.period.start, matrix, null, mode);
  expect(served.mode).toBe(mode);
  if (mode === "SAME_DAY") {
    expect(served.columns.map(col => col.expense)).toEqual(matrix.sameDay.totals);
    expect(served.columns[0].elapsedDays).toBe(6);
  } else {
    expect(served.columns[0].days).toBe(facts.history[0].days);
    expect(served.columns[0].averageDailyExpenseRounded).toBe(facts.history[0].averageDailyExpenseRounded);
  }
})
  .example([[{ start: "2026-08-26", state: "CLOSED", expense: "1000", netCashflow: "0" }], "", "FULL"]));


propTest("history columns carry stacked segments from the shared colour map, folding off-palette rows", property(gen.int({ min: 0, max: 6 }), gen.bool(), (covered, partial) => {
  const facts = cycleFacts();
  const order = facts.categoryRanking.rows.map(row => row.id || "uncategorized");
  const paletteSize = partial ? Math.min(covered, order.length - 1) : Math.min(covered, order.length);
  const colors = new Map(order.slice(0, paletteSize).map((key, index) => [key, `var(--chart-category-${index + 1})`]));
  const { columns } = buildLedger(facts.history, facts.period.start, facts.categoryHistory, { colors, order });
  expect(columns.length).toBe(facts.history.length);
  const latest = columns.at(-1);
  expect(latest.segments.length).toBeGreaterThan(0);
  expect(new Set(latest.segments.map(seg => seg.key)).size).toBe(latest.segments.length);
  for (const segment of latest.segments) {
    expect(segment.key === "other" || order.includes(segment.key)).toBe(true);
    expect(segment.color).toBe(segment.key === "other" ? "var(--chart-category-other)" : colors.get(segment.key));
    expect(segment.weight).toBeGreaterThanOrEqual(0);
  }
  if (colors.size < order.length) expect(latest.segments.at(-1).key).toBe("other");
  const earlier = columns[0];
  expect(earlier.segments.at(-1).key === "other" || earlier.segments.at(-1).key === order[0] || colors.size === order.length).toBe(true);
})
  .example([2, false])
  .example([3, true]));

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

propTest("synthetic facts mirror the served contract the ledger and pace chart read", property(gen.constantFrom("active", "closed", "monthEnd", "stable"), (kind) => {
  const facts = kind === "active" ? cycleFacts() : kind === "closed" ? cycleFacts("2026-08-26") : kind === "monthEnd" ? cycleFacts("2026-09-25") : stableCycleFacts();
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
})
  .example(["active"])
  .example(["closed"]));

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


propTest("pace x ticks stay at three or four labels on any cycle length", property(gen.int({ min: 1, max: 366 }), gen.int({ min: 1, max: 40 }), (length, step) => {
  const ticks = paceTicks(length);
  expect(ticks[0], "starts-on-day-one").toBe(1);
  if (length >= 5) expect(ticks.length >= 3, "four-day-cycles-still-get-three-labels").toBe(true);
  expect(ticks.length <= 5, "never-more-than-five-labels").toBe(true);  expect(ticks.every(day => day <= length), "never-past-the-axis").toBe(true);
  expect(ticks.every((day, index) => index === 0 || day > ticks[index - 1]), "strictly-increasing").toBe(true);
  const spacing = ticks.length > 1 ? ticks[1] - ticks[0] : 0;
  expect(ticks.every((day, index) => index === 0 || day - ticks[index - 1] === spacing), "evenly-spaced").toBe(true);
  if (spacing > 0) {
    expect(spacing * 4 >= length, "labels-span-the-axis").toBe(true);
    expect((spacing - 1) * 4 < length, "spacing-is-the-minimal-one-that-fits").toBe(true);
  }
  expect(ticks.at(-1) + Math.max(spacing, 1) > length, "no-room-for-another-label").toBe(true);
  const stepped = paceTicks(length, step);
  expect(stepped[0], "stepped-starts-on-day-one").toBe(1);
  expect(stepped.every((day, index) => index === 0 || day - stepped[index - 1] === step), "explicit-step-is-honoured").toBe(true);
  expect(stepped.at(-1) + step > length, "stepped-labels-never-pass-the-axis").toBe(true);
}));


propTest("a reference level that extends the axis gets round ticks, not raw served values", property(gen.int({ min: 0, max: 100000000 }), (maxValue) => {
  const axis = paceAxis(maxValue);
  expect(axis.domain[0]).toBe(0);
  expect(axis.domain[1] >= maxValue || maxValue === 0).toBe(true);
  expect(axis.ticks.length).toBe(maxValue > 0 ? 5 : 2);
  expect(axis.ticks[axis.ticks.length - 1]).toBe(axis.domain[1]);
  expect(axis.ticks[0]).toBe(0);
  const monotone = axis.ticks.every((tick, index) => index === 0 || tick > axis.ticks[index - 1]);
  expect(monotone).toBe(true);
  if (maxValue > 0) {
    const step = axis.ticks[1];
    expect(step > 0).toBe(true);
    expect(axis.ticks.every(tick => tick % step === 0)).toBe(true);
    expect(axis.ticks).toEqual([0, step, step * 2, step * 3, step * 4]);
    expect(axis.domain[1] < maxValue * 4).toBe(true);
    expect(axis.domain[1] >= maxValue).toBe(true);
  } else {
    expect(axis).toEqual({ domain: [0, 1], ticks: [0, 1] });
  }
}));


propTest("the pace marker label names the day for active and closed cycles", property(gen.constantFrom("ACTIVE", "CLOSED", "OTHER"), gen.int({ min: 1, max: 31 }), (state, day) => {
  const expected = `${state === "CLOSED" ? "Data terakhir" : "Hari ini"} · hari ke-${day}`;
  expect(paceMarkerNote({ state }, { day })).toBe(expected);
}));


const tickMaxGen = gen.oneOf(
  gen.constant(0),
  gen.int({ min: 1, max: 100000000 }),
);

propTest("Rp-juta tick labels stay distinct when the tick step is small", property(tickMaxGen, gen.int({ min: 0, max: 5 }), (maxValue, slices) => {
  const formatter = millionTickFormatter(maxValue);
  const values = [0, maxValue / 4, maxValue / 2, (3 * maxValue) / 4, maxValue];
  values.forEach((value, index) => {
    if (index > slices) return;
    const label = formatter(value);
    expect(label === "—" || label.length > 0).toBe(true);
    const parsed = Number(label.replace("−", "-").replace(/\./g, "").replace(",", "."));
    expect(Number.isFinite(parsed)).toBe(true);
    expect(Math.abs(parsed * 1e6 - value) <= Math.max(50000, maxValue / 20)).toBe(true);
    if (value < 0) expect(label.startsWith("−")).toBe(true);
  });
  expect(Number(formatter(0).replace(/\./g, "").replace(",", "."))).toBe(0);
  expect(formatter("abc")).toBe("—");
  const tickValues = [0, maxValue / 5, (2 * maxValue) / 5, (3 * maxValue) / 5, (4 * maxValue) / 5, maxValue];
  const labels = [...new Set(tickValues.map(value => formatter(value)))];
  if (maxValue > 0) expect(labels.length).toBe(tickValues.length);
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


const ramp = (count, end) => Array.from({ length: count }, (_, index) => ({ period: `2026-10-${String(index + 1).padStart(2, "0")}`, cumulativeExpense: String(Math.round((index + 1) * end / count)) }));
const series = (count, end) => Array.from({ length: count }, (_, index) => String(Math.round((index + 1) * end / count)));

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
