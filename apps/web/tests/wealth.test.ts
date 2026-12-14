import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { amountTone } from "../app/lib/format.js";
import { wealthSnapshotPayload } from "../app/lib/wealthSnapshot.js";

const signed = gen.int({ min: -100000000, max: 100000000 }).map(value => String(value));
const zeroish = gen.constantFrom("0", "0.00", "-0", "+0", "0.5", null, undefined, "", "abc", "1e3");

propTest("amountTone is neutral exactly for zero or unreadable amounts", property(gen.oneOf(signed, zeroish), gen.bool(), (value, liability) => {
  let amount: bigint | null = 0n;
  try {
    amount = BigInt(String(value ?? "0").trim().split(".")[0] || "0");
  } catch {
    amount = null;
  }
  const expected = amount === null || amount === 0n ? "" : liability || amount < 0n ? "negative" : "positive";
  expect(amountTone(value, liability)).toBe(expected);
}));

const pad2 = (value: number) => String(value).padStart(2, "0");

const idrAmount = gen.oneOf(
  gen.constantFrom("0", "1", "007", "0018500", "18.500", "1.250.000", " 7", "12345678901234567890", "99999999999999999999", "123456789012345678901", "54.5", "1e3", "-5", "", "abc"),
  gen.int({ min: 0, max: 999999999 }).map(String),
  gen.int({ min: 0, max: 999 }).map(value => `0${String(value).padStart(3, "0")}`),
  gen.int({ min: 1000, max: 99999999 }).map(value => {
    const digits = String(value);
    return `${digits.slice(0, -3)}.${digits.slice(-3)}`;
  })
);

const jakartaLocal = gen.oneOf(
  gen.constantFrom("2026-12-14T00:00", "2026-12-31T23:59", "2027-01-01T00:00", "2028-02-29T00:00", "2028-02-28T23:59", "2026-06-30T23:59"),
  gen.record({
    year: gen.int({ min: 2000, max: 2035 }),
    month: gen.int({ min: 1, max: 12 }),
    day: gen.int({ min: 1, max: 28 }),
    hour: gen.int({ min: 0, max: 23 }),
    minute: gen.int({ min: 0, max: 59 })
  }).map(parts => `${parts.year}-${pad2(parts.month)}-${pad2(parts.day)}T${pad2(parts.hour)}:${pad2(parts.minute)}`)
);

const noteText = gen.oneOf(gen.constantFrom("", " ", "  "), gen.string({ maxLength: 8, charset: "ascii_printable" }));

propTest("wealth snapshot keeps exact amounts and Jakarta time", property(
  idrAmount, idrAmount, idrAmount,
  gen.bool(), gen.bool(), gen.bool(),
  noteText, noteText, noteText,
  gen.option(gen.constantFrom("obs-1", "obs-2")),
  gen.option(gen.constantFrom("a1", "a2", "a3")),
  jakartaLocal,
  (v1, v2, v3, act1, act2, act3, n1, n2, n3, observationId, resolvedId, local) => {
    const accounts = [{ id: "a1", active: act1 }, { id: "a2", active: act2 }, { id: "a3", active: act3 }];
    const observation = observationId === null ? null : { id: observationId, resolvedWealthAccountId: resolvedId };
    const typed = [v1, v2, v3], notes = [n1, n2, n3];
    const typedById = new Map(accounts.map((account, index) => [account.id, typed[index]]));
    const notesById = new Map(accounts.map((account, index) => [account.id, notes[index]]));
    const form = new FormData();
    accounts.forEach(account => {
      form.append(`value-${account.id}`, typedById.get(account.id));
      form.append(`note-${account.id}`, notesById.get(account.id));
    });
    form.append("observedAt", local);
    const payload = wealthSnapshotPayload(accounts, observation, form);
    const active = accounts.filter(account => account.active !== false);
    expect(payload.items.length, "snapshot-items-are-active-accounts-only").toBe(active.length);
    expect(payload.items.map(item => item.wealthAccountId), "snapshot-item-order-follows-accounts").toEqual(active.map(account => account.id));
    active.forEach(account => {
      const item = payload.items.find(candidate => candidate.wealthAccountId === account.id);
      expect(item.valueIdr, "snapshot-amount-exact-string").toBe(typedById.get(account.id));
      if (/^[0-9]+$/.test(typedById.get(account.id))) {
        expect(BigInt(item.valueIdr), "snapshot-amount-integer-exact").toBe(BigInt(typedById.get(account.id)));
      }
      const note = notesById.get(account.id);
      expect(item.note, "snapshot-empty-note-is-null").toBe(note === "" ? null : note);
      expect(item.source, "snapshot-source-document-when-resolved").toBe(observation?.resolvedWealthAccountId === account.id ? "DOCUMENT" : "MANUAL");
    });
    expect(payload.observationId, "snapshot-observation-id-or-null").toBe(observation?.id || null);
    expect(payload.observedAt, "snapshot-observed-at-rfc3339").toBe(`${local}:00+07:00`);
    const parsed = new Date(payload.observedAt);
    expect(Number.isNaN(parsed.getTime()), "snapshot-observed-at-parses").toBe(false);
    const wall = Object.fromEntries(new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Jakarta", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(parsed).map(part => [part.type, part.value]));
    expect(`${wall.year}-${wall.month}-${wall.day}T${wall.hour}:${wall.minute}`, "snapshot-jakarta-wall-time-round-trip").toBe(local);
  })
  .example(["12345678901234567890", "18.500", "007", true, false, true, "", " ", "catatan", null, "a2", "2028-02-29T00:00"]));

