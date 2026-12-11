import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { cycleRangeLabel, inclusiveEnd, windowLabel } from "../app/lib/cycleDates.js";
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

propTest("invalid input degrades to a dash", property(gen.constant(0), () => {
  expect(cycleRangeLabel({ start: "", end: "2026-10-23" })).toBe("—");
  expect(cycleRangeLabel({ start: "bukan", end: "2026-10-23" })).toBe("—");
  expect(cycleRangeLabel({ start: "", end: null })).toBe("—");
}));

propTest("windowLabel spells out what the server resolved", property(gen.int({ min: 1, max: 12 }), (cycles) => {
  const salary = windowLabel({ kind: "SALARY_CYCLES", cycles, start: "2026-08-24", end: "2026-11-15" });
  expect(salary.startsWith(`${cycles} siklus gaji · `)).toBe(true);
  expect(salary).toContain("24 Agu 2026");
  expect(salary).toContain("15 Nov 2026");
  const calendar = windowLabel({ kind: "CALENDAR_MONTHS", cycles: 0, start: "2026-09-01", end: "2026-11-30" });
  expect(calendar).toBe("3 bulan kalender · 1 Sep 2026 – 30 Nov 2026");
  expect(windowLabel({})).toBe("3 bulan kalender");
  expect(windowLabel({ kind: "SALARY_CYCLES", cycles: 0, start: "2026-08-24", end: "2026-11-15" })).toContain("3 bulan kalender");
}));

propTest("cycle-dates pins the original cases", property(gen.constant(0), () => {
  expect(inclusiveEnd("2026-09-25")).toBe("2026-09-24");
  expect(cycleRangeLabel({ start: "2026-08-24", end: "2026-09-25" })).toBe("24 Agu 2026 – 24 Sep 2026");
  expect(cycleRangeLabel({ start: "2026-09-25", end: "2026-10-23" })).toBe("25 Sep 2026 – 22 Okt 2026");
  expect(cycleRangeLabel({ start: "2026-10-23", end: null, active: true })).toBe("23 Okt 2026 – berjalan");
  expect(cycleRangeLabel({ start: "2026-10-23", end: "2026-11-16", active: true })).toBe("23 Okt 2026 – berjalan");
  expect(cycleRangeLabel({ start: "2026-10-23", end: "2026-11-23", active: true })).not.toMatch(/Nov/);
  expect(windowLabel({ kind: "SALARY_CYCLES", cycles: 3, start: "2026-08-24", end: "2026-11-15" })).toBe("3 siklus gaji · 24 Agu 2026 – 15 Nov 2026");
  expect(windowLabel({ kind: "SALARY_CYCLES", cycles: 2, start: "2026-09-25", end: "2026-11-15" })).toBe("2 siklus gaji · 25 Sep 2026 – 15 Nov 2026");
  expect(windowLabel({ kind: "CALENDAR_MONTHS", cycles: 0, start: "2026-09-01", end: "2026-11-30" })).toBe("3 bulan kalender · 1 Sep 2026 – 30 Nov 2026");
  expect(windowLabel({})).toBe("3 bulan kalender");
  const period = { start: "2026-09-25", end: "2026-10-23", state: "CLOSED" };
  expect(cycleLabel(period)).toBe(cycleRangeLabel({ start: period.start, end: period.end }));
}));
