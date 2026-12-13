import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { dateTime, displayDate, minusSign, money } from "../app/lib/format.js";
import { snapshotSourceLabel } from "../app/lib/labels.js";
import { metaFor, notFoundMeta, routeMeta, siteMeta } from "../app/lib/siteMeta.js";

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"];
const APP_ROUTES = ["transactions", "analytics", "wealth", "documents", "household", "settings", "inbox", "admin", "login", "invite"];

function moneyFacts(value) {
  if (value == null) return "Rp 0";
  const raw = String(value).trim().split(".")[0] || "0";
  if (!/^[+-]?\d+$/.test(raw)) return "Rp0";
  const amount = BigInt(raw);
  const digits = String(amount < 0n ? -amount : amount);
  const grouped = digits.replace(/\B(?=(\d{3})+(?!\d))/g, ".");
  return amount < 0n ? `−Rp ${grouped}` : `Rp ${grouped}`;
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

propTest("dateTime degrades empty input to a dash", property(gen.oneOf(gen.constant(""), gen.constant(null)), (value) => {
  expect(dateTime(value)).toBe("—");
})
  .example([""])
  .example([null]));

propTest("dateTime keeps the dotted Jakarta clock format", property(dateParts, gen.int({ min: 0, max: 16 }), gen.int({ min: 0, max: 59 }), ([year, month, day], hourUtc, minute) => {
  const jakarta = new Date(Date.parse(`${isoDay([year, month, day])}T00:00:00Z`) + (hourUtc + 7) * 3600000 + minute * 60000);
  const value = `${isoDay([year, month, day])}T${String(hourUtc).padStart(2, "0")}:${String(minute).padStart(2, "0")}:00Z`;
  const expected = `${jakarta.getUTCDate()} ${MONTHS[jakarta.getUTCMonth()]} ${jakarta.getUTCFullYear()}, ${String(jakarta.getUTCHours()).padStart(2, "0")}.${String(jakarta.getUTCMinutes()).padStart(2, "0")}`;
  expect(dateTime(value)).toBe(expected);
}));


propTest("money formats integer and decimal strings with the real formatter", property(gen.oneOf(
  gen.int({ min: -999999999, max: 999999999 }).map(value => String(value)),
  gen.int({ min: -999999, max: 999999 }).map(value => `${value}.99`),
  gen.int({ min: -999999, max: 999999 }).map(value => `${value}.00`),
), (value) => {
  const rendered = money(value).replace(/\s/g, " ");
  expect(rendered).toBe(moneyFacts(value));
  const digits = rendered.replace(/[−Rp ]/g, "").replace(/\./g, "");
  const expectedDigits = String(BigInt(String(value).trim().split(".")[0] || "0") < 0n ? -BigInt(String(value).trim().split(".")[0] || "0") : BigInt(String(value).trim().split(".")[0] || "0"));
  expect(digits).toBe(expectedDigits);
  if (Number(value) < 0) expect(rendered.startsWith("−Rp")).toBe(true);
  else expect(rendered.startsWith("Rp")).toBe(true);
  expect(rendered).toMatch(/^−?Rp ?\d{1,3}(\.\d{3})*$/);
}));

propTest("money degrades edge inputs without leaking NaN or undefined", property(gen.constantFrom(null, "abc", "", "0", "-0", "45000.99", "-1500.50", "1e3"), (value) => {
  const rendered = money(value).replace(/\s/g, " ");
  expect(rendered).toBe(moneyFacts(value));
  expect(rendered).not.toMatch(/NaN|undefined/);
  expect(rendered.length > 0).toBe(true);
}));

propTest("minusSign only rewrites a leading hyphen", property(gen.string({ maxLength: 12, charset: "ascii_printable" }), (text) => {
  const expected = text.startsWith("-") ? `−${text.slice(1)}` : text;
  expect(minusSign(text)).toBe(expected);
}));


const routeIndexGen = gen.int({ min: 0, max: APP_ROUTES.length - 1 });

propTest("every app route sets its own unique title and description", property(routeIndexGen, (index) => {
  const route = APP_ROUTES[index];
  const entry = routeMeta[`/${route}`];
  expect(entry.title).toMatch(/ · Richmod$/);
  expect(entry.description.length > 0).toBe(true);
  expect(entry.title).not.toBe(siteMeta.title);
  const titles = new Map();
  for (const other of APP_ROUTES) titles.set(routeMeta[`/${other}`].title, other);
  expect(titles.size).toBe(APP_ROUTES.length);
  expect(routeMeta["/transactions"].title).toBe("Catatan · Richmod");
  expect(metaFor("/")).toEqual({ title: siteMeta.title, description: siteMeta.description });
  expect(metaFor("/transactions").title).toBe("Catatan · Richmod");
})
  .example([0])
  .example([APP_ROUTES.length - 1]));

propTest("snapshot source labels cover exactly the schema values", property(gen.int({ min: 0, max: 2 }), (index) => {
  const keys = Object.keys(snapshotSourceLabel).sort();
  expect(keys).toEqual(["DOCUMENT", "MANUAL", "SYSTEM"]);
  expect(Object.values(snapshotSourceLabel).every(value => value.length > 0)).toBe(true);
  expect(snapshotSourceLabel[keys[index]].length).toBeGreaterThan(0);
})
  .example([0])
  .example([2]));

propTest("not-found metadata is its own Indonesian copy and unknown paths do not match", property(gen.string({ minLength: 1, maxLength: 12, charset: "alphanumeric" }), (probe) => {
  expect(notFoundMeta.title).toBe("Halaman tidak ditemukan · Richmod");
  expect(notFoundMeta.description.length > 0).toBe(true);
  expect(metaFor(`/__${probe}`)).toBeNull();
})
  .example(["missing"]));
