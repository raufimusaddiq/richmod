import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { cycleLabel, inclusiveEnd, isBlockingQuality, measuredLabel, ratioLabel, readReviewSelection, selectionHref, signedMoney, splitDataQuality, transactionHref } from "../app/lib/cycleReview.js";
import { money } from "../app/lib/format.js";
import { addMonths } from "../app/lib/calendarReview.js";

function addDays(dateValue: string, days: number): string {
  const date = new Date(`${dateValue}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

const dateGen = gen.record({
  year: gen.int({ min: 2024, max: 2030 }),
  month: gen.int({ min: 1, max: 12 }),
  day: gen.int({ min: 1, max: 28 }),
});
const dateString = (value: { year: number; month: number; day: number }) =>
  `${value.year}-${String(value.month).padStart(2, "0")}-${String(value.day).padStart(2, "0")}`;

propTest("inclusiveEnd steps back one day and stays empty for empty input", property(dateGen, (value) => {
  const date = dateString(value);
  expect(inclusiveEnd(date)).toBe(addDays(date, -1));
  expect(inclusiveEnd("")).toBe("");
})
  .example([{ year: 2026, month: 9, day: 25 }]));

propTest("cycle labels use inclusive Jakarta dates and explicit state", property(gen.constant(0), () => {
  const period = { start: "2026-08-26", end: "2026-09-25", measuredUntil: "2026-09-25", state: "CLOSED" };
  expect(inclusiveEnd("2026-09-25")).toBe("2026-09-24");
  expect(cycleLabel(period)).toMatch(/26 Agu 2026/);
  expect(cycleLabel(period)).toMatch(/24 Sep 2026/);
  expect(cycleLabel({ ...period, end: null, state: "ACTIVE" })).toMatch(/berjalan/);
}));

propTest("comparison labels expose the measured prefix, not the whole closed cycle", property(gen.constant(0), () => {
  const label = measuredLabel({ start: "2026-08-24", end: "2026-09-25", measuredUntil: "2026-08-31", state: "CLOSED" });
  expect(label).toMatch(/24 Agu 2026/);
  expect(label).toMatch(/30 Agu 2026/);
  expect(label).not.toMatch(/Sep/);
  expect(measuredLabel(null)).toBe("—");
}));

const moneyGen = gen.oneOf(
  gen.constant(null),
  gen.constant("0"),
  gen.constant("1500000"),
  gen.constant("-1500000"),
  gen.constant("25000"),
  gen.constant("-25000"),
  gen.constant("1"),
  gen.constant("-1"),
);

propTest("currency and ratio formatting never invent a value for null", property(moneyGen, gen.oneOf(gen.constant(null), gen.constant("0.75"), gen.constant("0.755"), gen.constant("1"), gen.constant("0")), (value, ratio) => {
  if (value == null) expect(signedMoney(value)).toBe("—");
  else if (value === "0") expect(signedMoney(value)).toBe(money("0"));
  else if (String(value).startsWith("-")) expect(signedMoney(value)).toMatch(/^−/);
  else expect(signedMoney(value)).toMatch(/^\+/);
  if (ratio == null) expect(ratioLabel(ratio)).toBe("—");
  if (ratio === "0.75") expect(ratioLabel(ratio)).toBe("75%");
  if (ratio === "0.755") expect(ratioLabel(ratio)).toBe("75,5%");
})
  .example([null, null])
  .example(["0", null])
  .example(["-1500000", "0.75"])
  .example(["1500000", "0.755"]));

const qualityKinds = ["OPEN_REVIEWS", "UNCATEGORIZED_EXPENSE", "PROCESSING_INCOMPLETE", "MISSING_SALARY_ANCHOR", "MISSING_WEALTH_SNAPSHOT", "MISSING_PREVIOUS_WEALTH_SNAPSHOT", "WEALTH_SNAPSHOT_BEFORE_CYCLE", "WEALTH_ACCOUNT_SET_CHANGED"] as const;
const qualityGen = gen.record({ kind: gen.constantFrom(...qualityKinds) });

propTest("data quality notices split into blocking banner items and advisory wealth reminders", property(gen.array(qualityGen, { maxLength: 6 }), (items) => {
  const split = splitDataQuality(items);
  const blockingKinds = new Set(["OPEN_REVIEWS", "UNCATEGORIZED_EXPENSE", "PROCESSING_INCOMPLETE", "MISSING_SALARY_ANCHOR"]);
  expect(split.blocking.map(item => item.kind)).toEqual(items.filter(item => blockingKinds.has(item.kind)).map(item => item.kind));
  expect(split.advisory.map(item => item.kind)).toEqual(items.filter(item => !blockingKinds.has(item.kind)).map(item => item.kind));
  for (const kind of qualityKinds) {
    expect(isBlockingQuality(kind)).toBe(blockingKinds.has(kind));
  }
})
  .example([[{ kind: "OPEN_REVIEWS" }, { kind: "WEALTH_SNAPSHOT_BEFORE_CYCLE" }, { kind: "MISSING_WEALTH_SNAPSHOT" }]]));

propTest("data quality pins the original cases", property(gen.constant(0), () => {
  expect(isBlockingQuality("OPEN_REVIEWS")).toBe(true);
  expect(isBlockingQuality("UNCATEGORIZED_EXPENSE")).toBe(true);
  expect(isBlockingQuality("PROCESSING_INCOMPLETE")).toBe(true);
  expect(isBlockingQuality("MISSING_SALARY_ANCHOR")).toBe(true);
  expect(isBlockingQuality("MISSING_WEALTH_SNAPSHOT")).toBe(false);
  expect(isBlockingQuality("MISSING_PREVIOUS_WEALTH_SNAPSHOT")).toBe(false);
  expect(isBlockingQuality("WEALTH_SNAPSHOT_BEFORE_CYCLE")).toBe(false);
  expect(isBlockingQuality("WEALTH_ACCOUNT_SET_CHANGED")).toBe(false);
  const split = splitDataQuality([{ kind: "OPEN_REVIEWS" }, { kind: "WEALTH_SNAPSHOT_BEFORE_CYCLE" }, { kind: "MISSING_WEALTH_SNAPSHOT" }]);
  expect(split.blocking.map(item => item.kind)).toEqual(["OPEN_REVIEWS"]);
  expect(split.advisory.map(item => item.kind)).toEqual(["WEALTH_SNAPSHOT_BEFORE_CYCLE", "MISSING_WEALTH_SNAPSHOT"]);
}));

propTest("period drill-down keeps its existing inclusive query end", property(gen.constant(0), () => {
  expect(transactionHref({ start: "2026-08-26", measuredUntil: "2026-09-25" })).toBe("/transactions?from=2026-08-26&to=2026-09-24&status=CONFIRMED&type=SPENDING&cycle=2026-08-26");
  const href = transactionHref({ start: "2026-08-26", measuredUntil: "2026-09-25" }, { categoryId: "cat-1" });
  const query = new URLSearchParams(href.split("?")[1]);
  expect(query.get("from")).toBe("2026-08-26");
  expect(query.get("to")).toBe("2026-09-24");
  expect(query.get("categoryId")).toBe("cat-1");
  expect(query.get("status")).toBe("CONFIRMED");
  expect(href).toBe("/transactions?from=2026-08-26&to=2026-09-24&status=CONFIRMED&type=SPENDING&categoryId=cat-1&cycle=2026-08-26");
}));

propTest("single-day drill uses the same inclusive from/to and preserves cycle and review", property(gen.constantFrom("2026-08-31", "2026-09-01", "2026-09-24"), (day) => {
  const period = { start: "2026-08-26", measuredUntil: "2026-09-25", reviewStep: "spending-shape" };
  expect(transactionHref(period, { from: day, to: day })).toBe(`/transactions?from=${day}&to=${day}&status=CONFIRMED&type=SPENDING&cycle=2026-08-26&review=spending-shape`);
})
  .example(["2026-08-31"]));

propTest("month drill uses the first and last inclusive dates, retaining the reviewed cycle", property(gen.oneOf(
  gen.constant(["2026-09", "2026-09-30"] as const),
  gen.constant(["2026-12", "2026-12-31"] as const),
  gen.constant(["2028-02", "2028-02-29"] as const),
), ([month, end]) => {
  const href = transactionHref({ start: "2026-08-26", measuredUntil: `${addMonths(month, 1)}-01` }, { from: `${month}-01` });
  expect(href).toBe(`/transactions?from=${month}-01&to=${end}&status=CONFIRMED&type=SPENDING&cycle=2026-08-26`);
}));

propTest("month drill with an empty cycle start keeps the empty cycle param", property(gen.constant(0), () => {
  expect(transactionHref({ start: "", measuredUntil: "2026-10-01" }, { from: "2026-09-01" })).toBe("/transactions?from=2026-09-01&to=2026-09-30&status=CONFIRMED&type=SPENDING&cycle=");
}));

propTest("URL state is explicit and round-trips view, cycle, and range", property(gen.constant(0), () => {
  expect(readReviewSelection("")).toEqual({ view: "cycle", cycle: "", range: "6", from: "", to: "", category: "", step: "" });
  expect(readReviewSelection("view=calendar&range=12").range).toBe("12");
  expect(readReviewSelection("view=calendar&range=5").range).toBe("6");
  expect(selectionHref({ view: "cycle", cycle: "2026-08-26", category: "cat-2", range: "6" })).toBe("/analytics?view=cycle&cycle=2026-08-26&category=cat-2");
  expect(selectionHref({ view: "calendar", range: "3", from: "2026-05", to: "2026-07" })).toBe("/analytics?view=calendar&range=3&from=2026-05&to=2026-07");
}));

const selectionGen = gen.record({
  view: gen.oneOf(gen.constant("cycle"), gen.constant("calendar")),
  cycle: gen.oneOf(gen.constant(""), gen.constant("2026-08-26")),
  category: gen.oneOf(gen.constant(""), gen.constant("cat-2")),
  range: gen.oneOf(gen.constant("3"), gen.constant("6"), gen.constant("12")),
  from: gen.oneOf(gen.constant(""), gen.constant("2026-05")),
  to: gen.oneOf(gen.constant(""), gen.constant("2026-07")),
  step: gen.oneOf(gen.constant(""), gen.constant("drivers"), gen.constant("unknown")),
});

propTest("selection round-trips through the URL for cycle and calendar views", property(selectionGen, (selection) => {
  const href = selectionHref(selection);
  const query = href.split("?")[1];
  const back = readReviewSelection(query);
  expect(back.view).toBe(selection.view);
  if (selection.view === "cycle") {
    expect(back.cycle).toBe(selection.cycle);
    expect(back.category).toBe(selection.category);
    expect(back.step).toBe(selection.step === "drivers" ? "drivers" : "");
  } else if (selection.from && selection.to) {
    expect(back.range).toBe(selection.range);
    expect(back.from).toBe(selection.from);
    expect(back.to).toBe(selection.to);
    expect(back.cycle).toBe(selection.cycle);
  }
}));

propTest("meeting step round-trips; ledger preserves step and cycle on return", property(gen.constant(0), () => {
  const selection = readReviewSelection("cycle=2026-08-26&review=drivers&category=cat-2");
  expect(selection.step).toBe("drivers");
  expect(selectionHref(selection)).toBe("/analytics?view=cycle&cycle=2026-08-26&category=cat-2&review=drivers");
  expect(readReviewSelection("review=unknown").step).toBe("");
  const query = new URLSearchParams(transactionHref({ start: "2026-08-26", measuredUntil: "2026-09-01", reviewStep: "drivers" }).split("?")[1]);
  expect(query.get("review")).toBe("drivers");
}));
