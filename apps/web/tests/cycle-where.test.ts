import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { buildCategoryPalette, categoryColorFor, categoryColorMap, changesView, nonZeroCategoryChanges, OTHER_CATEGORY_COLOR, partialDay, rankingView } from "../app/lib/cycleWhere.js";
import { categoryVisual } from "../app/lib/categoryIcons.js";
import { cycleFacts, stableCycleFacts } from "./fixtures/cycle-review.mjs";

const COLORS = ["var(--chart-category-1)", "var(--chart-category-2)", "var(--chart-category-3)", "var(--chart-category-4)", "var(--chart-category-5)", "var(--chart-category-6)"];

function oraclePalette(rows) {
  const best = new Map();
  for (const row of rows || []) {
    if (!row || row.other || row.remainder || !row.id) continue;
    const key = String(row.id);
    if (key === "other" || key === "uncategorized") continue;
    const raw = String(row.amount ?? "").trim();
    if (!raw) continue;
    const match = /^([+-]?)(\d+)(?:\.(\d+))?$/.exec(raw);
    if (!match) continue;
    const amount = (match[1] === "-" ? -1n : 1n) * (BigInt(match[2]) * 10000n + BigInt((match[3] || "").slice(0, 4).padEnd(4, "0")));
    if (amount <= 0n) continue;
    const existing = best.get(key);
    if (!existing || amount > existing.amount) best.set(key, { key, amount });
  }
  const sorted = [...best.values()].sort((a, b) => {
    if (b.amount !== a.amount) return b.amount > a.amount ? 1 : -1;
    return a.key < b.key ? -1 : a.key > b.key ? 1 : 0;
  });
  return new Map(sorted.slice(0, 6).map((entry, index) => [entry.key, COLORS[index]]));
}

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
  expect([...palette.entries()]).toEqual([...oraclePalette(rows).entries()]);
  expect(palette.size <= 6).toBe(true);
  expect(new Set(palette.values()).size).toBe(palette.size);
  expect([...buildCategoryPalette([...rows].reverse()).entries()]).toEqual([...palette.entries()]);
}));

propTest("buildCategoryPalette pins the original ranking, ties and subsets", property(gen.constant(0), () => {
  const ten = [
    { id: "c-ortu", name: "Orang Tua", amount: "4500000" },
    { id: "c-tinggal", name: "Tempat Tinggal", amount: "3200000" },
    { id: "c-langganan", name: "Langganan", amount: "1900000" },
    { id: "c-kopi", name: "Kopi & Camilan", amount: "1400000" },
    { id: "c-jalan", name: "Perjalanan", amount: "1100000" },
    { id: "c-belanja", name: "Belanja Bahan Makanan", amount: "750000" },
    { id: "c-keluarga", name: "Keluarga", amount: "600000" },
    { id: "c-hiburan", name: "Hiburan", amount: "200000" },
    { id: "c-zero", name: "Nol", amount: "0" },
    { id: null, name: "Belum dikategorikan", amount: "9999999" },
  ];
  const palette = buildCategoryPalette(ten);
  expect([...buildCategoryPalette([...ten].reverse()).entries()]).toEqual([...palette.entries()]);
  expect(palette.size).toBe(6);
  expect([...palette.entries()]).toEqual([
    ["c-ortu", "var(--chart-category-1)"],
    ["c-tinggal", "var(--chart-category-2)"],
    ["c-langganan", "var(--chart-category-3)"],
    ["c-kopi", "var(--chart-category-4)"],
    ["c-jalan", "var(--chart-category-5)"],
    ["c-belanja", "var(--chart-category-6)"],
  ]);
  expect(new Set(palette.values()).size).toBe(6);

  const berandaFive = categoryColorMap(ten.slice(0, 5), palette);
  const berandaEight = categoryColorMap(ten.slice(0, 8), palette);
  const laporan = categoryColorMap({ categoryRanking: { rows: ten.slice(0, 7) }, categoryHistory: { rows: ten } }, palette);
  for (const row of ten.slice(0, 6)) {
    const color = palette.get(row.id);
    expect(laporan.colors.get(row.id)).toBe(color);
    expect(berandaEight.colors.get(row.id)).toBe(color);
    expect(categoryColorFor(row, palette)).toBe(color);
    expect(categoryVisual(row, palette).color).toBe(color);
  }
  for (const row of ten.slice(0, 5)) expect(berandaFive.colors.get(row.id)).toBe(berandaEight.colors.get(row.id));
  for (const extra of [ten[6], ten[7], ten[8], ten[9]]) {
    const key = extra.id || "uncategorized";
    expect(categoryColorFor(extra, palette)).toBe(OTHER_CATEGORY_COLOR);
    expect(laporan.colors.get(key)).toBe(OTHER_CATEGORY_COLOR);
    expect(categoryVisual(extra, palette).color).toBe(OTHER_CATEGORY_COLOR);
    expect(categoryVisual(extra, palette).tone).toBe("other");
  }

  const tied = buildCategoryPalette([
    { id: "cat-b", name: "Beta", amount: "500000" },
    { id: "cat-a", name: "Alpha", amount: "500000" },
    { id: "cat-c", name: "Gamma", amount: "500000" },
  ]);
  expect([...buildCategoryPalette([
    { id: "cat-c", name: "Gamma", amount: "500000" },
    { id: "cat-a", name: "Alpha", amount: "500000" },
    { id: "cat-b", name: "Beta", amount: "500000" },
  ]).entries()]).toEqual([...tied.entries()]);
  expect([...tied.entries()]).toEqual([
    ["cat-a", "var(--chart-category-1)"],
    ["cat-b", "var(--chart-category-2)"],
    ["cat-c", "var(--chart-category-3)"],
  ]);

  const fewer = buildCategoryPalette([
    { id: "cat-only-1", name: "Satu", amount: "120000" },
    { id: "cat-only-2", name: "Dua", amount: "80000.50" },
    { id: "cat-neg", name: "Refund", amount: "-5000" },
  ]);
  expect(fewer.size).toBe(2);
  expect(fewer.get("cat-only-1")).toBe("var(--chart-category-1)");
  expect(fewer.get("cat-only-2")).toBe("var(--chart-category-2)");
  expect(categoryColorFor({ id: "cat-neg", name: "Refund" }, fewer)).toBe(OTHER_CATEGORY_COLOR);
  expect(buildCategoryPalette([]).size).toBe(0);
}));

const rankingRowGen = gen.record({
  id: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  name: gen.string({ minLength: 1, maxLength: 10, charset: "ascii_printable" }),
  amount: gen.int({ min: -100000, max: 10000000 }).map(value => String(value)),
  deltaVsBaseline: gen.oneOf(gen.constant(null), gen.int({ min: -100000, max: 100000 }).map(value => String(value))),
  relativeDeltaVsBaseline: gen.constant(null),
});

function oracleFraction(value, peak) {
  const number = Math.abs(Number(value));
  return peak > 0 && Number.isFinite(number) ? Math.min(1, number / peak) : 0;
}

propTest("rankingView keeps served order and lengths, never sorts or sums", property(gen.array(rankingRowGen, { minLength: 1, maxLength: 6 }), gen.constantFrom("ACTIVE", "CLOSED"), (rows, state) => {
  const facts = cycleFacts();
  facts.period = { ...facts.period, state };
  facts.categoryRanking = { rows, other: null };
  facts.cashflow = { ...facts.cashflow, expense: "4200000" };
  const view = rankingView(facts);
  expect(view.rows.map(row => row.name)).toEqual(rows.map(row => row.name));
  expect(view.total).toBe("4200000");
  const peak = Math.max(0, ...rows.map(row => Math.abs(Number(row.amount))).filter(Number.isFinite));
  rows.forEach((row, index) => expect(view.rows[index].length).toBe(oracleFraction(row.amount, peak)));
  expect(view.baseline).toMatch(state === "ACTIVE" ? /hari ke-6/ : /penuh/);
}));

propTest("rankingView pins served order, openable evidence and missing ranking", property(gen.constant(0), () => {
  const facts = cycleFacts();
  facts.categoryRanking.rows = [{ ...facts.categoryRanking.rows[0], amount: "9000", name: "B" }, { ...facts.categoryRanking.rows[0], amount: "10000", name: "A" }];
  const view = rankingView(facts);
  expect(view.rows.map(row => row.name)).toEqual(["B", "A"]);
  expect(view.total).toBe(facts.cashflow.expense);
  expect(view.rows[0].length).toBe(0.9);
  expect(view.rows[1].length).toBe(1);

  const noEvidence = cycleFacts();
  noEvidence.categoryRanking.rows[0].id = "no-evidence";
  const gated = rankingView(noEvidence);
  expect(gated.rows[0].openable).toBe(false);
  expect(gated.rows[1].openable).toBe(true);
  expect(rankingView({ ...noEvidence, categoryRanking: undefined })).toBeNull();
}));

propTest("rankingView uses the neutral swatch off-palette and maps expandable other rows", property(gen.constant(0), () => {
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
}));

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

propTest("changes follow the baseline of the cycle state", property(gen.constant(0), () => {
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
}));

propTest("Paling berubah keeps server order, caps at eight, tones by sign", property(gen.constant(0), () => {
  const facts = cycleFacts();
  facts.categoryChanges = Array.from({ length: 11 }, (_, index) => ({ ...facts.categoryChanges[0], id: `c${index}`, name: `K${index}`, deltaVsPrevious: index === 0 || index === 4 ? "0" : index === 10 ? null : String(index % 2 ? -(index * 100) : index * 100) }));
  expect(nonZeroCategoryChanges(facts).map(row => row.name)).toEqual(["K1", "K2", "K3", "K5", "K6", "K7", "K8", "K9"]);
  const view = changesView(facts);
  expect(view.rows.map(row => row.name)).toEqual(["K1", "K2", "K3", "K5", "K6", "K7", "K8", "K9"]);
  expect(view.rows[0].delta.tone).toBe("good");
  expect(view.rows[1].delta.tone).toBe("bad");
  expect(view.rows[0].side).toBeUndefined();
  expect(view.rows[0].width).toBeUndefined();
}));

propTest("without a comparison cycle the card says so and deltas stay empty", property(gen.constant(0), () => {
  const facts = cycleFacts();
  facts.comparison = { ...facts.comparison, previous: null, previousFullCycle: null };
  expect(changesView(facts).hasBaseline).toBe(false);
  const pristine = cycleFacts();
  const emptied = rankingView({ ...pristine, categoryRanking: { ...pristine.categoryRanking, rows: pristine.categoryRanking.rows.map(row => ({ ...row, deltaVsBaseline: null, relativeDeltaVsBaseline: null })) } });
  expect(emptied.rows[0].delta.empty).toBe(true);
}));

propTest("partialDay marks only the running day of an active cycle", property(gen.constantFrom("ACTIVE", "CLOSED"), gen.int({ min: 0, max: 3 }), (state, count) => {
  const daily = Array.from({ length: count }, (_, index) => ({ period: `2026-09-0${index + 1}` }));
  const expected = state === "ACTIVE" && daily.length ? daily.at(-1).period : "";
  expect(partialDay({ state }, daily)).toBe(expected);
}));

propTest("partialDay pins the original cases", property(gen.constant(0), () => {
  const facts = stableCycleFacts();
  expect(partialDay({ state: "CLOSED" }, facts.daily)).toBe("");
  const active = cycleFacts();
  expect(partialDay(active.period, active.daily)).toBe(active.daily.at(-1).period);
  expect(partialDay(active.period, [])).toBe("");
}));
