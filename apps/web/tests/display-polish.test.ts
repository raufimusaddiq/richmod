import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { dateTime, displayDate, minusSign, money } from "../app/lib/format.js";
import { snapshotSourceLabel } from "../app/lib/labels.js";
import { metaFor, notFoundMeta, routeMeta, siteMeta } from "../app/lib/siteMeta.js";

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"];
const APP_ROUTES = ["transactions", "analytics", "wealth", "documents", "household", "settings", "inbox", "admin", "login", "invite"];

function groupThousands(absValue) {
  return String(absValue).replace(/\B(?=(\d{3})+(?!\d))/g, ".");
}

function oracleMoney(value) {
  if (value == null) return "Rp 0";
  const raw = String(value).trim().split(".")[0] || "0";
  if (!/^[+-]?\d+$/.test(raw)) return "Rp0";
  const amount = BigInt(raw);
  const sign = amount < 0n ? "−Rp " : "Rp ";
  return `${sign}${groupThousands(amount < 0n ? -amount : amount)}`;
}

const dateParts = gen.tuple(gen.int({ min: 2024, max: 2028 }), gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 }));
const isoDay = ([year, month, day]) => `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
const labelDay = ([, month, day]) => `${day} ${MONTHS[month - 1]}`;

propTest("displayDate renders a date-only string as its Jakarta calendar day", property(dateParts, ([year, month, day]) => {
  const value = isoDay([year, month, day]);
  expect(displayDate(value)).toBe(`${labelDay([year, month, day])} ${year}`);
}));

propTest("displayDate rolls a late UTC instant into the next Jakarta day", property(dateParts, gen.int({ min: 17, max: 23 }), ([year, month, day], hourUtc) => {
  const base = isoDay([year, month, day]);
  const next = new Date(Date.parse(`${base}T00:00:00Z`) + 86400000);
  const nextParts = [next.getUTCFullYear(), next.getUTCMonth() + 1, next.getUTCDate()];
  const value = `${base}T${String(hourUtc).padStart(2, "0")}:30:00Z`;
  expect(displayDate(value)).toBe(`${labelDay(nextParts)} ${nextParts[0]}`);
}));

propTest("displayDate degrades empty and invalid input to a dash", property(gen.constantFrom("", "bukan tanggal", "2026-13-40"), (value) => {
  expect(displayDate(value)).toBe("—");
}));

propTest("dateTime degrades only empty input to a dash", property(gen.constant(0), () => {
  expect(dateTime("")).toBe("—");
  expect(dateTime(null)).toBe("—");
  expect(dateTime("bukan tanggal")).toBe("Invalid Date");
}));

propTest("dateTime keeps the dotted Jakarta clock format", property(dateParts, gen.int({ min: 0, max: 16 }), gen.int({ min: 0, max: 59 }), ([year, month, day], hourUtc, minute) => {
  const jakarta = new Date(Date.parse(`${isoDay([year, month, day])}T00:00:00Z`) + (hourUtc + 7) * 3600000 + minute * 60000);
  const value = `${isoDay([year, month, day])}T${String(hourUtc).padStart(2, "0")}:${String(minute).padStart(2, "0")}:00Z`;
  const expected = `${jakarta.getUTCDate()} ${MONTHS[jakarta.getUTCMonth()]} ${jakarta.getUTCFullYear()}, ${String(jakarta.getUTCHours()).padStart(2, "0")}.${String(jakarta.getUTCMinutes()).padStart(2, "0")}`;
  expect(dateTime(value)).toBe(expected);
}));

propTest("display-polish pins the original date cases", property(gen.constant(0), () => {
  expect(displayDate("2026-10-22")).toBe("22 Okt 2026");
  expect(displayDate("2026-10-22T14:53:00+07:00")).toBe("22 Okt 2026");
  expect(displayDate("2026-10-22T17:30:00Z")).toBe("23 Okt 2026");
  expect(displayDate("")).toBe("—");
  expect(displayDate("bukan tanggal")).toBe("—");
  expect(dateTime("2026-10-22T14:53:00+07:00")).toBe("22 Okt 2026, 14.53");
  expect(displayDate("2026-12-31")).toBe("31 Des 2026");
}));

propTest("money formats integer and decimal strings with the real formatter", property(gen.oneOf(
  gen.int({ min: -999999999, max: 999999999 }).map(value => String(value)),
  gen.int({ min: -999999, max: 999999 }).map(value => `${value}.99`),
  gen.int({ min: -999999, max: 999999 }).map(value => `${value}.00`),
), (value) => {
  expect(money(value).replace(/\s/g, " ")).toBe(oracleMoney(value));
}));

propTest("money matches the oracle on edge inputs", property(gen.constantFrom(null, "abc", "", "0", "-0", "45000.99", "-1500.50", "1e3"), (value) => {
  expect(money(value).replace(/\s/g, " ")).toBe(oracleMoney(value));
}));

propTest("minusSign only rewrites a leading hyphen", property(gen.string({ maxLength: 12, charset: "ascii_printable" }), (text) => {
  const expected = text.startsWith("-") ? `−${text.slice(1)}` : text;
  expect(minusSign(text)).toBe(expected);
}));

propTest("money pins the original cases", property(gen.constant(0), () => {
  const norm = value => money(value).replace(/\s/g, " ");
  expect(norm("45000")).toBe("Rp 45.000");
  expect(norm("45000.00")).toBe("Rp 45.000");
  expect(norm("45000.99")).toBe("Rp 45.000");
  expect(norm("-1500.50")).toBe("−Rp 1.500");
  expect(norm(null)).toBe("Rp 0");
  expect(norm("abc")).toBe("Rp0");
}));

propTest("not-found metadata is its own Indonesian copy", property(gen.constant(0), () => {
  expect(notFoundMeta.title).toBe("Halaman tidak ditemukan · Richmod");
  expect(notFoundMeta.description.length > 0).toBe(true);
  expect(metaFor("/definitely-missing")).toBeNull();
}));

propTest("every app route sets its own title and description", property(gen.constantFrom(...APP_ROUTES), (route) => {
  const entry = routeMeta[`/${route}`];
  expect(entry.title).toMatch(/ · Richmod$/);
  expect(entry.description.length > 0).toBe(true);
  expect(entry.title).not.toBe(siteMeta.title);
}));

propTest("route titles are unique and transactions keeps its exact title", property(gen.constant(0), () => {
  const titles = new Map();
  for (const route of APP_ROUTES) {
    const { title } = routeMeta[`/${route}`];
    titles.set(title, route);
  }
  expect(titles.size).toBe(10);
  expect(routeMeta["/transactions"].title).toBe("Transaksi · Richmod");
  expect(metaFor("/")).toEqual({ title: siteMeta.title, description: siteMeta.description });
  expect(metaFor("/transactions").title).toBe("Transaksi · Richmod");
}));

propTest("snapshot source labels cover exactly the schema values", property(gen.constant(0), () => {
  expect(Object.keys(snapshotSourceLabel).sort()).toEqual(["DOCUMENT", "MANUAL", "SYSTEM"]);
  expect(Object.values(snapshotSourceLabel).every(value => value.length > 0)).toBe(true);
}));
