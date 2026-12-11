import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { buildCategoryParents, categoryColorFor, categoryColorMap, categoryIconColorFor, OTHER_CATEGORY_COLOR } from "../app/lib/categoryColors.js";
import { FALLBACK_ICON, categoryVisual, normalizeCategoryName } from "../app/lib/categoryIcons.js";
import { categoryLedgerHref, clippedBarLabels, comparisonLine, dailyAxis, dailyChartModel, dayLedgerHref, formatDailyTick, homeState, rankedCategories, spendingShare } from "../app/lib/home.js";
import { groupByDay, jakartaDay } from "../app/lib/ledgerDays.js";
import { hidesVoided, originTimeline, periodRange, periodValue, transactionDisplayName, withVoidedPolicy } from "../app/lib/transactionView.js";

const iconCases = [
  ["Kopi & Snack", "Coffee"],
  ["Belanja Bulanan", "Basket"],
  ["Makan", "ForkKnife"],
  ["Rumah Tangga", "House"],
  ["Transportasi", "Car"],
  ["Kesehatan", "FirstAidKit"],
  ["Listrik", "Lightning"],
  ["Langganan", "Repeat"],
  ["Orang tua", "Users"],
  ["Anak", "Baby"],
  ["Hiburan", "Ticket"],
  ["Belanja", "ShoppingBag"],
  ["Tagihan", "Receipt"],
  ["Liburan", "Airplane"],
  ["Tempat Tinggal", "House"],
  ["Belanja Bahan Makanan", "Basket"],
  ["Perjalanan", "Airplane"],
] as const;

propTest("category names map to a Phosphor icon, never a letter box", property(gen.constantFrom(...iconCases.map(([name]) => name)), (name) => {
  const expected = iconCases.find(([candidate]) => candidate === name)[1];
  expect(categoryVisual(name).icon).toBe(expected);
}));

propTest("category icon pins the original cases", property(gen.constant(0), () => {
  for (const [name, icon] of iconCases) expect(categoryVisual(name).icon).toBe(icon);
  expect(categoryVisual({ name: "Lain-lain", slug: "lain-lain" }).icon).toBe(FALLBACK_ICON);
  expect(categoryVisual({ name: "", slug: "groceries" }).icon).toBe("Basket");
  expect(categoryVisual(null).icon).toBe(FALLBACK_ICON);
  expect(normalizeCategoryName("Késehatan & Obat")).toBe("kesehatan obat");
}));

propTest("category tone uses the six ranked chart tones for top-6 categories and other for the rest", property(gen.constant(0), () => {
  const ranked = [
    { id: "c1", name: "Dana darurat", amount: "900000" },
    { id: "c2", name: "Kopi", amount: "400000" },
  ];
  const palette = new Map([["c1", "var(--chart-category-1)"], ["c2", "var(--chart-category-2)"]]);
  const first = categoryVisual(ranked[0], palette);
  const again = categoryVisual(ranked[0], palette);
  expect(first).toEqual(again);
  expect(first.tone).toBe(1);
  expect(first.color).toBe("var(--chart-category-1)");
  const unranked = categoryVisual({ id: "c9", name: "Hiburan" }, palette);
  expect(unranked.tone).toBe("other");
  expect(unranked.color).toBe("var(--chart-category-other)");
  const noPalette = categoryVisual("Dana darurat");
  expect(noPalette.tone).toBe("other");
  expect(noPalette.color).toBe("var(--chart-category-other)");
}));

const familyPalette = new Map([
  ["makan-luar", "var(--chart-category-6)"],
  ["belanja-bahan", "var(--chart-category-5)"],
  ["kopi-camilan", "var(--chart-category-4)"],
  ["langganan", "var(--chart-category-3)"],
  ["tempat-tinggal", "var(--chart-category-2)"],
  ["orang-tua", "var(--chart-category-1)"],
]);
const familyParents = buildCategoryParents([
  { id: "rumah-tangga", parentId: null, name: "Rumah Tangga" },
  { id: "tempat-tinggal", parentId: "rumah-tangga", name: "Tempat Tinggal" },
  { id: "galon", parentId: "rumah-tangga", name: "Galon Isi Ulang" },
  { id: "listrik", parentId: "rumah-tangga", name: "Listrik" },
  { id: "makanan-minuman", parentId: null, name: "Makanan & Minuman" },
  { id: "kopi-camilan", parentId: "makanan-minuman", name: "Kopi & Camilan" },
  { id: "belanja-bahan", parentId: "makanan-minuman", name: "Belanja Bahan Makanan" },
  { id: "makan-luar", parentId: "makanan-minuman", name: "Makan di Luar" },
  { id: "pesan-antar", parentId: "makanan-minuman", name: "Pesan Antar" },
  { id: "keluarga", parentId: null, name: "Keluarga" },
  { id: "orang-tua", parentId: "keluarga", name: "Orang Tua" },
  { id: "transportasi", parentId: null, name: "Transportasi" },
  { id: "bahan-bakar", parentId: "transportasi", name: "Bahan Bakar" },
  { id: "kesehatan", parentId: null, name: "Kesehatan" },
  { id: "obat-perawatan", parentId: "kesehatan", name: "Obat & Perawatan" },
  { id: "hiburan", parentId: null, name: "Hiburan" },
  { id: "langganan", parentId: null, name: "Langganan" },
  { id: "self-loop", parentId: "self-loop", name: "Self" },
]);

propTest("category icon tone falls back from own rank to the highest-ranked top-6 family member to sand", property(gen.constantFrom("galon", "listrik", "pesan-antar", "keluarga", "makanan-minuman"), (id) => {
  const expectedTone = { galon: 2, listrik: 2, "pesan-antar": 4, keluarga: 1, "makanan-minuman": 4 }[id];
  const names = { galon: "Galon Isi Ulang", listrik: "Listrik", "pesan-antar": "Pesan Antar", keluarga: "Keluarga", "makanan-minuman": "Makanan & Minuman" };
  const visual = categoryVisual({ id, name: names[id] }, familyPalette, familyParents);
  expect(visual.tone).toBe(expectedTone);
  expect(visual.color).toBe(`var(--chart-category-${expectedTone})`);
}));

propTest("category icon tone pins the family fallback cases", property(gen.constant(0), () => {
  const parents = familyParents;
  const palette = familyPalette;
  expect(parents.get("galon")).toBe("rumah-tangga");
  expect(parents.has("rumah-tangga")).toBe(false);
  expect(parents.has("self-loop")).toBe(false);
  const ownRank = categoryVisual({ id: "belanja-bahan", name: "Belanja Bahan Makanan" }, palette, parents);
  expect(ownRank.tone).toBe(5);
  expect(ownRank.color).toBe("var(--chart-category-5)");
  const siblingGalon = categoryVisual({ id: "galon", name: "Galon Isi Ulang" }, palette, parents);
  expect(siblingGalon.tone).toBe(2);
  expect(siblingGalon.color).toBe("var(--chart-category-2)");
  const siblingListrik = categoryVisual({ id: "listrik", name: "Listrik" }, palette, parents);
  expect(siblingListrik.tone).toBe(2);
  expect(siblingListrik.color).toBe("var(--chart-category-2)");
  const siblingHighest = categoryVisual({ id: "pesan-antar", name: "Pesan Antar" }, palette, parents);
  expect(siblingHighest.tone).toBe(4);
  expect(siblingHighest.color).toBe("var(--chart-category-4)");
  const parentSingle = categoryVisual({ id: "keluarga", name: "Keluarga" }, palette, parents);
  expect(parentSingle.tone).toBe(1);
  expect(parentSingle.color).toBe("var(--chart-category-1)");
  const parentHighest = categoryVisual({ id: "makanan-minuman", name: "Makanan & Minuman" }, palette, parents);
  expect(parentHighest.tone).toBe(4);
  expect(parentHighest.color).toBe("var(--chart-category-4)");
  const inlineParent = categoryVisual({ id: "child-inline", parentId: "rumah-tangga", name: "Utilitas" }, palette, parents);
  expect(inlineParent.tone).toBe(2);
  expect(inlineParent.color).toBe("var(--chart-category-2)");
  const inlineRankedParent = categoryVisual({ id: "child-langganan", parentId: "langganan", name: "Streaming" }, palette);
  expect(inlineRankedParent.tone).toBe(3);
  expect(inlineRankedParent.color).toBe("var(--chart-category-3)");
  const withOtherMap = new Map([...palette, ["galon", OTHER_CATEGORY_COLOR], ["keluarga", OTHER_CATEGORY_COLOR]]);
  expect(categoryIconColorFor({ id: "galon", name: "Galon Isi Ulang" }, withOtherMap, parents)).toBe("var(--chart-category-2)");
  expect(categoryIconColorFor({ id: "keluarga", name: "Keluarga" }, withOtherMap, parents)).toBe("var(--chart-category-1)");
  for (const unranked of [
    { id: "transportasi", name: "Transportasi" },
    { id: "bahan-bakar", name: "Bahan Bakar" },
    { id: "obat-perawatan", name: "Obat & Perawatan" },
    { id: "hiburan", name: "Hiburan" },
    { id: null, name: "Belum dikategorikan" },
  ]) {
    const visual = categoryVisual(unranked, palette, parents);
    expect(visual.tone).toBe("other");
    expect(visual.color).toBe(OTHER_CATEGORY_COLOR);
  }
  expect(categoryColorFor({ id: "galon", name: "Galon Isi Ulang" }, palette)).toBe(OTHER_CATEGORY_COLOR);
  expect(categoryColorFor({ id: "keluarga", name: "Keluarga" }, palette)).toBe(OTHER_CATEGORY_COLOR);
  const chartColors = categoryColorMap([{ id: "galon", name: "Galon Isi Ulang", amount: "100000" }, { id: "keluarga", name: "Keluarga", amount: "200000" }], palette).colors;
  expect(chartColors.get("galon")).toBe(OTHER_CATEGORY_COLOR);
  expect(chartColors.get("keluarga")).toBe(OTHER_CATEGORY_COLOR);
  const deepParents = buildCategoryParents([
    { id: "root", parentId: null },
    { id: "branch-a", parentId: "root" },
    { id: "branch-b", parentId: "root" },
    { id: "leaf-a1", parentId: "branch-a" },
    { id: "leaf-a2", parentId: "branch-a" },
    { id: "deep-a", parentId: "leaf-a2" },
    { id: "leaf-b1", parentId: "branch-b" },
    { id: "cycle-1", parentId: "cycle-2" },
    { id: "cycle-2", parentId: "cycle-1" },
  ]);
  const deepPalette = new Map([
    ["leaf-a1", "var(--chart-category-5)"],
    ["leaf-b1", "var(--chart-category-2)"],
  ]);
  expect(categoryIconColorFor({ id: "deep-a", name: "Deep" }, deepPalette, deepParents)).toBe("var(--chart-category-2)");
  expect(categoryIconColorFor({ id: "branch-a", name: "Branch A" }, deepPalette, deepParents)).toBe("var(--chart-category-2)");
  expect(categoryIconColorFor({ id: "root", name: "Root" }, deepPalette, deepParents)).toBe("var(--chart-category-2)");
  expect(categoryIconColorFor({ id: "leaf-a1", name: "Leaf A1" }, deepPalette, deepParents)).toBe("var(--chart-category-5)");
  expect(categoryIconColorFor({ id: "cycle-1", name: "Cycle" }, deepPalette, deepParents)).toBe(OTHER_CATEGORY_COLOR);
}));

const day = (period: string, expense: number) => ({ period, expense: String(expense), expenseValue: expense });

function referenceCap(values: number[]) {
  if (!values.length) return null;
  const sorted = [...values].sort((a, b) => a - b);
  const p90 = sorted[Math.min(sorted.length - 1, Math.floor((sorted.length - 1) * 0.9))];
  const max = Math.max(...values);
  if (p90 <= 0) return null;
  const axisTop = (ceiling: number) => {
    const target = Number(ceiling);
    if (!Number.isFinite(target) || target <= 0) return 1;
    const exp = Math.floor(Math.log10(target));
    let best: { top: number; count: number } | null = null;
    for (const power of [exp - 1, exp]) {
      for (const multiplier of [1, 2, 2.5, 5]) {
        const step = multiplier * (10 ** power);
        if (step <= 0) continue;
        const count = Math.ceil(target / step);
        if (count < 2 || count > 4) continue;
        const top = count * step;
        if (!best || top < best.top - 1e-9 || (Math.abs(top - best.top) < 1e-9 && count < best.count)) best = { top, count };
      }
    }
    if (!best) {
      const step = 10 ** exp;
      const count = Math.max(2, Math.ceil(target / step));
      best = { step, count, top: count * step } as { top: number; count: number };
    }
    return best.top;
  };
  const candidate = axisTop(p90);
  return max > candidate * 2 ? candidate : null;
}

const dayGen = gen.record({ period: gen.oneOf(gen.constant("2026-11-01"), gen.constant("2026-11-02"), gen.constant("2026-11-03"), gen.constant("2026-11-04")), expenseValue: gen.oneOf(gen.int({ min: 0, max: 600000 }).map(value => value * 10), gen.constant(0)) });

propTest("the daily chart caps near the 90th-percentile day so at most a few bars are clipped", property(gen.array(dayGen, { maxLength: 12 }), (days) => {
  const items = days.map((item, index) => day(`2026-11-${String(index + 1).padStart(2, "0")}`, item.expenseValue));
  const model = dailyChartModel(items);
  const values = items.map(item => item.expenseValue);
  const expectedCap = referenceCap(values);
  expect(model.cap).toBe(expectedCap);
  if (expectedCap != null) {
    for (const row of model.rows) {
      expect(row.capped).toBe(row.expenseValue > expectedCap);
      expect(row.plotValue).toBe(Math.min(row.expenseValue, expectedCap));
      expect(row.expenseValue).toBeGreaterThanOrEqual(0);
    }
  } else {
    expect(model.rows.every(row => !row.capped)).toBe(true);
  }
  const total = items.reduce((sum, item) => sum + BigInt(item.expense), 0n);
  expect(model.average).toBe(items.length ? (total / BigInt(items.length)).toString() : "0");
}));

propTest("daily chart pins the original cases", property(gen.constant(0), () => {
  const calm = dailyChartModel([day("2026-11-01", 100), day("2026-11-02", 120), day("2026-11-03", 90), day("2026-11-04", 250)]);
  expect(calm.cap).toBeNull();
  expect(calm.rows.every(row => !row.capped)).toBe(true);
  const spike = dailyChartModel([day("2026-11-01", 100), day("2026-11-02", 120), day("2026-11-03", 90), day("2026-11-04", 5000)]);
  expect(spike.cap).toBe(150);
  expect(spike.rows[3].capped).toBe(true);
  expect(spike.rows[3].plotValue).toBe(150);
  expect(spike.rows[3].expenseValue).toBe(5000);
  expect(spike.rows[0].plotValue).toBe(100);
  expect(spike.biggest.period).toBe("2026-11-04");
  const realCycle = [2507500, 101885, 0, 975685, 38000, 36500, 250397, 215672, 374640, 2152100, 636507, 296909, 126959, 30000, 86000, 231346, 335250, 47308, 51700, 570920, 40383, 199001, 0, 152411, 193332, 36032, 138750, 47847, 50800, 0]
    .map((amount, index) => day(`2026-11-${String(index + 1).padStart(2, "0")}`, amount));
  const model = dailyChartModel(realCycle);
  const clipped = model.rows.filter(row => row.capped);
  expect(model.cap).toBe(750000);
  expect(clipped.length > 0 && clipped.length <= 3).toBe(true);
  expect(model.axis.ticks).toEqual([0, 250000, 500000, 750000]);
  expect(model.axis.ticks.map(formatDailyTick)).toEqual(["0", "250rb", "500rb", "750rb"]);
}));

propTest("no cap when most days are zero (median 0) and the average is exact integer math", property(gen.constant(0), () => {
  const sparse = dailyChartModel([day("2026-11-01", 0), day("2026-11-02", 0), day("2026-11-03", 9000)]);
  expect(sparse.cap).toBeNull();
  expect(sparse.average).toBe("3000");
  expect(sparse.spendDays).toBe(1);
  expect(dailyChartModel([]).average).toBe("0");
  expect(dailyChartModel([]).biggest).toBeNull();
}));

propTest("daily axis produces distinct round ticks", property(gen.int({ min: 0, max: 5000000 }), (ceiling) => {
  const axis = dailyAxis(ceiling);
  expect(axis.ticks[0]).toBe(0);
  expect(axis.domain[0]).toBe(0);
  expect(axis.domain[1]).toBe(axis.ticks[axis.ticks.length - 1]);
  expect(axis.ticks.length >= 2 && axis.ticks.length <= 5).toBe(true);
  for (let index = 1; index < axis.ticks.length; index++) expect(axis.ticks[index]).toBeGreaterThan(axis.ticks[index - 1]);
  if (ceiling > 0) expect(axis.ticks[axis.ticks.length - 1]).toBeGreaterThanOrEqual(ceiling);
}));

propTest("daily axis pins the original cases", property(gen.constant(0), () => {
  const halfMillion = dailyAxis(450000);
  expect(halfMillion.ticks).toEqual([0, 250000, 500000]);
  expect(halfMillion.ticks.map(formatDailyTick)).toEqual(["0", "250rb", "500rb"]);
  const million = dailyAxis(1200000);
  expect(million.ticks).toEqual([0, 500000, 1000000, 1500000]);
  expect(million.ticks.map(formatDailyTick)).toEqual(["0", "500rb", "1 jt", "1,5 jt"]);
  expect(formatDailyTick(975685)).toBe("976rb");
  expect(formatDailyTick(2507500)).toBe("2,5 jt");
  expect(formatDailyTick(999600)).toBe("1 jt");
  expect(formatDailyTick(2500)).toBe("2,5rb");
  expect(formatDailyTick(0)).toBe("0");
}));

propTest("formatDailyTick rounds below 1 jt to rb and at or above 1 jt to jt", property(gen.int({ min: 0, max: 9999999 }), (value) => {
  const text = formatDailyTick(value);
  if (value === 0) expect(text).toBe("0");
  else if (value >= 1000000) expect(text.endsWith(" jt")).toBe(true);
  else if (value >= 1000) expect(text.endsWith("rb") || text.endsWith(" jt")).toBe(true);
  else expect(/^\d+$/.test(text.replace("−", ""))).toBe(true);
}));

const clippedRows = Array.from({ length: 15 }, (_, index) => ({
  period: `2026-11-${String(index + 1).padStart(2, "0")}`,
  expenseValue: index === 0 ? 2500000 : index === 9 ? 2150000 : index === 10 ? 900000 : 100000,
  capped: index === 0 || index === 9 || index === 10,
}));

propTest("clipped bar labels stagger nearby spikes and label only the largest on narrow widths", property(gen.constant(0), () => {
  const wide = clippedBarLabels(clippedRows, { narrow: false });
  expect(wide.get(0)?.tier).toBe(0);
  expect(wide.get(9)?.tier).toBe(0);
  expect(wide.get(10)?.tier).toBe(1);
  expect(wide.get(10)?.text).toBe("900rb");
  const narrow = clippedBarLabels(clippedRows, { narrow: true });
  expect(narrow.size).toBe(1);
  expect(narrow.get(0)?.text).toBe("2,5 jt");
}));

propTest("clipped bar labels only ever label capped rows and respect the narrow cap", property(gen.array(gen.record({ period: gen.constant("2026-11-01"), expenseValue: gen.int({ min: 0, max: 3000000 }), capped: gen.bool() }), { maxLength: 12 }), gen.bool(), (rows, narrow) => {
  const labels = clippedBarLabels(rows, { narrow });
  if (narrow) expect(labels.size <= 1).toBe(true);
  for (const index of labels.keys()) expect(rows[index].capped).toBe(true);
}));

const richTxGen = gen.record({
  type: gen.constantFrom("EXPENSE", "TRANSFER", "INCOME"),
  merchantName: gen.option(gen.constantFrom("Grab", "ShopeeFood", "")),
  counterpartyName: gen.option(gen.constantFrom("GRAB*1234", "DNID RAUXX MUSXXXXX", "Transfer ke Tabungan", "")),
  description: gen.option(gen.constantFrom("Payment to GRAB*1234", "Beli kopi", "Pindah ke tabungan", "")),
});

propTest("transaction display name prefers merchant, then counterparty, then description, and labels transfers", property(richTxGen, (item) => {
  const clean = (value: unknown) => String(value ?? "").trim();
  const merchant = clean(item.merchantName);
  const counterparty = clean(item.counterpartyName);
  const description = clean(item.description);
  const typeLabel = { INCOME: "Pemasukan", EXPENSE: "Pengeluaran", REFUND: "Refund", TRANSFER: "Transfer", UNCLASSIFIED: "Belum diklasifikasi" };
  const expected = item.type === "TRANSFER" && counterparty
    ? (/^transfer\s+ke\b/i.test(counterparty) ? counterparty : `Transfer ke ${counterparty}`)
    : merchant || counterparty || description || typeLabel[item.type] || "Transaksi";
  expect(transactionDisplayName(item)).toBe(expected);
}));

propTest("transaction display name pins the original cases", property(gen.constant(0), () => {
  expect(transactionDisplayName({ type: "EXPENSE", merchantName: "Grab", counterpartyName: "GRAB*1234", description: "Payment to GRAB*1234" })).toBe("Grab");
  expect(transactionDisplayName({ type: "EXPENSE", merchantName: null, counterpartyName: "ShopeeFood", description: "Transaksi menggunakan kartu debit Jago" })).toBe("ShopeeFood");
  expect(transactionDisplayName({ type: "EXPENSE", merchantName: "", counterpartyName: "", description: "Beli kopi" })).toBe("Beli kopi");
  expect(transactionDisplayName({ type: "TRANSFER", counterpartyName: "DNID RAUXX MUSXXXXX", description: "You have just transferred IDR300,000 to DNID RAUXX MUSXXXXX." })).toBe("Transfer ke DNID RAUXX MUSXXXXX");
  expect(transactionDisplayName({ type: "TRANSFER", counterpartyName: "Transfer ke Tabungan", description: "raw" })).toBe("Transfer ke Tabungan");
  expect(transactionDisplayName({ type: "TRANSFER", counterpartyName: null, description: "Pindah ke tabungan" })).toBe("Pindah ke tabungan");
  expect(transactionDisplayName({ type: "TRANSFER" })).toBe("Transfer");
  expect(transactionDisplayName({})).toBe("Transaksi");
}));

propTest("Beranda state: empty, expenses-only, or normal", property(gen.int({ min: 0, max: 3 }), gen.oneOf(gen.constant("0"), gen.constant("10000000")), gen.oneOf(gen.constant("0"), gen.constant("250000")), gen.int({ min: 0, max: 2 }), (confirmedCount, income, expense, extra) => {
  const transactions = Array.from({ length: extra }, (_, index) => ({ id: `x${index}` }));
  const result = homeState({ confirmedCount, income, expense }, transactions);
  const expected = confirmedCount === 0 && transactions.length === 0
    ? "empty"
    : income === "0" && expense !== "0"
      ? "expenses-only"
      : "normal";
  expect(result).toBe(expected);
}));

propTest("Beranda state pins the original cases", property(gen.constant(0), () => {
  expect(homeState({ confirmedCount: 0, income: "0", expense: "0" }, [])).toBe("empty");
  expect(homeState({ confirmedCount: 0, income: "0", expense: "0" }, [{ id: "x" }])).toBe("normal");
  expect(homeState({ confirmedCount: 3, income: "0", expense: "250000" }, [{ id: "x" }])).toBe("expenses-only");
  expect(homeState({ confirmedCount: 3, income: "10000000", expense: "250000" }, [{ id: "x" }])).toBe("normal");
  expect(homeState(null, [])).toBe("normal");
}));

propTest("the comparison line follows the server delta and names the compared day or the shorter previous period", property(gen.constant(0), () => {
  expect(comparisonLine({ expenseDelta: null, previousExpense: null })).toBeNull();
  const lower = comparisonLine({ periodKind: "CURRENT_CYCLE", previousExpense: "900000", previousDays: 15, elapsedDays: 15, expenseDelta: "-700000" });
  expect([lower.direction, lower.amount]).toEqual(["down", "700000"]);
  expect(lower.text).toBe("lebih rendah dari siklus lalu di hari ke-15");
  expect(comparisonLine({ periodKind: "CURRENT_CYCLE", previousExpense: "900000", previousDays: 28, elapsedDays: 31, expenseDelta: "0" }).text).toBe("Sama dengan siklus lalu (penuh, 28 hari)");
  const higher = comparisonLine({ periodKind: "CALENDAR_MONTH", previousExpense: "100", previousDays: 30, expenseDelta: "50" });
  expect([higher.direction, higher.amount]).toEqual(["up", "50"]);
  expect(higher.text).toMatch(/lebih tinggi dari bulan lalu/);
  expect(comparisonLine({ previousExpense: "5", expenseDelta: "0" }).direction).toBe("same");
}));

propTest("comparison line direction follows the delta sign for generated deltas", property(gen.int({ min: -1000000, max: 1000000 }), (delta) => {
  const line = comparisonLine({ periodKind: "CALENDAR_MONTH", previousExpense: "100", previousDays: 30, elapsedDays: 10, expenseDelta: String(delta) });
  if (delta === 0) {
    expect(line.direction).toBe("same");
    expect(line.text).toBe("Sama dengan bulan lalu di hari ke-10");
  } else if (delta < 0) {
    expect(line.direction).toBe("down");
    expect(line.amount).toBe(String(-delta));
    expect(line.text).toMatch(/^lebih rendah dari bulan lalu/);
  } else {
    expect(line.direction).toBe("up");
    expect(line.amount).toBe(String(delta));
    expect(line.text).toMatch(/^lebih tinggi dari bulan lalu/);
  }
}));

propTest("spending share is clamped and zero without income", property(gen.int({ min: 0, max: 20000000 }), gen.int({ min: 0, max: 20000000 }), (income, expense) => {
  const share = spendingShare({ income: String(income), expense: String(expense) });
  expect(share >= 0 && share <= 100).toBe(true);
  if (income <= 0) expect(share).toBe(0);
  else expect(share).toBe(Math.max(0, Math.min(100, Math.round((expense / income) * 100))));
}));

propTest("spending share pins the original cases", property(gen.constant(0), () => {
  expect(spendingShare({ income: "10000000", expense: "2500000" })).toBe(25);
  expect(spendingShare({ income: "100", expense: "500" })).toBe(100);
  expect(spendingShare({ income: "0", expense: "500" })).toBe(0);
}));

const rankedGen = gen.array(gen.record({ id: gen.string({ minLength: 1, maxLength: 4, charset: "alphanumeric" }), name: gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" }), amount: gen.int({ min: -100, max: 1000 }).map(value => String(value)) }), { maxLength: 10 });

propTest("ranked categories keep the top six and fold the rest into Kategori lain", property(rankedGen, gen.int({ min: 1, max: 8 }), (items, limit) => {
  const rows = rankedCategories(items, limit);
  const positives = items.filter(item => BigInt(item.amount.split(".")[0] || "0") > 0n);
  const expectedLength = positives.length > limit ? limit + 1 : positives.length;
  expect(rows.length).toBe(expectedLength);
  if (positives.length > limit) {
    expect(rows[rows.length - 1].name).toBe("Kategori lain");
    expect(rows[rows.length - 1].other).toBe(true);
  }
  if (rows.length) expect(Math.abs(rows.reduce((sum, row) => sum + row.share, 0) - 1) < 0.01).toBe(true);
}));

propTest("ranked categories pin the original cases", property(gen.constant(0), () => {
  const items = Array.from({ length: 8 }, (_, index) => ({ id: `c${index}`, name: `K${index}`, amount: String((8 - index) * 100) }));
  const rows = rankedCategories(items, 6);
  expect(rows.length).toBe(7);
  expect([rows[6].name, rows[6].amount, rows[6].other]).toEqual(["Kategori lain", "300", true]);
  expect(Math.abs(rows.reduce((sum, row) => sum + row.share, 0) - 1) < 0.001).toBe(true);
  expect(rankedCategories([{ id: "a", name: "A", amount: "0" }, { id: "b", name: "B", amount: "-5" }])).toEqual([]);
  const palette = new Map([["c0", "var(--chart-category-1)"], ["c2", "var(--chart-category-2)"]]);
  const filtered = rankedCategories(items, 6, palette);
  expect(filtered.map(row => row.id)).toEqual(["c0", "c2", "other"]);
  expect(filtered[2].amount).toBe(String(700 + 500 + 400 + 300 + 200 + 100));
}));

propTest("drilldown links keep the active window and uncategorized spend", property(gen.constant(0), () => {
  expect(dayLedgerHref("2026-11-20")).toBe("/transactions?from=2026-11-20&to=2026-11-20");
  expect(categoryLedgerHref("abc", { start: "2026-10-25", end: "2026-11-21" })).toBe("/transactions?categoryId=abc&from=2026-10-25&to=2026-11-21");
  expect(categoryLedgerHref(null, null)).toBe("/transactions?categoryId=uncategorized");
}));

const tx = (id: string, at: string, type: string, status: string, amount: string) => ({ id, transactionAt: at, type, status, amount });

propTest("the ledger groups by Jakarta day and subtotals confirmed net spending", property(gen.constant(0), () => {
  const days = groupByDay([
    tx("a", "2026-11-20T23:30:00+07:00", "EXPENSE", "CONFIRMED", "30000"),
    tx("b", "2026-11-20T09:00:00+07:00", "REFUND", "CONFIRMED", "5000.00"),
    tx("c", "2026-11-20T08:00:00+07:00", "EXPENSE", "VOIDED", "999999"),
    tx("d", "2026-11-19T20:00:00+07:00", "EXPENSE", "NEEDS_REVIEW", "12000"),
    tx("e", "2026-11-19T08:00:00+07:00", "INCOME", "CONFIRMED", "9000000"),
  ]);
  expect(days.length).toBe(2);
  expect(days[0].day).toBe("2026-11-20");
  expect(days[0].heading).toBe("Jumat, 20 Nov");
  expect(days[0].spend).toBe("25000");
  expect(days[1].spend).toBe("0");
  expect(days[1].reviewCount).toBe(1);
}));

propTest("a UTC late-evening timestamp lands on the next Jakarta day", property(gen.constant(0), () => {
  expect(jakartaDay("2026-11-20T18:00:00Z")).toBe("2026-11-21");
}));

propTest("voided rows are hidden unless a status is chosen or showVoided is on", property(gen.constant(0), () => {
  expect(withVoidedPolicy("?limit=50")).toBe("?limit=50&exclude_voided=true");
  expect(withVoidedPolicy("?status=VOIDED&limit=50")).toBe("?status=VOIDED&limit=50");
  expect(withVoidedPolicy("?showVoided=1&limit=50")).toBe("?limit=50");
  expect(hidesVoided("?q=x")).toBe(true);
  expect(hidesVoided("?showVoided=1")).toBe(false);
  expect(hidesVoided("?status=CONFIRMED")).toBe(false);
}));

propTest("voided policy never leaks showVoided and hides only without status", property(gen.constantFrom("?limit=50", "?status=VOIDED&limit=50", "?showVoided=1&limit=50", "?q=x&showVoided=1"), (search) => {
  const policy = withVoidedPolicy(search);
  expect(policy).not.toContain("showVoided");
  const query = new URLSearchParams(search);
  expect(hidesVoided(search)).toBe(!query.get("status") && query.get("showVoided") !== "1");
}));

const periodCtx = { cycle: { start: "2026-10-25" }, today: "2026-11-21" };

function shiftDay(dayValue: string, offset: number) {
  const date = new Date(`${dayValue}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + offset);
  return date.toISOString().slice(0, 10);
}

propTest("Periode presets resolve from dates alone and round-trip through the URL", property(gen.constant(0), () => {
  const ctx = periodCtx;
  expect(periodRange("cycle", ctx)).toEqual({ from: "2026-10-25", to: "2026-11-21" });
  expect(periodRange("7d", ctx)).toEqual({ from: "2026-11-15", to: "2026-11-21" });
  expect(periodRange("30d", ctx)).toEqual({ from: "2026-10-23", to: "2026-11-21" });
  expect(periodRange("all", ctx)).toEqual({ from: "", to: "" });
  expect(periodRange("cycle", { cycle: null, today: "2026-11-21" })).toEqual({ from: "", to: "" });
  expect(periodValue("?from=2026-10-25&to=2026-11-21", ctx)).toBe("cycle");
  expect(periodValue("?limit=50", ctx)).toBe("all");
  expect(periodValue("?from=2026-01-01&to=2026-01-31", ctx)).toBe("custom");
}));

propTest("period presets shift by whole days and round-trip", property(gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 }), (month, dayOfMonth) => {
  const today = `2026-${String(month).padStart(2, "0")}-${String(dayOfMonth).padStart(2, "0")}`;
  const ctx = { cycle: { start: "2026-10-25" }, today };
  expect(periodRange("7d", ctx)).toEqual({ from: shiftDay(today, -6), to: today });
  expect(periodRange("30d", ctx)).toEqual({ from: shiftDay(today, -29), to: today });
  expect(periodRange("all", ctx)).toEqual({ from: "", to: "" });
  expect(periodValue("?limit=50", ctx)).toBe("all");
  const range = periodRange("7d", ctx);
  expect(periodValue(`?from=${range.from}&to=${range.to}`, ctx)).toBe("7d");
}));

propTest("Asal-usul & bukti reads evidence and creation events oldest first; the rest is change history", property(gen.constant(0), () => {
  const evidence = [{ id: "e1", evidenceType: "BANK_EMAIL", receivedAt: "2026-11-20T10:00:00+07:00" }];
  const audit = [
    { id: "a2", action: "EDIT_TRANSACTION", actorType: "USER", createdAt: "2026-11-21T08:00:00+07:00" },
    { id: "a1", action: "CREATE_FROM_BANK_EMAIL", actorType: "WORKER", createdAt: "2026-11-20T10:00:05+07:00" },
  ];
  const { origin, changes } = originTimeline(evidence, audit);
  expect(origin.map(item => item.key)).toEqual(["e-e1", "a-a1"]);
  expect(origin[0].title).toBe("Email bank");
  expect(changes.map(item => item.key)).toEqual(["a-a2"]);
  for (const item of [...origin, ...changes]) expect(`${item.title} ${item.detail}`).not.toMatch(/[A-Z]{3,}_[A-Z]{3,}/);
}));
