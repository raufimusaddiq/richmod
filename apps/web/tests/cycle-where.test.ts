import { expect, test } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { buildCategoryPalette, categoryColorFor, categoryColorMap, changesView, nonZeroCategoryChanges, OTHER_CATEGORY_COLOR, partialDay, rankingView } from "../app/lib/cycleWhere.js";
import { categoryVisual } from "../app/lib/categoryIcons.js";
import { cycleFacts, stableCycleFacts } from "./fixtures/cycle-review.mjs";

const COLORS = ["var(--chart-category-1)", "var(--chart-category-2)", "var(--chart-category-3)", "var(--chart-category-4)", "var(--chart-category-5)", "var(--chart-category-6)"];

const exactAmountMicros = value => {
  const raw = String(value ?? "").trim();
  const match = /^([+-]?)(\d+)(?:\.(\d+))?$/.exec(raw);
  if (!match) return 0n;
  return (match[1] === "-" ? -1n : 1n) * (BigInt(match[2]) * 10000n + BigInt((match[3] || "").slice(0, 4).padEnd(4, "0")));
};

const paletteRowGen = gen.record({
  id: gen.option(gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" })),
  name: gen.string({ minLength: 1, maxLength: 12, charset: "ascii_printable" }),
  amount: gen.oneOf(
    gen.int({ min: -100000, max: 5000000 }).map(value => String(value)),
    gen.int({ min: -100000, max: 5000000 }).map(value => `${value}.50`),
    gen.constant("0"),
    gen.constant(""),
    gen.constant("abc"),
  ),
});

propTest("buildCategoryPalette ranks by exact amount, folds past six, breaks ties by key", property(gen.array(paletteRowGen, { maxLength: 12 }), (rows) => {
  const palette = buildCategoryPalette(rows);
  expect(palette.size <= 6).toBe(true);
  expect(new Set(palette.values()).size).toBe(palette.size);
  expect([...buildCategoryPalette([...rows].reverse()).entries()]).toEqual([...palette.entries()]);
  const eligible = new Map();
  for (const row of rows) {
    if (!row || row.other || row.remainder || !row.id) continue;
    const key = String(row.id);
    if (key === "other" || key === "uncategorized") continue;
    const micros = exactAmountMicros(row.amount);
    if (micros <= 0n) continue;
    const current = eligible.get(key);
    if (!current || micros > current) eligible.set(key, micros);
  }
  const ranked = [...eligible.entries()].sort((a, b) => (a[1] === b[1] ? (a[0] < b[0] ? -1 : 1) : a[1] > b[1] ? -1 : 1));
  const expected = new Map(ranked.slice(0, 6).map(([key], index) => [key, COLORS[index]]));
  expect([...palette.entries()]).toEqual([...expected.entries()]);
  if (expected.size) expect(palette.size).toBe(Math.min(6, eligible.size));
  const entries = [...palette.entries()];
  for (let index = 1; index < entries.length; index += 1) {
    const prev = eligible.get(entries[index - 1][0]);
    const cur = eligible.get(entries[index][0]);
    expect(prev >= cur).toBe(true);
    if (prev === cur) expect(entries[index - 1][0] < entries[index][0]).toBe(true);
  }
  expect(entries.every(([, color], index) => color === COLORS[index])).toBe(true);
}));


const rankingRowGen = gen.record({
  id: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  name: gen.string({ minLength: 1, maxLength: 10, charset: "ascii_printable" }),
  amount: gen.int({ min: -100000, max: 10000000 }).map(value => String(value)),
  deltaVsBaseline: gen.oneOf(gen.constant(null), gen.int({ min: -100000, max: 100000 }).map(value => String(value))),
  relativeDeltaVsBaseline: gen.constant(null),
});

propTest("rankingView keeps served order and lengths, never sorts or sums", property(gen.array(rankingRowGen, { minLength: 1, maxLength: 6 }), gen.constantFrom("ACTIVE", "CLOSED"), (rows, state) => {
  const facts = cycleFacts();
  facts.period = { ...facts.period, state };
  facts.categoryRanking = { rows, other: null };
  facts.cashflow = { ...facts.cashflow, expense: "4200000" };
  const view = rankingView(facts);
  expect(view.rows.map(row => row.name)).toEqual(rows.map(row => row.name));
  expect(view.total).toBe("4200000");
  const peak = Math.max(0, ...rows.map(row => Math.abs(Number(row.amount))).filter(Number.isFinite));
  rows.forEach((row, index) => {
    const length = view.rows[index].length;
    expect(length >= 0 && length <= 1).toBe(true);
    const expected = peak > 0 ? Math.min(1, Math.abs(Number(row.amount || 0)) / peak) : 0;
    expect(Math.abs(length - expected) < 1e-9).toBe(true);
    if (peak > 0 && Math.abs(Number(row.amount)) === peak) expect(length).toBe(1);
    if (Number(row.amount) === 0) expect(length).toBe(0);
  });
  expect(view.baseline).toMatch(state === "ACTIVE" ? /hari ke-6/ : /penuh/);
}));


test("rankingView uses the neutral swatch off-palette and maps expandable other rows", () => {
  const facts = cycleFacts();
  const extraId = "77777777-7777-4777-8777-777777777777";
  facts.categoryChanges.push({ ...facts.categoryChanges[0], id: extraId, name: "Perjalanan", amount: "631000" });
  facts.categoryRanking.other = {
    name: "Kategori lain",
    amount: "631000",
    count: 2,
    categoryCount: 2,
    shareOfExpense: "0.1306",
    rows: [
      { id: extraId, name: "Perjalanan", amount: "631000", count: 2, shareOfExpense: "0.1306" },
      { id: null, name: "Belum dikategorikan", amount: "50000", count: 1, shareOfExpense: "0.0103" },
    ],
  };
  const palette = new Map([
    [facts.categoryRanking.rows[0].id, "var(--chart-category-1)"],
    [facts.categoryRanking.rows[1].id, "var(--chart-category-2)"],
  ]);
  const view = rankingView(facts, palette);
  expect(view.rows[0].color).toBe("var(--chart-category-1)");
  expect(view.rows[1].color).toBe("var(--chart-category-2)");
  expect(view.rows[2].color).toBe(OTHER_CATEGORY_COLOR);
  expect(changesView(facts, { palette }).rows.find(row => row.id === extraId).color).toBe(OTHER_CATEGORY_COLOR);
  expect(view.other.color).toBe(OTHER_CATEGORY_COLOR);
  expect(view.other.rows.length).toBe(2);
  expect(view.other.rows[0].name).toBe("Perjalanan");
  expect(view.other.rows[0].color).toBe("");
  expect(view.other.rows[0].openable).toBe(true);
  expect(view.other.rows[1].key).toBe("uncategorized");
  expect(view.other.rows[1].openable).toBe(false);
});

const changeRowGen = gen.record({
  id: gen.string({ minLength: 1, maxLength: 4 }).map(value => `c-${value}`),
  name: gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" }).map(value => `K${value}`),
  amount: gen.int({ min: 0, max: 1000000 }).map(value => String(value)),
  deltaVsPrevious: gen.oneOf(gen.constant(null), gen.constant("0"), gen.constant("0.00"), gen.int({ min: -500000, max: 500000 }).map(value => String(value))),
  deltaVsPreviousFullCycle: gen.oneOf(gen.constant(null), gen.constant("0"), gen.int({ min: -500000, max: 500000 }).map(value => String(value))),
});

const isZeroDelta = value => value != null && /^[-+]?0+(\.0+)?$/.test(String(value).trim());

propTest("nonZeroCategoryChanges filters zero and null deltas for the cycle baseline", property(gen.array(changeRowGen, { maxLength: 11 }), gen.constantFrom("ACTIVE", "CLOSED"), (rows, state) => {
  const facts = cycleFacts();
  facts.period = { ...facts.period, state };
  facts.categoryChanges = rows;
  const field = state === "ACTIVE" ? "deltaVsPrevious" : "deltaVsPreviousFullCycle";
  const expected = rows.filter(row => row[field] != null && !isZeroDelta(row[field]));
  expect(nonZeroCategoryChanges(facts)).toEqual(expected);
  const view = changesView(facts);
  expect(view.rows.map(row => row.name)).toEqual(expected.slice(0, 8).map(row => row.name));
}));

test("changes follow the baseline of the cycle state", () => {
  const active = cycleFacts();
  expect(rankingView(active).baseline).toMatch(/hari ke-6/);
  const closed = cycleFacts("2026-08-26");
  expect(rankingView(closed).baseline).toMatch(/penuh/);
  const dining = view => view.rows.find(row => row.name === "Makan di luar");
  active.categoryChanges[1].deltaVsPrevious = "111";
  active.categoryChanges[1].deltaVsPreviousFullCycle = "222";
  expect(dining(changesView(active)).delta.text).toMatch(/111/);
  closed.categoryChanges[1].deltaVsPrevious = "111";
  closed.categoryChanges[1].deltaVsPreviousFullCycle = "222";
  expect(dining(changesView(closed)).delta.text).toMatch(/222/);
});

test("Paling berubah keeps server order, caps at eight, tones by sign", () => {
  const facts = cycleFacts();
  facts.categoryChanges = Array.from({ length: 11 }, (_, index) => ({ ...facts.categoryChanges[0], id: `c${index}`, name: `K${index}`, deltaVsPrevious: index === 0 || index === 4 ? "0" : index === 10 ? null : String(index % 2 ? -(index * 100) : index * 100) }));
  expect(nonZeroCategoryChanges(facts).map(row => row.name)).toEqual(["K1", "K2", "K3", "K5", "K6", "K7", "K8", "K9"]);
  const view = changesView(facts);
  expect(view.rows.map(row => row.name)).toEqual(["K1", "K2", "K3", "K5", "K6", "K7", "K8", "K9"]);
  expect(view.rows[0].delta.tone).toBe("good");
  expect(view.rows[1].delta.tone).toBe("bad");
  expect(view.rows[0].side).toBeUndefined();
  expect(view.rows[0].width).toBeUndefined();
});

test("without a comparison cycle the card says so and deltas stay empty", () => {
  const facts = cycleFacts();
  facts.comparison = { ...facts.comparison, previous: null, previousFullCycle: null };
  expect(changesView(facts).hasBaseline).toBe(false);
  const pristine = cycleFacts();
  const emptied = rankingView({ ...pristine, categoryRanking: { ...pristine.categoryRanking, rows: pristine.categoryRanking.rows.map(row => ({ ...row, deltaVsBaseline: null, relativeDeltaVsBaseline: null })) } });
  expect(emptied.rows[0].delta.empty).toBe(true);
});

propTest("partialDay marks only the running day of an active cycle", property(gen.constantFrom("ACTIVE", "CLOSED"), gen.int({ min: 0, max: 3 }), (state, count) => {
  const daily = Array.from({ length: count }, (_, index) => ({ period: `2026-09-0${index + 1}` }));
  const expected = state === "ACTIVE" && daily.length ? daily.at(-1).period : "";
  expect(partialDay({ state }, daily)).toBe(expected);
}));

