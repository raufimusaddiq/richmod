import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { cycleRangeLabel, inclusiveEnd } from "../app/lib/cycleDates.js";
import { cycleLabel } from "../app/lib/cycleReview.js";

const DAY_MS = 86400000;
const iso = (year, month, day) => `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;

function shiftDays(dateText, days) {
  const time = Date.parse(`${dateText}T00:00:00Z`) + days * DAY_MS;
  return new Date(time).toISOString().slice(0, 10);
}

const dateGen = gen.tuple(gen.int({ min: 2024, max: 2028 }), gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 }));

propTest("inclusiveEnd steps back one calendar day, invalid and empty yield empty", property(dateGen, (parts) => {
  const value = iso(...parts);
  const expected = shiftDays(value, -1);
  expect(inclusiveEnd(value)).toBe(expected);
  expect(inclusiveEnd(inclusiveEnd(value))).toBe(shiftDays(value, -2));
  expect(inclusiveEnd("")).toBe("");
  expect(inclusiveEnd("bukan tanggal")).toBe("");
  expect(inclusiveEnd(expected)).toBe(shiftDays(value, -2));
}));

const MONTHS = { Jan: 1, Feb: 2, Mar: 3, Apr: 4, Mei: 5, Jun: 6, Jul: 7, Agu: 8, Sep: 9, Okt: 10, Nov: 11, Des: 12 };

function parseLabelDay(text) {
  const [day, month, year] = text.split(" ");
  return Date.parse(`${year}-${String(MONTHS[month]).padStart(2, "0")}-${String(day).padStart(2, "0")}T00:00:00Z`);
}

propTest("cycleRangeLabel ends one day before consecutive cycle starts, never overlaps", property(gen.int({ min: 1, max: 300 }), (span) => {
  const start = "2026-08-24";
  const boundary = shiftDays(start, span);
  const next = shiftDays(boundary, span);
  const first = cycleRangeLabel({ start, end: boundary });
  const second = cycleRangeLabel({ start: boundary, end: next });
  const [firstStart, firstEnd] = first.split(" – ");
  const [secondStart] = second.split(" – ");
  expect(parseLabelDay(firstStart)).toBe(Date.parse(`${start}T00:00:00Z`));
  expect(parseLabelDay(secondStart)).toBe(Date.parse(`${boundary}T00:00:00Z`));
  expect(parseLabelDay(secondStart) - parseLabelDay(firstEnd)).toBe(DAY_MS);
  expect(first.includes("berjalan")).toBe(false);
}));

propTest("an active cycle reads berjalan and never prints a raw end", property(dateGen, gen.bool(), (parts, explicitEnd) => {
  const start = iso(...parts);
  const label = cycleRangeLabel({ start, end: explicitEnd ? "2026-11-16" : null, active: true });
  expect(label.endsWith(" – berjalan")).toBe(true);
  expect(label.includes("2026-11-16")).toBe(false);
}));

propTest("analytics and wealth share one formatter", property(dateGen, gen.bool(), (parts, closed) => {
  const start = iso(...parts);
  const end = closed ? "2026-10-23" : null;
  const period = { start, end, state: closed ? "CLOSED" : "ACTIVE" };
  expect(cycleLabel(period)).toBe(cycleRangeLabel({ start: period.start, end: period.end, active: period.state === "ACTIVE" }));
}));

propTest("invalid input degrades to a dash", property(gen.oneOf(gen.constant(""), gen.constant("bukan"), gen.constant("2026-13-40"), gen.constant(null)), (start) => {
  expect(cycleRangeLabel({ start, end: start ? "2026-10-23" : null })).toBe("—");
})
  .example([""])
  .example(["bukan"]));
