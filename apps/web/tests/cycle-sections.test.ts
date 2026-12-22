import { expect } from "bun:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { buildHeatmap, decisionCount, deltaTone, householdRows, merchantBars, merchantOther, nonZeroAmount, shareWidth } from "../app/lib/cycleSections.js";
import { comparisonScope } from "../app/lib/cycleWhere.js";
import { amountLabel } from "../app/lib/cycleReview.js";
import { component } from "./support/component.mjs";
import { cycleFacts, stableCycleFacts } from "./fixtures/cycle-review.mjs";

const MerchantCard = component("app/analytics/CycleSections.js").MerchantCard;
const text = (value: string) => value.replace(/\u00a0/g, " ");

const amountGen = gen.oneOf(gen.int({ min: -2000000, max: 9000000 }).map(value => String(value)), gen.constant("0"), gen.constant("0.00"), gen.constant(""), gen.constant(null));

propTest("nonZeroAmount is true only for a finite non-zero amount", property(amountGen, (value) => {
  const number = value == null || value === "" ? null : Number(value);
  const expected = number != null && Number.isFinite(number) && number !== 0;
  expect(nonZeroAmount(value as string)).toBe(expected);
}));

propTest("merchant remainder stays visible when negative or zero with transactions", property(amountGen, gen.int({ min: 0, max: 5 }), (value, count) => {
  const other = { amount: value, count, merchantCount: count };
  const expected = nonZeroAmount(value as string) || count > 0;
  expect(Boolean(merchantOther(other))).toBe(expected);
  expect(merchantOther({ amount: "0", count: 0, merchantCount: 0 })).toBeNull();
  expect(merchantOther(null)).toBeNull();
}));

propTest("share width follows served share and falls back to amount over total", property(gen.oneOf(gen.constant(null), gen.int({ min: -200, max: 200 }).map(v => String(v / 100))), gen.int({ min: -100000, max: 1000000 }).map(String), (share, amount) => {
  const total = "2000000";
  const width = shareWidth({ shareOfExpense: share, amount }, total);
  expect(width >= 0 && width <= 1).toBe(true);
  if (share != null) expect(width).toBe(Math.max(0, Math.min(1, Number(share))));
  else {
    const fallback = Number(total) > 0 ? Math.max(0, Math.min(1, Number(amount) / Number(total))) : 0;
    expect(width).toBe(fallback);
  }
}));

propTest("comparison scope uses the previous measured span and never claims equal elapsed days when shorter", property(gen.constantFrom("ACTIVE", "CLOSED"), gen.constantFrom(2, 6, 29, 31), (state, previousDays) => {
  const facts = cycleFacts();
  const until = new Date(Date.UTC(2026, 6, 1 + previousDays)).toISOString().slice(0, 10);
  facts.period = { ...facts.period, state };
  facts.comparison = { ...facts.comparison, previous: { ...facts.comparison.previous, start: "2026-07-01", measuredUntil: until } };
  const scope = comparisonScope(facts);
  if (state === "CLOSED") {
    expect(scope.active).toBe(false);
    expect(scope.label).toBe("Siklus penuh");
    expect(scope.basisLabel).toBe("vs siklus lalu (penuh)");
    return;
  }
  expect(scope.active).toBe(true);
  expect(scope.currentDays).toBe(6);
  expect(scope.previousDays).toBe(previousDays);
  expect(scope.shorter).toBe(previousDays < 6);
  expect(scope.label).toBe("Hingga 6 hari pertama");
}));

propTest("delta tone follows the served sign", property(amountGen, (value) => {
  const number = value == null || value === "" ? null : Number(value);
  const expected = number == null || !Number.isFinite(number) || number === 0 ? "none" : number < 0 ? "good" : "bad";
  expect(deltaTone(value as string)).toBe(expected);
}));

propTest("decisionCount counts code points, not UTF-16 units", property(gen.string({ maxLength: 24, charset: "ascii_printable" }), gen.constantFrom("", "😀", "a😀b", "🇮🇩", "é"), (ascii, sample) => {
  expect(decisionCount(ascii)).toBe([...ascii].length);
  expect(decisionCount(sample)).toBe([...sample].length);
}));


const heatmapGen = gen.record({
  active: gen.bool(),
  amounts: gen.array(gen.int({ min: 0, max: 3000000 }), { minLength: 3, maxLength: 3 }),
});

propTest("heatmap columns, tints and served totals follow the cycle state", property(heatmapGen, ({ active, amounts }) => {
  const history = [
    { start: "2026-07-26", state: "CLOSED" },
    { start: "2026-08-26", state: "CLOSED" },
    { start: "2026-09-26", state: active ? "ACTIVE" : "CLOSED" },
  ];
  const matrix = {
    cycleStarts: history.map(item => item.start),
    selectedIndex: 2,
    rows: [{ id: "cat-1", name: "Belanja", amounts: amounts.map(String) }],
    other: { amounts: ["0", "0", "0"] },
    totals: amounts.map(String),
  };
  const heat = buildHeatmap(matrix, history, "FULL");
  expect(heat.mode).toBe("FULL");
  expect(heat.columns.length).toBe(3);
  expect(heat.total.amounts).toEqual(matrix.totals);
  const running = heat.columns.findIndex(column => column.running);
  expect(running).toBe(active ? 2 : -1);
  if (active) {
    expect(heat.columns[running].untinted).toBe(true);
    expect(heat.columns[running].subhead).toBe("belum penuh");
    expect(heat.rows[0].tints[running]).toBe(0);
    const peak = Math.max(...amounts.slice(0, -1), 0);
    for (let index = 0; index < running; index++) expect(heat.rows[0].tints[index]).toBe(peak > 0 ? amounts[index] / peak : 0);
  } else {
    const peak = Math.max(...amounts);
    for (let index = 0; index < amounts.length; index++) expect(heat.rows[0].tints[index]).toBe(peak > 0 ? amounts[index] / peak : 0);
  }
  expect(buildHeatmap(undefined, history, "FULL")).toBeNull();
  expect(buildHeatmap({ ...matrix, rows: [] }, history, "FULL")).toBeNull();
  expect(buildHeatmap({ ...matrix, totals: [] }, history, "FULL")).toBeNull();
})
  .example([{ active: true, amounts: [1000000, 2000000, 9000000] }]));

propTest("same-day heatmap cuts every column at the elapsed day and never tints the running column", property(gen.bool(), (closed) => {
  const facts = closed ? cycleFacts("2026-08-26") : cycleFacts();
  const heat = buildHeatmap(facts.categoryHistory, facts.history, "SAME_DAY");
  if (closed) {
    expect(heat).toBeNull();
    expect(facts.categoryHistory.sameDay).toBeUndefined();
    return;
  }
  expect(heat.mode).toBe("SAME_DAY");
  expect(heat.columns.length).toBe(facts.history.length);
  expect(heat.columns.every(column => column.subhead.includes("hari 1–"))).toBe(true);
  expect(heat.columns.every(column => !column.untinted)).toBe(true);
  expect(heat.rows.at(-1).name).toBe("Kategori lain");
  expect(heat.rows.at(-1).muted).toBe(true);
  expect(heat.total.amounts.length).toBe(heat.columns.length);
  expect(facts.categoryHistory.sameDay).toBeTruthy();
})
  .example([false]));

const rankingGen = gen.record({
  mode: gen.constantFrom("ELAPSED_DAYS", "FULL_CYCLE"),
  rows: gen.array(gen.record({ id: gen.string({ maxLength: 4, charset: "alphanumeric" }), name: gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), kind: gen.constantFrom("MERCHANT", "NONE"), amount: gen.int({ min: 0, max: 5000000 }).map(value => String(value)) }), { maxLength: 5 }),
  other: gen.record({ amount: gen.int({ min: 0, max: 5000000 }).map(value => String(value)) }),
  total: gen.record({ amount: gen.int({ min: 0, max: 9000000 }).map(value => String(value)) }),
});

propTest("merchant bars scale every row by the peak amount across rows and other", property(rankingGen, (ranking) => {
  const list = merchantBars(ranking);
  const amounts = [...ranking.rows, ranking.other].map(item => Number(item.amount));
  const peak = Math.max(0, ...amounts);
  expect(list.rows.map(row => row.name)).toEqual(ranking.rows.map(row => row.name));
  for (const row of list.rows) {
    expect(row.length).toBe(peak > 0 ? Number(row.amount) / peak : 0);
    expect(row.notNamed).toBe(row.kind === "NONE");
  }
  expect(list.compareLabel).toBe(ranking.mode === "ELAPSED_DAYS" ? "Siklus lalu, hari yang sama" : "Siklus lalu");
  expect(merchantBars(undefined)).toBeNull();
  expect(merchantBars({ ...ranking, rows: [] }).rows).toEqual([]);
}));

propTest("MerchantCard renders the remainder row, handles only or negative remainder and counts hidden rows", property(gen.constantFrom("cycle", "only", "negative", "overflow"), (kind) => {
  const facts = cycleFacts();
  if (kind === "only") facts.merchantRanking = { mode: "FULL_CYCLE", rows: [], other: { amount: "750000", count: 0, merchantCount: 2, previous: null, deltaVsPrevious: null }, total: { amount: "750000" } };
  else if (kind === "negative") facts.merchantRanking = { ...facts.merchantRanking, rows: [], other: { amount: "-250000", count: 1, merchantCount: 0, previous: null, deltaVsPrevious: null } };
  else if (kind === "overflow") {
    facts.merchantRanking.rows = [
      { ...facts.merchantRanking.rows[0], id: "m-1", amount: "3000000", shareOfExpense: "0.6" },
      { ...facts.merchantRanking.rows[0], id: "m-2", name: "Warung", amount: "1000000", shareOfExpense: "0.2" },
      { ...facts.merchantRanking.rows[0], id: "m-3", name: "Apotek", amount: "100000", shareOfExpense: "0.02" },
    ];
    facts.merchantRanking.other = { amount: "100000", count: 0, merchantCount: 0, previous: null, deltaVsPrevious: null };
  }
  const html = text(renderToStaticMarkup(React.createElement(MerchantCard, { facts })));
  expect(html).toContain('id="merchants"');
  expect(html).not.toContain("Belum ada tempat belanja pendukung");
  if (kind === "overflow") {
    expect(html).toContain("Pasar Keluarga");
    expect(html).toContain("Warung");
    expect(html).not.toContain("Apotek");
    expect(html).toContain("Lihat 2 lainnya");
  } else {
    expect(html).toContain("Tempat belanja lain");
    expect(html).not.toContain("Lihat ");
    if (kind === "cycle") expect(html).toContain("Pasar Keluarga");
    if (kind === "only") expect(html).toContain("· 2");
  }
  if (kind === "negative") expect(html).toContain(text(amountLabel("-250000")));
})
  .example(["cycle"])
  .example(["only"])
  .example(["negative"])
  .example(["overflow"]));

propTest("household rows keep the server order and use the served share", property(gen.int({ min: 0, max: 8 }), (pick) => {
  const facts = cycleFacts();
  const rows = householdRows(facts.memberAttribution);
  expect(rows.map(row => row.name)).toEqual(facts.memberAttribution.map(row => row.name));
  if (rows.length) {
    expect(rows[0].automatic).toBe(true);
    expect(rows[0].initial).toBe("B");
    expect(rows[0].share).toBe(0.4762);
    expect(rows[pick % rows.length].name).toBe(facts.memberAttribution[pick % facts.memberAttribution.length].name);
  }
  expect(householdRows([])).toEqual([]);
})
  .example([0]));

const memberGen = gen.record({
  id: gen.string({ maxLength: 4, charset: "alphanumeric" }),
  name: gen.string({ minLength: 1, maxLength: 8, charset: "ascii_printable" }),
  kind: gen.constantFrom("AUTOMATIC", "MEMBER"),
  share: gen.option(gen.int({ min: 0, max: 10000 }).map(value => value / 10000)),
});

propTest("household rows derive share, initial and automatic flag from the served member", property(gen.array(memberGen, { maxLength: 6 }), (members) => {
  const rows = householdRows(members);
  expect(rows.map(row => row.name)).toEqual(members.map(member => member.name));
  rows.forEach((row, index) => {
    expect(row.automatic).toBe(members[index].kind === "AUTOMATIC");
    expect(row.initial).toBe(String(members[index].name || "?").trim().charAt(0).toUpperCase());
    expect(row.share).toBe(members[index].share ?? null);
    expect(row.tint).toBe(index % 4);
  });
}));

propTest("fixtures carry the served section fields", property(gen.constantFrom("active", "closed", "monthEnd", "stable"), (kind) => {
  const facts = kind === "active" ? cycleFacts() : kind === "closed" ? cycleFacts("2026-08-26") : kind === "monthEnd" ? cycleFacts("2026-09-25") : stableCycleFacts();
  expect(facts.merchantRanking && Array.isArray(facts.merchantRanking.rows)).toBe(true);
  expect(facts.merchantRanking.total.amount).toBe(facts.cashflow.expense);
  expect(facts.categoryHistory.totals.length === facts.history.length).toBe(true);
  for (const member of facts.memberAttribution) expect(["AUTOMATIC", "MEMBER"]).toContain(member.kind);
  if (kind === "active") expect(facts.categoryHistory.sameDay).toBeTruthy();
  if (kind === "closed") expect(facts.categoryHistory.sameDay).toBeUndefined();
})
  .example(["active"])
  .example(["closed"]));
