import { expect } from "bun:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { component } from "./support/component.mjs";
import { buildCategoryPalette, categoryColorFor, categoryColorMap, changesView, nonZeroCategoryChanges, OTHER_CATEGORY_COLOR, partialDay, rankingView } from "../app/lib/cycleWhere.js";
import { categoryVisual } from "../app/lib/categoryIcons.js";
import { cycleFacts, stableCycleFacts } from "./fixtures/cycle-review.mjs";

const COLORS = ["var(--chart-category-1)", "var(--chart-category-2)", "var(--chart-category-3)", "var(--chart-category-4)", "var(--chart-category-5)", "var(--chart-category-6)"];
const ListPreview = component("app/components/ListPreview.js").default;
const CategoryTable = component("app/analytics/CategoryTable.js").default;
const { CategoryComparison, CalendarCategoryTable } = component("app/analytics/CategoryTable.js");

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
  const entries = [...palette.entries()];
  expect(palette.size <= 6, "folds-past-six").toBe(true);
  expect(new Set(palette.values()).size, "one-colour-per-rank").toBe(palette.size);
  expect([...buildCategoryPalette([...rows].reverse()).entries()], "order-independent").toEqual(entries);
  expect(entries.every(([, color], index) => color === COLORS[index]), "colours-follow-the-rank").toBe(true);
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
  expect(palette.size, "caps-at-the-eligible-count").toBe(Math.min(6, eligible.size));
  for (let index = 1; index < entries.length; index += 1) {
    const prev = eligible.get(entries[index - 1][0]);
    const cur = eligible.get(entries[index][0]);
    expect(prev >= cur, "amounts-never-increase-down-the-ranking").toBe(true);
    if (prev === cur) expect(entries[index - 1][0] < entries[index][0], "ties-break-by-key").toBe(true);
  }
  const rankedAmounts = entries.map(([key]) => eligible.get(key));
  const dropped = [...eligible.entries()].filter(([key]) => !palette.has(key)).map(([, amount]) => amount);
  if (rankedAmounts.length && dropped.length) {
    const smallestRanked = rankedAmounts.reduce((min, amount) => (amount < min ? amount : min));
    expect(dropped.every(amount => amount <= smallestRanked), "only-the-smallest-are-dropped").toBe(true);
  }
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
  const pristine = cycleFacts();
  const emptied = rankingView({ ...pristine, categoryRanking: { ...pristine.categoryRanking, rows: pristine.categoryRanking.rows.map(row => ({ ...row, deltaVsBaseline: null, relativeDeltaVsBaseline: null })) } });
  expect(emptied.rows[0].delta.empty).toBe(true);
}));


propTest("rankingView uses the neutral swatch off-palette and maps expandable other rows", property(gen.bool(), gen.int({ min: 1, max: 3 }), (firstRanked, otherCount) => {
  const facts = cycleFacts();
  const extraId = "77777777-7777-4777-8777-777777777777";
  facts.categoryChanges.push({ ...facts.categoryChanges[0], id: extraId, name: "Perjalanan", amount: "631000" });
  const rows = Array.from({ length: otherCount }, (_, index) => ({ id: index === 0 ? extraId : null, name: index === 0 ? "Perjalanan" : "Belum dikategorikan", amount: "50000", count: 1, shareOfExpense: "0.0103" }));
  facts.categoryRanking.other = { name: "Kategori lain", amount: "631000", count: otherCount, categoryCount: otherCount, shareOfExpense: "0.1306", rows };
  const palette = new Map(firstRanked
    ? [[facts.categoryRanking.rows[0].id, "var(--chart-category-1)"], [facts.categoryRanking.rows[1].id, "var(--chart-category-2)"]]
    : []);
  const view = rankingView(facts, firstRanked ? palette : undefined);
  if (firstRanked) {
    expect(view.rows[0].color).toBe("var(--chart-category-1)");
    expect(view.rows[1].color).toBe("var(--chart-category-2)");
    expect(view.rows[2].color).toBe(OTHER_CATEGORY_COLOR);
  }
  expect(changesView(facts, { palette }).rows.find(row => row.id === extraId).color).toBe(OTHER_CATEGORY_COLOR);
  expect(view.other.color).toBe(OTHER_CATEGORY_COLOR);
  expect(view.other.rows.length).toBe(otherCount);
  expect(view.other.rows[0].color).toBe("");
  expect(view.other.rows[0].openable).toBe(true);
  if (otherCount > 1) {
    expect(view.other.rows[1].key).toBe("uncategorized");
    expect(view.other.rows[1].openable).toBe(false);
  }
})
  .example([true, 2]));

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

propTest("changes follow the baseline of the cycle state and cap at eight by sign", property(gen.constantFrom("ACTIVE", "CLOSED"), gen.array(gen.record({ value: gen.int({ min: 100, max: 999 }), negative: gen.bool() }), { minLength: 2, maxLength: 11 }), (state, entries) => {
  const facts = cycleFacts();
  facts.period = { ...facts.period, state };
  facts.categoryChanges = entries.map((entry, index) => ({
    ...facts.categoryChanges[0],
    id: `c${index}`,
    name: `K${index}`,
    amount: "1000",
    deltaVsPrevious: entry.negative ? String(-entry.value) : String(entry.value),
    deltaVsPreviousFullCycle: `9${String(entry.value).slice(1)}`,
  }));
  const active = state === "ACTIVE";
  expect(rankingView(facts).baseline).toMatch(active ? /hari ke-6/ : /penuh/);
  const view = changesView(facts);
  expect(view.rows.length).toBe(Math.min(8, entries.length));
  entries.slice(0, 8).forEach((entry, index) => {
    const row = view.rows[index];
    expect(row.name).toBe(`K${index}`);
    const selectedDelta = active ? (entry.negative ? -entry.value : entry.value) : Number(`9${String(entry.value).slice(1)}`);
    expect(row.delta.tone).toBe(selectedDelta < 0 ? "good" : "bad");
    expect(row.delta.text).toContain(active ? String(entry.value) : `9${String(entry.value).slice(1)}`);
    expect(row.side).toBeUndefined();
    expect(row.width).toBeUndefined();
  });
  facts.comparison = { ...facts.comparison, previous: null, previousFullCycle: null };
  expect(changesView(facts).hasBaseline).toBe(false);
})
  .example(["ACTIVE", [{ value: 100, negative: false }, { value: 200, negative: true }]]));

propTest("partialDay marks only the running day of an active cycle", property(gen.constantFrom("ACTIVE", "CLOSED"), gen.int({ min: 0, max: 3 }), (state, count) => {
  const daily = Array.from({ length: count }, (_, index) => ({ period: `2026-09-0${index + 1}` }));
  const expected = state === "ACTIVE" && daily.length ? daily.at(-1).period : "";
  expect(partialDay({ state }, daily)).toBe(expected);
}));

const attr = (tag: string, name: string) => {
  const match = new RegExp(`\\s${name}="([^"]*)">?`).exec(tag);
  return match ? match[1] : null;
};
const listText = (html: string) => {
  const match = /<ol\b[^>]*>([\s\S]*?)<\/ol>/.exec(html);
  return match ? match[1].replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim() : null;
};

propTest("ListPreview defaults to two rows, tail keeps order and hides the toggle for 0-2 or showAll", property(gen.int({ min: 0, max: 7 }), gen.bool(), gen.bool(), (count, tail, showAll) => {
  const items = Array.from({ length: count }, (_, index) => `Baris${index}`);
  const label = "Kategori uji";
  const html = renderToStaticMarkup(React.createElement(ListPreview, { items, label, tail, showAll },
    (visible, id) => React.createElement("ol", { id }, visible.map(item => React.createElement("li", { key: item }, item)))));
  const collapsible = !showAll && count > 2;
  const expected = collapsible ? (tail ? items.slice(-2) : items.slice(0, 2)) : items;
  expect(expected.length).toBe(collapsible ? 2 : count);
  const ol = /<ol id="([^"]+)">([\s\S]*?)<\/ol>/.exec(html);
  expect(ol).not.toBeNull();
  const shown = [...ol[2].matchAll(/<li>([^<]+)<\/li>/g)].map(match => match[1]);
  expect(shown).toEqual(expected);
  const button = /<button\b[^>]*>[\s\S]*?<\/button>/.exec(html);
  if (!collapsible) {
    expect(button).toBeNull();
    return;
  }
  const caption = `Lihat ${count - 2} lainnya`;
  expect(button).not.toBeNull();
  const tag = /<button\b[^>]*>/.exec(button[0])[0];
  expect(attr(tag, "type")).toBe("button");
  expect(attr(tag, "aria-expanded")).toBe("false");
  expect(attr(tag, "aria-controls")).toBe(ol[1]);
  expect(attr(tag, "aria-label")).toBe(`${caption}, ${label}`);
  expect(button[0].replace(/<[^>]*>/g, "")).toBe(caption);
})
  .example([0, false, false])
  .example([1, true, false])
  .example([2, true, false])
  .example([5, false, false])
  .example([5, true, false])
  .example([4, true, true]));

propTest("CategoryTable previews two renderable rows, counts other as one and shows the full total", property(gen.bool(), gen.bool(), (withOther, refunds) => {
  const facts = cycleFacts();
  facts.cashflow.refund = refunds ? "300000" : "0";
  if (withOther) facts.categoryRanking.other = {
    name: "Kategori lain", amount: "50000", count: 1, categoryCount: 1, shareOfExpense: "0.0119", rows: [
      { id: null, name: "Belum dikategorikan", amount: "50000", count: 1, shareOfExpense: "0.0119" },
    ],
  };
  const html = renderToStaticMarkup(React.createElement(CategoryTable, { facts, step: "", select() {} }));
  const count = 3 + (withOther ? 1 : 0);
  expect(html).toContain(`Lihat ${count - 2} lainnya`);
  expect(html).toContain("4.200.000");
  const text = listText(html);
  expect(text).not.toBeNull();
  const first = text!.indexOf("Belanja rumah");
  const second = text!.indexOf("Makan di luar");
  expect(first).toBeGreaterThanOrEqual(0);
  expect(second).toBeGreaterThan(first);
  expect(text).not.toContain("Transportasi");
  if (withOther) expect(text).not.toContain("Kategori lain");
  expect(html.includes('aria-label="Porsi pengeluaran bersih menurut kategori"')).toBe(!refunds);
})
  .example([false, false])
  .example([true, true]));

propTest("CategoryTable reveals the preview and grouped disclosure only for a selected grouped child", property(gen.constantFrom("grouped", "unrelated", "none"), (choice) => {
  const facts = cycleFacts();
  const groupedId = "77777777-7777-4777-8777-777777777777";
  facts.categoryChanges.push({ ...facts.categoryChanges[0], id: groupedId, name: "Perjalanan", amount: "631000" });
  facts.categoryRanking.other = {
    name: "Kategori lain", amount: "631000", count: 2, categoryCount: 2, shareOfExpense: "0.1502", rows: [
      { id: groupedId, name: "Perjalanan", amount: "50000", count: 1, shareOfExpense: "0.0119" },
      { id: null, name: "Belum dikategorikan", amount: "581000", count: 1, shareOfExpense: "0.1383" },
    ],
  };
  expect(facts.categoryRanking.rows.length).toBeGreaterThanOrEqual(3);
  const selected = choice === "grouped" ? groupedId : choice === "unrelated" ? facts.categoryRanking.rows[0].id : "";
  const html = renderToStaticMarkup(React.createElement(CategoryTable, { facts, step: "", selected, select() {} }));
  const grouped = choice === "grouped";
  const toggleTag = /<button\b[^>]*class="list-preview-toggle"[^>]*>/.exec(html)?.[0] ?? "";
  expect(attr(toggleTag, "aria-expanded")).toBe(grouped ? "true" : "false");
  expect(html.includes("Kategori lain")).toBe(grouped);
  const detailsTag = /<details\b[^>]*class="cat-other-details"[^>]*>/.exec(html)?.[0] ?? null;
  if (grouped) {
    expect(detailsTag).not.toBeNull();
    expect(/\sopen(?:[=\s>])/.test(detailsTag!)).toBe(true);
    expect(html).toContain("Perjalanan");
    expect(html).toContain("Belum dikategorikan");
  } else {
    expect(detailsTag).toBeNull();
    const text = listText(html);
    expect(text).not.toBeNull();
    expect(text).not.toContain("Kategori lain");
  }
})
  .example(["grouped"])
  .example(["unrelated"])
  .example(["none"]));

propTest("CategoryTable shows every row without a toggle in guided meetings", property(gen.bool(), (refunds) => {
  const facts = cycleFacts();
  facts.cashflow.refund = refunds ? "300000" : "0";
  const html = renderToStaticMarkup(React.createElement(CategoryTable, { facts, step: "drivers", select() {} }));
  expect(html).not.toMatch(/>Lihat \d+ lainnya</);
  const text = listText(html);
  expect(text).not.toBeNull();
  expect(text).toContain("Transportasi");
  expect(html.includes('aria-label="Porsi pengeluaran bersih menurut kategori"')).toBe(!refunds);
}));

propTest("CategoryComparison previews two changed rows, keeps the header and selection", property(gen.bool(), (selected) => {
  const facts = cycleFacts();
  const key = facts.categoryChanges[0].id;
  const html = renderToStaticMarkup(React.createElement(CategoryComparison, { facts, selected: selected ? key : "", select() {} }));
  expect(html).toContain("Lihat 1 lainnya");
  expect(html).toContain("Perubahan per kategori");
  const text = listText(html);
  expect(text).not.toBeNull();
  const first = text!.indexOf("Belanja rumah");
  const second = text!.indexOf("Makan di luar");
  expect(first).toBeGreaterThanOrEqual(0);
  expect(second).toBeGreaterThan(first);
  expect(text).not.toContain("Transportasi");
  expect((html.match(/data-selected="true"/g) || []).length).toBe(selected ? 1 : 0);
}));

propTest("CalendarCategoryTable previews two rows, keeps totals and transaction links", property(gen.int({ min: 3, max: 6 }), (count) => {
  const items = Array.from({ length: count }, (_, index) => ({ id: `c-${index}`, name: `Kategori ${index}`, amount: String((count - index) * 100000), share: "0.2" }));
  const html = renderToStaticMarkup(React.createElement(CalendarCategoryTable, {
    items, total: "600000", rangeHref: "/transactions?from=2026-09-01&to=2026-09-30",
    categoryHrefFor: row => `/transactions?categoryId=${row.id}`, select() {},
  }));
  expect(html).toContain(`Lihat ${count - 2} lainnya`);
  expect(html).toContain('aria-label="Porsi pengeluaran bersih menurut kategori"');
  expect(html).toContain("600.000");
  expect(html).toContain('href="/transactions?from=2026-09-01&amp;to=2026-09-30"');
  const text = listText(html);
  expect(text).not.toBeNull();
  const first = text!.indexOf("Kategori 0");
  const second = text!.indexOf("Kategori 1");
  expect(first).toBeGreaterThanOrEqual(0);
  expect(second).toBeGreaterThan(first);
  expect(text).not.toContain("Kategori 2");
  expect(html).toContain('href="/transactions?categoryId=c-0"');
  expect(html).not.toContain('href="/transactions?categoryId=c-2"');
}));
