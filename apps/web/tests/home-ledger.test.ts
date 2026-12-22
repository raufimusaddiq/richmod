import { expect } from "bun:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { component } from "./support/component.mjs";
import { buildCategoryParents, categoryColorFor, categoryColorMap, categoryIconColorFor, OTHER_CATEGORY_COLOR } from "../app/lib/categoryColors.js";
import { FALLBACK_ICON, categoryVisual, normalizeCategoryName } from "../app/lib/categoryIcons.js";
import { dayLabel } from "../app/lib/chartData.js";
import { money } from "../app/lib/format.js";
import { categoryLedgerHref, clippedBarLabels, comparisonLine, dailyAxis, dailyChartModel, dayLedgerHref, formatDailyTick, homeState, rankedCategories } from "../app/lib/home.js";
import { groupByDay, jakartaDay } from "../app/lib/ledgerDays.js";
import { hidesVoided, originTimeline, periodRange, periodValue, transactionDisplayName, withVoidedPolicy } from "../app/lib/transactionView.js";

const CategoryBars = component("app/components/CategoryBars.js").default;
const HomeChart = component("app/components/HomeChart.js").default;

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


propTest("category tone uses the six ranked chart tones for top-6 categories and other for the rest", property(gen.int({ min: 0, max: 6 }), gen.bool(), (rank, withPalette) => {
  const ranked = Array.from({ length: 6 }, (_, index) => ({ id: `c${index + 1}`, name: `Kategori ${index + 1}`, amount: String((6 - index) * 100000) }));
  const palette = withPalette
    ? new Map(ranked.map((row, index) => [row.id, `var(--chart-category-${index + 1})`]))
    : new Map();
  const item = rank < ranked.length ? ranked[rank] : { id: "c9", name: "Hiburan" };
  const visual = categoryVisual(item, palette);
  expect(visual).toEqual(categoryVisual(item, palette));
  if (withPalette && rank < ranked.length) {
    expect(visual.tone).toBe(rank + 1);
    expect(visual.color).toBe(`var(--chart-category-${rank + 1})`);
  } else {
    expect(visual.tone).toBe("other");
    expect(visual.color).toBe("var(--chart-category-other)");
  }
  expect(categoryVisual("Dana darurat").tone).toBe("other");
  expect(categoryVisual("Dana darurat").icon).toBeTruthy();
})
  .example([0, true]));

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


const day = (period: string, expense: number) => ({ period, expense: String(expense), expenseValue: expense });

const dayGen = gen.record({ period: gen.oneOf(gen.constant("2026-11-01"), gen.constant("2026-11-02"), gen.constant("2026-11-03"), gen.constant("2026-11-04")), expenseValue: gen.oneOf(gen.int({ min: 0, max: 600000 }).map(value => value * 10), gen.constant(0)) });

propTest("the daily chart caps near the 90th-percentile day so at most a few bars are clipped", property(gen.array(dayGen, { maxLength: 12 }), (days) => {
  const items = days.map((item, index) => day(`2026-11-${String(index + 1).padStart(2, "0")}`, item.expenseValue));
  const model = dailyChartModel(items);
  const values = items.map(item => item.expenseValue);
  const clipped = model.rows.filter(row => row.capped);
  if (model.cap == null) {
    expect(model.rows.every(row => !row.capped && row.plotValue === row.expenseValue), "no-cap-no-clipping").toBe(true);
  } else {
    expect(model.cap, "a-cap-is-positive").toBeGreaterThan(0);
    expect(model.cap, "a-cap-only-covers-a-real-spike").toBeLessThan(model.max / 2);
    expect(model.cap, "a-cap-lifts-the-90th-percentile").toBeGreaterThanOrEqual(model.p90);
    expect(Math.abs(Number(model.cap.toPrecision(2)) - model.cap), "a-cap-is-a-round-axis-value").toBeLessThanOrEqual(model.cap * 1e-9);
    expect(clipped.length, "only-a-few-bars-are-clipped").toBeLessThanOrEqual(values.filter(value => value > model.p90).length);
    for (const row of model.rows) {
      expect(row.capped, "clipped-means-above-the-cap").toBe(row.expenseValue > model.cap);
      expect(row.plotValue, "plot-value-never-passes-the-cap").toBe(Math.min(row.expenseValue, model.cap));
      expect(row.expenseValue, "an-expense-owning-a-bar-is-non-negative").toBeGreaterThanOrEqual(0);
    }
  }
  const total = items.reduce((sum, item) => sum + BigInt(item.expense), 0n);
  expect(model.average).toBe(items.length ? (total / BigInt(items.length)).toString() : "0");
}));


propTest("no cap when most days are zero (median 0) and the average is exact integer math", property(gen.int({ min: 1, max: 10 }), gen.int({ min: 0, max: 9000000 }), (zeroDays, spend) => {
  const items = [...Array.from({ length: zeroDays }, (_, index) => day(`2026-11-${String(index + 1).padStart(2, "0")}`, 0)), day("2026-11-28", spend)];
  const model = dailyChartModel(items);
  expect(model.cap).toBeNull();
  expect(model.average).toBe((BigInt(spend) / BigInt(items.length)).toString());
  expect(model.spendDays).toBe(spend > 0 ? 1 : 0);
  expect(dailyChartModel([]).average).toBe("0");
  expect(dailyChartModel([]).biggest).toBeNull();
})
  .example([2, 9000]));

propTest("daily axis produces distinct round ticks", property(gen.int({ min: 0, max: 5000000 }), (ceiling) => {
  const axis = dailyAxis(ceiling);
  expect(axis.ticks[0]).toBe(0);
  expect(axis.domain[0]).toBe(0);
  expect(axis.domain[1]).toBe(axis.ticks[axis.ticks.length - 1]);
  expect(axis.ticks.length >= 2 && axis.ticks.length <= 5).toBe(true);
  for (let index = 1; index < axis.ticks.length; index++) expect(axis.ticks[index]).toBeGreaterThan(axis.ticks[index - 1]);
  if (ceiling > 0) expect(axis.ticks[axis.ticks.length - 1]).toBeGreaterThanOrEqual(ceiling);
}));


propTest("formatDailyTick rounds below 1 jt to rb and at or above 1 jt to jt", property(gen.int({ min: 0, max: 9999999 }), (value) => {
  const text = formatDailyTick(value);
  if (value === 0) expect(text).toBe("0");
  else if (value >= 1000000) expect(text.endsWith(" jt")).toBe(true);
  else if (value >= 1000) expect(text.endsWith("rb") || text.endsWith(" jt")).toBe(true);
  else expect(/^\d+$/.test(text.replace("−", ""))).toBe(true);
}));

propTest("clipped bar labels stagger nearby spikes and label only the largest on narrow widths", property(gen.int({ min: 0, max: 20 }), gen.int({ min: 1, max: 8 }), gen.int({ min: 0, max: 8 }), (start, gap, extra) => {
  const rows = Array.from({ length: 22 }, (_, index) => ({ period: `2026-11-${String(index + 1).padStart(2, "0")}`, expenseValue: 0, capped: false }));
  const first = { ...rows[start], expenseValue: 2500000, capped: true };
  const secondIndex = start + gap;
  const second = secondIndex < rows.length ? { ...rows[secondIndex], expenseValue: 900000 + extra * 100000, capped: true } : null;
  rows[start] = first;
  if (second) rows[secondIndex] = second;
  const wide = clippedBarLabels(rows, { narrow: false });
  expect(wide.get(start)?.tier).toBe(0);
  if (second) {
    if (gap < 4) expect([0, 1]).toContain(wide.get(secondIndex)?.tier);
    else expect(wide.get(secondIndex)?.tier).toBe(0);
  }
  const narrow = clippedBarLabels(rows, { narrow: true });
  expect(narrow.size).toBe(1);
  expect(narrow.get(start)?.text).toBe("2,5 jt");
})
  .example([9, 1, 0])
  .example([0, 8, 0]));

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


propTest("the comparison line follows the server delta and names the compared day or the shorter previous period", property(
  gen.constantFrom("CURRENT_CYCLE", "CALENDAR_MONTH"),
  gen.int({ min: 1, max: 40 }),
  gen.option(gen.int({ min: -1000000, max: 1000000 })),
  gen.int({ min: 1, max: 40 }),
  (periodKind, previousDays, deltaOrNull, elapsedDays) => {
    const line = comparisonLine({ periodKind, previousExpense: "900000", previousDays, elapsedDays, expenseDelta: deltaOrNull == null ? null : String(deltaOrNull) });
    if (deltaOrNull == null) {
      expect(line).toBeNull();
      return;
    }
    const unit = periodKind === "CURRENT_CYCLE" ? "siklus lalu" : "bulan lalu";
    const days = elapsedDays > previousDays ? ` (penuh, ${previousDays} hari)` : ` di hari ke-${elapsedDays}`;
    if (deltaOrNull === 0) {
      expect(line).toEqual({ direction: "same", amount: "0", text: `Sama dengan ${unit}${days}` });
    } else {
      const lower = deltaOrNull < 0;
      expect([line.direction, line.amount]).toEqual([lower ? "down" : "up", String(Math.abs(deltaOrNull))]);
      expect(line.text).toBe(`${lower ? "lebih rendah" : "lebih tinggi"} dari ${unit}${days}`);
    }
  }
)
  .example(["CURRENT_CYCLE", 15, -700000, 15])
  .example(["CURRENT_CYCLE", 28, 0, 31]));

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


propTest("drilldown links keep the active window and uncategorized spend", property(gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), gen.int({ min: 0, max: 12 }), gen.int({ min: 0, max: 12 }), (id, fromDay, toDay) => {
  const period = `2026-11-${String(fromDay + 1).padStart(2, "0")}`;
  expect(dayLedgerHref(period)).toBe(`/transactions?from=${period}&to=${period}`);
  if (fromDay <= toDay) {
    const start = `2026-11-${String(fromDay + 1).padStart(2, "0")}`;
    const end = `2026-11-${String(toDay + 1).padStart(2, "0")}`;
    expect(categoryLedgerHref(id, { start, end })).toBe(`/transactions?categoryId=${id}&from=${start}&to=${end}`);
  }
  expect(categoryLedgerHref(null, null)).toBe("/transactions?categoryId=uncategorized");
  expect(categoryLedgerHref(null, { start: "", end: "" })).toBe("/transactions?categoryId=uncategorized");
})
  .example(["abc", 0, 12]));

const tx = (id: string, at: string, type: string, status: string, amount: string) => ({ id, transactionAt: at, type, status, amount });

const ledgerTxGen = gen.record({
  dayOffset: gen.int({ min: 0, max: 2 }),
  hour: gen.int({ min: 0, max: 23 }),
  type: gen.constantFrom("EXPENSE", "REFUND", "INCOME", "TRANSFER"),
  status: gen.constantFrom("CONFIRMED", "VOIDED", "NEEDS_REVIEW"),
  amount: gen.int({ min: 0, max: 9000000 }),
});

propTest("the ledger groups by Jakarta day and subtotals confirmed net spending", property(gen.array(ledgerTxGen, { minLength: 1, maxLength: 6 }), (specs) => {
  const items = specs.map((spec, index) => tx(`t${index}`, `2026-11-${String(18 + spec.dayOffset).padStart(2, "0")}T${String(spec.hour).padStart(2, "0")}:00:00+07:00`, spec.type, spec.status, String(spec.amount)))
    .sort((left, right) => right.transactionAt.localeCompare(left.transactionAt));
  const days = groupByDay(items);
  const expectedDays = [...new Set(items.map(item => jakartaDay(item.transactionAt)))];
  expect(days.map(entry => entry.day)).toEqual(expectedDays);
  for (const entry of days) {
    const onDay = items.filter(item => jakartaDay(item.transactionAt) === entry.day);
    const confirmed = onDay.filter(item => item.status === "CONFIRMED");
    const spend = confirmed.reduce((sum, item) => sum + (item.type === "EXPENSE" ? BigInt(item.amount) : item.type === "REFUND" ? -BigInt(item.amount) : 0n), 0n);
    expect(entry.spend).toBe(spend.toString());
    expect(entry.income).toBe(confirmed.filter(item => item.type === "INCOME").reduce((sum, item) => sum + BigInt(item.amount), 0n).toString());
    expect(entry.reviewCount).toBe(onDay.filter(item => item.status === "NEEDS_REVIEW").length);
    expect(entry.heading).toMatch(/\d/);
  }
  expect(days.every((entry, index) => index === 0 || days[index - 1].day > entry.day)).toBe(true);
})
  .example([[{ dayOffset: 2, hour: 23, type: "EXPENSE", status: "CONFIRMED", amount: 30000 }, { dayOffset: 2, hour: 9, type: "REFUND", status: "CONFIRMED", amount: 5000 }, { dayOffset: 2, hour: 8, type: "EXPENSE", status: "VOIDED", amount: 999999 }]]));

propTest("a UTC late-evening timestamp lands on the next Jakarta day", property(gen.tuple(gen.int({ min: 2024, max: 2028 }), gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 })), gen.int({ min: 17, max: 23 }), ([year, month, dayOfMonth], hourUtc) => {
  const base = `${year}-${String(month).padStart(2, "0")}-${String(dayOfMonth).padStart(2, "0")}`;
  const next = new Date(Date.parse(`${base}T00:00:00Z`) + 86400000).toISOString().slice(0, 10);
  expect(jakartaDay(`${base}T${String(hourUtc).padStart(2, "0")}:00:00Z`)).toBe(next);
})
  .example([[2026, 11, 20], 18]));

propTest("voided policy never leaks showVoided and hides only without status", property(gen.constantFrom("?limit=50", "?status=VOIDED&limit=50", "?showVoided=1&limit=50", "?q=x&showVoided=1"), (search) => {
  const policy = withVoidedPolicy(search);
  expect(policy).not.toContain("showVoided");
  const query = new URLSearchParams(search);
  expect(hidesVoided(search)).toBe(!query.get("status") && query.get("showVoided") !== "1");
}));

function shiftDay(dayValue: string, offset: number) {
  const date = new Date(`${dayValue}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + offset);
  return date.toISOString().slice(0, 10);
}

propTest("period presets shift by whole days and round-trip", property(gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 }), gen.bool(), (month, dayOfMonth, hasCycle) => {
  const today = `2026-${String(month).padStart(2, "0")}-${String(dayOfMonth).padStart(2, "0")}`;
  const ctx = { cycle: hasCycle ? { start: "2026-10-25" } : null, today };
  expect(periodRange("7d", ctx)).toEqual({ from: shiftDay(today, -6), to: today });
  expect(periodRange("30d", ctx)).toEqual({ from: shiftDay(today, -29), to: today });
  expect(periodRange("all", ctx)).toEqual({ from: "", to: "" });
  expect(periodValue("?limit=50", ctx)).toBe("all");
  const range = periodRange("7d", ctx);
  expect(periodValue(`?from=${range.from}&to=${range.to}`, ctx)).toBe("7d");
  if (hasCycle) expect(periodRange("cycle", ctx)).toEqual({ from: "2026-10-25", to: today });
  else expect(periodRange("cycle", ctx)).toEqual({ from: "", to: "" });
  expect(periodValue("?from=2026-01-01&to=2026-01-31", ctx)).toBe("custom");
})
  .example([11, 21, true]));

propTest("Asal-usul & bukti reads evidence and creation events oldest first; the rest is change history", property(
  gen.array(gen.constantFrom("evidence", "create", "edit", "void"), { maxLength: 6 }),
  gen.array(gen.int({ min: 0, max: 23 }), { maxLength: 6 }),
  (kinds, hours) => {
    const evidence = [];
    const audit = [];
    kinds.forEach((kind, index) => {
      const stamp = `2026-11-${String(19 + (index % 3)).padStart(2, "0")}T${String(hours[index % hours.length] ?? 0).padStart(2, "0")}:00:00+07:00`;
      if (kind === "evidence") evidence.push({ id: `e${index}`, evidenceType: index % 2 ? "BANK_EMAIL" : "TELEGRAM_TEXT", receivedAt: stamp });
      else audit.push({ id: `a${index}`, action: kind === "create" ? "CREATE_FROM_BANK_EMAIL" : kind === "edit" ? "EDIT_TRANSACTION" : "VOIDED", actorType: index % 2 ? "USER" : "WORKER", createdAt: stamp });
    });
    const { origin, changes } = originTimeline(evidence, audit);
    const expectedOrigin = [
      ...evidence.map(item => `e-${item.id}`),
      ...audit.filter(item => /CREATE|CONFIRM|LINK_/.test(item.action)).map(item => `a-${item.id}`),
    ];
    expect(origin.map(item => item.key).sort()).toEqual(expectedOrigin.sort());
    expect(changes.map(item => item.key).sort()).toEqual(audit.filter(item => !/CREATE|CONFIRM|LINK_/.test(item.action)).map(item => `a-${item.id}`).sort());
    expect(origin.every((item, index) => index === 0 || String(origin[index - 1].at) <= String(item.at))).toBe(true);
    for (const item of [...origin, ...changes]) {
      expect(item.title.length).toBeGreaterThan(0);
      expect(item.detail.length).toBeGreaterThan(0);
      expect(`${item.title} ${item.detail}`).not.toMatch(/[A-Z]{3,}_[A-Z]{3,}/);
    }
  }
)
  .example([["evidence", "create", "edit"], [10, 8, 12]]));

const renderedLinks = (html: string) => [...html.matchAll(/<a\b[^>]*href="([^"]+)"[^>]*>([\s\S]*?)<\/a>/g)]
  .map(match => ({ href: match[1].replaceAll("&amp;", "&"), body: match[2] }));

propTest("CategoryBars previews two categories with real links and counts grouped other", property(gen.int({ min: 3, max: 8 }), gen.int({ min: 1, max: 10 }), gen.int({ min: 11, max: 28 }), (count, fromDay, toDay) => {
  const categories = Array.from({ length: count }, (_, index) => ({ id: `c-${index}`, name: `Kategori ${index}`, amount: String((count - index) * 100000) }));
  const rows = rankedCategories(categories, 6);
  const window = { start: `2026-09-${String(fromDay).padStart(2, "0")}`, end: `2026-09-${String(toDay).padStart(2, "0")}` };
  const html = renderToStaticMarkup(React.createElement(CategoryBars, { rows, colors: new Map(), window, palette: null }));
  expect(rows.length).toBe(count > 6 ? 7 : count);
  expect(rows.some(row => row.other)).toBe(count > 6);
  expect(html).toContain(`Lihat ${rows.length - 2} lainnya`);
  expect(html).toContain('aria-expanded="false"');
  expect(html).not.toContain("Kategori 2");
  if (rows.some(row => row.other)) expect(html).not.toContain("Kategori lain");
  const links = renderedLinks(html);
  expect(links.length).toBe(2);
  for (const [index, row] of rows.slice(0, 2).entries()) {
    expect(links[index].href).toBe(categoryLedgerHref(categories[index].id, window));
    expect(links[index].href).toContain(`categoryId=${categories[index].id}&from=${window.start}&to=${window.end}`);
    expect(links[index].body).toContain(row.name);
    expect(links[index].body).toContain(money(row.amount));
    expect(links[index].body).toContain(`${Math.round(row.share * 100)}%`);
  }
}));

propTest("HomeChart daily preview shows the two latest days and links only days with activity", property(gen.int({ min: 3, max: 6 }), gen.bool(), (count, activeLast) => {
  const items = Array.from({ length: count }, (_, index) => {
    const expense = index === 0 ? 100000 : index === count - 1 ? (activeLast ? 120000 : 0) : index === count - 2 ? (activeLast ? 0 : 50000) : 25000;
    return { period: `2026-09-${String(index + 1).padStart(2, "0")}`, expense: String(expense), refund: "0", income: "0", netCashflow: String(expense) };
  });
  const html = renderToStaticMarkup(React.createElement(HomeChart, { items, overview: null }));
  const last = items[items.length - 1];
  const remaining = items.reduce((sum, item) => sum + BigInt(item.expense), 0n).toString();
  expect(html).toContain(`Sisa sebelum tabungan per hari. ${dayLabel(last.period)}, ${money(remaining)}.`);
  expect(html).toContain(`Lihat ${count - 2} lainnya`);
  expect(html).toContain(`aria-label="Lihat ${count - 2} lainnya, Pengeluaran harian"`);
  const visible = items.slice(-2);
  for (const item of visible) expect(html).toContain(dayLabel(item.period));
  expect(html).not.toContain(dayLabel(items[0].period));
  const expectedLinks = visible.filter(item => Number(item.expense) !== 0).map(item => dayLedgerHref(item.period));
  expect(expectedLinks.length).toBe(1);
  const links = renderedLinks(html);
  expect(links.map(link => link.href)).toEqual(expectedLinks);
  expect(links[0].href).toContain(`from=${visible.find(item => Number(item.expense) !== 0).period}`);
}));
