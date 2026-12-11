import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { buildHeatmap, decisionCount, deltaTone, householdRows, merchantBars, nonZeroAmount } from "../app/lib/cycleSections.js";
import { cycleFacts, stableCycleFacts } from "./fixtures/cycle-review.mjs";

const amountGen = gen.oneOf(gen.int({ min: -2000000, max: 9000000 }).map(value => String(value)), gen.constant("0"), gen.constant("0.00"), gen.constant(""), gen.constant(null));

propTest("nonZeroAmount is true only for a finite non-zero amount", property(amountGen, (value) => {
  const number = value == null || value === "" ? null : Number(value);
  const expected = number != null && Number.isFinite(number) && number !== 0;
  expect(nonZeroAmount(value as string)).toBe(expected);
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

propTest("delta tone, decision counter and merchant remainder pin the original cases", property(gen.constant(0), () => {
  expect(deltaTone("-1")).toBe("good");
  expect(deltaTone("1")).toBe("bad");
  expect(deltaTone("0")).toBe("none");
  expect(deltaTone(null)).toBe("none");
  expect(decisionCount("")).toBe(0);
  expect(decisionCount("abc")).toBe(3);
  expect(decisionCount("😀")).toBe(1);
  expect(nonZeroAmount("0")).toBe(false);
  expect(nonZeroAmount("0.00")).toBe(false);
  expect(nonZeroAmount("1")).toBe(true);
  expect(nonZeroAmount(null)).toBe(false);
}));

propTest("same-day heatmap cuts every column at the elapsed day and never tints the running column", property(gen.constant(0), () => {
  const facts = cycleFacts();
  const heat = buildHeatmap(facts.categoryHistory, facts.history, "SAME_DAY");
  expect(heat.mode).toBe("SAME_DAY");
  expect(heat.columns.length).toBe(facts.history.length);
  expect(heat.columns.every(column => column.subhead.includes("hari 1–"))).toBe(true);
  expect(heat.columns.every(column => !column.untinted)).toBe(true);
  expect(heat.rows.at(-1).name).toBe("Kategori lain");
  expect(heat.rows.at(-1).muted).toBe(true);
  expect(heat.total.amounts.length).toBe(heat.columns.length);
  const full = buildHeatmap(facts.categoryHistory, facts.history, "FULL");
  const running = full.columns.findIndex(column => column.running);
  expect(running).toBeGreaterThanOrEqual(0);
  expect(full.columns[running].untinted).toBe(true);
  expect(full.columns[running].subhead).toBe("belum penuh");
  for (const row of full.rows) expect(row.tints[running]).toBe(0);
}));

propTest("heatmap totals and deltas are served, never derived", property(gen.constant(0), () => {
  const facts = cycleFacts();
  const heat = buildHeatmap(facts.categoryHistory, facts.history, "FULL");
  expect(heat.total.amounts).toEqual(facts.categoryHistory.totals);
  expect(heat.total.delta).toBe(facts.categoryHistory.totalDeltaVsPrevious);
  expect(heat.rows[0].delta).toBe(facts.categoryHistory.rows[0].deltaVsPrevious);
  expect(buildHeatmap(undefined, facts.history, "FULL")).toBeNull();
  expect(buildHeatmap({ ...facts.categoryHistory, rows: [] }, facts.history, "FULL")).toBeNull();
  expect(buildHeatmap({ ...facts.categoryHistory, totals: [] }, facts.history, "FULL")).toBeNull();
}));

propTest("full-mode tints ignore the untinted running column and scale completed columns", property(gen.constant(0), () => {
  const history = [
    { start: "2026-07-26", state: "CLOSED" },
    { start: "2026-08-26", state: "CLOSED" },
    { start: "2026-09-26", state: "ACTIVE" },
  ];
  const matrix = {
    cycleStarts: history.map(item => item.start),
    selectedIndex: 2,
    rows: [{ id: "cat-1", name: "Belanja", amounts: ["1000000", "2000000", "9000000"] }],
    other: { amounts: ["0", "0", "0"] },
    totals: ["1000000", "2000000", "9000000"],
  };
  const heat = buildHeatmap(matrix, history, "FULL");
  expect(heat.rows[0].tints[1]).toBe(1);
  expect(heat.rows[0].tints[2]).toBe(0);
  expect(heat.rows[0].tints[0]).toBe(0.5);
}));

propTest("the heatmap resets its mode when the selected cycle changes", property(gen.constant(0), () => {
  const closed = cycleFacts("2026-08-26");
  expect(buildHeatmap(closed.categoryHistory, closed.history, "FULL").mode).toBe("FULL");
  expect(closed.categoryHistory.sameDay).toBeUndefined();
}));

propTest("merchant bars keep the served order and scale to the largest amount", property(gen.constant(0), () => {
  const facts = cycleFacts();
  const list = merchantBars(facts.merchantRanking);
  expect(list.rows.map(row => row.name)).toEqual(facts.merchantRanking.rows.map(row => row.name));
  expect(list.rows[0].length).toBe(1);
  expect(list.compareLabel).toBe("Siklus lalu, hari yang sama");
  expect(merchantBars({ ...facts.merchantRanking, mode: "FULL_CYCLE" }).compareLabel).toBe("Siklus lalu");
  expect(merchantBars(undefined)).toBeNull();
  const empty = { mode: "FULL_CYCLE", rows: [], other: { amount: "0", count: 0, merchantCount: 0, previous: null, deltaVsPrevious: null }, total: { amount: "0", count: 0, previous: null, deltaVsPrevious: null } };
  expect(merchantBars(empty).rows).toEqual([]);
}));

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
}));

propTest("household rows keep the server order and use the served share", property(gen.constant(0), () => {
  const facts = cycleFacts();
  const rows = householdRows(facts.memberAttribution);
  expect(rows.map(row => row.name)).toEqual(facts.memberAttribution.map(row => row.name));
  expect(rows[0].automatic).toBe(true);
  expect(rows[0].initial).toBe("B");
  expect(rows[0].share).toBe(0.4762);
  expect(householdRows([])).toEqual([]);
}));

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

propTest("fixtures carry the served section fields", property(gen.constant(0), () => {
  for (const facts of [cycleFacts(), cycleFacts("2026-08-26"), cycleFacts("2026-09-25"), stableCycleFacts()]) {
    expect(facts.merchantRanking && Array.isArray(facts.merchantRanking.rows)).toBe(true);
    expect(facts.merchantRanking.total.amount).toBe(facts.cashflow.expense);
    expect(facts.categoryHistory.totals.length === facts.history.length).toBe(true);
    for (const member of facts.memberAttribution) expect(["AUTOMATIC", "MEMBER"]).toContain(member.kind);
  }
  const active = cycleFacts();
  expect(active.categoryHistory.sameDay).toBeTruthy();
  expect(cycleFacts("2026-08-26").categoryHistory.sameDay).toBeUndefined();
}));
