import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { cycleEntryWindow, missingTransactionHref, withinCycleWindow } from "../app/lib/missingTransaction.js";

const pad = value => String(value).padStart(2, "0");
const dayString = (year, month, day) => `${year}-${pad(month)}-${pad(day)}`;
const addDays = (date, days) => {
  const copy = new Date(date.getTime());
  copy.setUTCDate(copy.getUTCDate() + days);
  return copy;
};
const isoDay = (year, month, day) => dayString(year, month, day);

const calendarGen = gen.record({
  year: gen.int({ min: 2024, max: 2030 }),
  month: gen.int({ min: 1, max: 12 }),
  day: gen.int({ min: 1, max: 28 }),
  delta: gen.int({ min: -40, max: 60 }),
});

propTest("missingTransactionHref carries the residual cycle as an inclusive range", property(calendarGen, (value) => {
  const start = new Date(Date.UTC(value.year, value.month - 1, value.day));
  const end = addDays(start, value.delta);
  const startText = start.toISOString().slice(0, 10);
  const endText = end.toISOString().slice(0, 10);
  const href = missingTransactionHref({ route: "CANONICAL_TRANSACTION_FLOW", cycleStart: startText, cycleEnd: endText });
  const inclusiveEnd = addDays(end, -1).toISOString().slice(0, 10);
  if (value.delta <= 0 || inclusiveEnd < startText) expect(href).toBe("/transactions");
  else expect(href).toBe(`/transactions?record=missing&from=${startText}&to=${inclusiveEnd}`);
}).example([{ year: 2026, month: 8, day: 25, delta: 31 }]));

propTest("missingTransactionHref pins the original cases", property(gen.constant(0), () => {
  expect(missingTransactionHref({ route: "CANONICAL_TRANSACTION_FLOW", cycleStart: "2026-08-25", cycleEnd: "2026-09-25" })).toBe("/transactions?record=missing&from=2026-08-25&to=2026-09-24");
  expect(missingTransactionHref({ route: "CANONICAL_TRANSACTION_FLOW" })).toBe("/transactions");
  expect(missingTransactionHref({ cycleStart: "2026-09-25", cycleEnd: "2026-09-25" })).toBe("/transactions");
  expect(missingTransactionHref({ cycleStart: "bad", cycleEnd: "2026-09-25" })).toBe("/transactions");
  expect(missingTransactionHref(null)).toBe("/transactions");
  expect(missingTransactionHref({ cycleStart: "2026-08-25", cycleEnd: "bad" })).toBe("/transactions");
}));

const windowGen = gen.record({
  year: gen.int({ min: 2024, max: 2030 }),
  month: gen.int({ min: 1, max: 12 }),
  day: gen.int({ min: 1, max: 20 }),
  span: gen.int({ min: 1, max: 40 }),
  hour: gen.int({ min: 0, max: 23 }),
  minute: gen.int({ min: 0, max: 59 }),
  shiftDays: gen.int({ min: -10, max: 50 }),
});

function localMinute(date) {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

propTest("cycleEntryWindow limits and prefills the date to the handed-off cycle", property(windowGen, (value) => {
  const fromDate = new Date(Date.UTC(value.year, value.month - 1, value.day));
  const toDate = addDays(fromDate, value.span - 1);
  const from = fromDate.toISOString().slice(0, 10);
  const to = toDate.toISOString().slice(0, 10);
  const now = new Date(value.year, value.month - 1, value.day, value.hour, value.minute);
  now.setDate(now.getDate() + value.shiftDays);
  const win = cycleEntryWindow(`?record=missing&from=${from}&to=${to}`, now);
  expect(win).not.toBeNull();
  const current = localMinute(now);
  const min = `${from}T00:00`;
  const max = `${to}T23:59`;
  expect(win?.from).toBe(from);
  expect(win?.to).toBe(to);
  expect(win?.min).toBe(min);
  expect(win?.max).toBe(max);
  expect(win?.value).toBe(current >= min && current <= max ? current : `${to}T12:00`);
  expect(withinCycleWindow(win?.value, win)).toBe(true);
}).example([{ year: 2026, month: 9, day: 1, span: 30, hour: 9, minute: 30, shiftDays: 0 }]));

propTest("cycleEntryWindow pins the original cases", property(gen.constant(0), () => {
  const inside = cycleEntryWindow("?record=missing&from=2026-08-25&to=2026-09-24", new Date(2026, 8, 1, 9, 30));
  expect(inside).toEqual({ from: "2026-08-25", to: "2026-09-24", min: "2026-08-25T00:00", max: "2026-09-24T23:59", value: "2026-09-01T09:30" });
  const after = cycleEntryWindow("?record=missing&from=2026-08-25&to=2026-09-24", new Date(2026, 10, 6, 9, 30));
  expect(after?.value).toBe("2026-09-24T12:00");
  expect(cycleEntryWindow("?from=2026-08-25&to=2026-09-24")).toBeNull();
  expect(cycleEntryWindow("?record=missing&from=2026-09-24&to=2026-08-25")).toBeNull();
  expect(cycleEntryWindow("")).toBeNull();
  expect(cycleEntryWindow("?record=missing&from=bad&to=2026-09-24")).toBeNull();
}));

propTest("withinCycleWindow accepts only instants inside the window", property(gen.constantFrom(
  "2026-09-24T23:59",
  "2026-09-25T00:00",
  "2026-08-24T23:59",
  "",
  "2026-08-25T00:00",
  "2026-09-01T09:30",
  "short",
  "2026-09-24T23:59:30",
), (value) => {
  const win = { min: "2026-08-25T00:00", max: "2026-09-24T23:59" };
  const expected = value.length >= 16 && value.slice(0, 16) >= win.min && value.slice(0, 16) <= win.max;
  expect(withinCycleWindow(value, win)).toBe(expected);
  expect(withinCycleWindow(value, null)).toBe(true);
}).example(["2026-09-24T23:59"]));

propTest("cycleEntryWindow and href agree on the handed-off range", property(calendarGen, (value) => {
  const start = new Date(Date.UTC(value.year, value.month - 1, value.day));
  const end = addDays(start, Math.max(1, value.delta));
  const href = missingTransactionHref({ cycleStart: start.toISOString().slice(0, 10), cycleEnd: end.toISOString().slice(0, 10) });
  const params = new URLSearchParams(href.slice(href.indexOf("?")));
  const inclusive = addDays(end, -1).toISOString().slice(0, 10);
  if (inclusive >= start.toISOString().slice(0, 10)) expect(params.get("record")).toBe("missing");
  else expect(href).toBe("/transactions");
  expect(isoDay(value.year, value.month, value.day)).toBe(start.toISOString().slice(0, 10));
}));
