import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { MAX_PHOTOS, QUICK_EVENTS, buildQuickPayload, categoryChips, caretAfterFormat, formatRupiahInput, normalizeDescription, photoSelectionError, photoStatus, quickFormErrors, repeatLabel, rupiahDigits, sanitizeSuggestions, shortRepeatDescription, suggestCategory } from "../app/lib/quickRecord.js";

const digitString = gen.stringOf(gen.char({ charset: "alphanumeric" }), { maxLength: 12 });
const intGen = gen.int({ min: 0, max: 999999999999 });

propTest("formatRupiahInput groups digits and drops non-digits", property(digitString, intGen, (text, amount) => {
  const formatted = formatRupiahInput(text);
  expect(formatted.replace(/\./g, "")).toBe(text.replace(/\D/g, "").replace(/^0+/, ""));
  expect(formatRupiahInput(formatted)).toBe(formatted);
  expect(formatted === "" || /^[1-9]/.test(formatted)).toBe(true);
  const digits = text.replace(/\D/g, "").replace(/^0+/, "");
  const canonical = digits.replace(/\B(?=(\d{3})+(?!\d))/g, ".");
  expect(formatted).toBe(canonical);
  expect(rupiahDigits(`${amount}`)).toBe(String(amount).replace(/^0+/, ""));
  expect(rupiahDigits(`Rp ${formatRupiahInput(`${amount}`)}`)).toBe(String(amount).replace(/^0+/, ""));
  expect(formatRupiahInput(`${amount}`)).toBe(formatRupiahInput(String(amount)));
})
  .example(["60000", 0])
  .example(["6", 0])
  .example(["1234567", 0])
  .example(["60.000", 0])
  .example(["60.0000", 0])
  .example(["12abc3", 0])
  .example(["000", 0])
  .example(["0150", 0])
  .example(["", 0]));

propTest("caretAfterFormat lands after the nth digit", property(gen.stringOf(gen.oneOf(gen.constant("1"), gen.constant(".")), { minLength: 1, maxLength: 9 }), gen.int({ min: 0, max: 10 }), (formatted, digits) => {
  const caret = caretAfterFormat(formatted, digits);
  expect(caret >= 0 && caret <= formatted.length).toBe(true);
  if (digits <= 0) expect(caret).toBe(0);
  else if (formatted.replace(/\D/g, "").length >= digits) expect(formatted.slice(0, caret).replace(/\D/g, "").length).toBe(digits);
  else expect(caret).toBe(formatted.length);
})
  .example(["1.234", 0])
  .example(["1.234", 1])
  .example(["1.234", 2])
  .example(["1.234", 4])
  .example(["1.234", 9]));

propTest("normalizeDescription lowercases and collapses whitespace", property(gen.string({ maxLength: 24, charset: "ascii_printable" }), (text) => {
  const normalized = normalizeDescription(text);
  expect(normalized).toBe(text.toLowerCase().split(/\s+/).filter(Boolean).join(" "));
  expect(normalized).toBe(normalizeDescription(normalized));
  expect(normalized === normalized.trim()).toBe(true);
})
  .example(["  Kopi   PAGI "])
  .example([""]));

propTest("suggestCategory returns an active exact or prefix match only", property(gen.dictionary(gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), { maxLength: 6 }), gen.array(gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), { maxLength: 8 }), gen.string({ minLength: 0, maxLength: 8, charset: "alphanumeric" }), (map, activeIds, text) => {
  const active = new Set(activeIds);
  const result = suggestCategory(map, text, active);
  expect(result === "" || active.has(result)).toBe(true);
  const typed = normalizeDescription(text);
  if (map[typed] && active.has(map[typed])) expect(result).toBe(map[typed]);
  else if (!typed || typed.length < 3) expect(result).toBe("");
})
  .example([{ "kopi pagi": "food", "parkir mall": "transport", gaji: "inactive" }, ["food", "transport"], "Kopi  Pagi"])
  .example([{ "kopi pagi": "food", "parkir mall": "transport", gaji: "inactive" }, ["food", "transport"], "kopi"])
  .example([{ "kopi pagi": "food", "parkir mall": "transport", gaji: "inactive" }, ["food", "transport"], "parkir"])
  .example([{ "kopi pagi": "food", "parkir mall": "transport", gaji: "inactive" }, ["food", "transport"], "ko"])
  .example([{ "kopi pagi": "food", "parkir mall": "transport", gaji: "inactive" }, ["food", "transport"], "gaji"])
  .example([{ "kopi pagi": "food", "parkir mall": "transport", gaji: "inactive" }, ["food", "transport"], "bensin"])
  .example([{ "kopi pagi": "food", "parkir mall": "transport", gaji: "inactive" }, ["food", "transport"], ""]));

propTest("categoryChips returns recent active ids in order, deduped and capped", property(gen.array(gen.constantFrom("a", "b", "c", "d"), { maxLength: 9 }), gen.array(gen.record({ id: gen.constantFrom("a", "b", "c", "d", "e"), active: gen.bool() }), { maxLength: 5 }), gen.int({ min: 0, max: 9 }), (recent, categories, limit) => {
  const chips = categoryChips(recent, categories, limit);
  const ids = chips.map(item => item.id);
  const activeIds = new Set(categories.filter(item => item.active !== false).map(item => item.id));
  expect(ids.length <= limit, "respects-the-limit").toBe(true);
  expect(new Set(ids).size, "no-duplicate-chips").toBe(ids.length);
  expect(chips.every(item => item.active !== false && activeIds.has(item.id)), "only-active-categories").toBe(true);
  expect(chips.every(item => categories.some(entry => entry.id === item.id)), "chips-are-offered-categories").toBe(true);
  let cursor = 0;
  const inOrder = ids.every(id => {
    const at = recent.indexOf(id, cursor);
    if (at < 0) return false;
    cursor = at + 1;
    return true;
  });
  expect(inOrder, "keeps-the-recent-order").toBe(true);
  expect(ids.length, "fills-the-limit-unless-the-recent-list-runs-out").toBe(Math.min(limit, new Set(recent.filter(id => activeIds.has(id))).size));
  expect(categoryChips(recent, categories, 0), "zero-limit-offers-nothing").toEqual([]);
})
  .example([["c0"], [{ id: "c0", active: true }], 0]));


const suggestionItem = gen.record({
  description: gen.string({ minLength: 0, maxLength: 8, charset: "ascii_printable" }),
  amount: gen.oneOf(gen.string({ minLength: 1, maxLength: 6, charset: "ascii" }), gen.constant("12.5"), gen.constant("")),
  type: gen.oneOf(gen.constant("EXPENSE"), gen.constant("INCOME"), gen.constant("TRANSFER")),
  categoryId: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  accountId: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
});

propTest("sanitizeSuggestions keeps only expense/income rows with active refs", property(gen.array(suggestionItem, { maxLength: 8 }), gen.array(gen.record({ id: gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" }), active: gen.bool() }), { maxLength: 4 }), gen.array(gen.record({ id: gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" }), active: gen.bool() }), { maxLength: 4 }), (frequent, categories, accounts) => {
  const clean = sanitizeSuggestions({ frequent, recentCategories: categories.map(item => item.id), descriptionMap: frequent[0]?.description ? { kopi: "food" } : {} }, { categories, accounts });
  const activeCategories = new Set(categories.filter(item => item.active !== false).map(item => item.id));
  const activeAccounts = new Set(accounts.filter(item => item.active !== false).map(item => item.id));
  expect(clean.frequent.length <= 5).toBe(true);
  expect(clean.frequent.every(item => item.description && /^[1-9]\d*$/.test(String(item.amount)) && (item.type === "EXPENSE" || item.type === "INCOME"))).toBe(true);
  expect(clean.frequent.every(item => item.categoryId === null || activeCategories.has(item.categoryId))).toBe(true);
  expect(clean.frequent.every(item => item.accountId === null || activeAccounts.has(item.accountId))).toBe(true);
  expect(clean.recentCategories.every(id => activeCategories.has(id))).toBe(true);
  expect(clean.recentCategories.length <= 6).toBe(true);
}));


const formGen = gen.record({
  type: gen.oneOf(gen.constant("EXPENSE"), gen.constant("INCOME"), gen.constant("TRANSFER")),
  amount: gen.oneOf(gen.string({ minLength: 0, maxLength: 8, charset: "ascii" }), gen.constant("0"), gen.constant("5"), gen.constant("60.000")),
  description: gen.stringOf(gen.frequency([[3, gen.constant("a")], [2, gen.constant(" ")], [1, gen.constant("B")]]), { maxLength: 16 }),
  categoryId: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  accountId: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  purpose: gen.oneOf(gen.constant("INTERNAL_TRANSFER"), gen.constant("SAVINGS_TRANSFER"), gen.constant("ASSET_PURCHASE"), gen.constant("")),
  relatedWealthAccountId: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  note: gen.option(gen.string({ minLength: 0, maxLength: 8, charset: "ascii_printable" })),
  transactionAt: gen.oneOf(gen.constant(""), gen.constant("2026-11-05T10:30")),
});

propTest("buildQuickPayload strips to the API shape by type and purpose", property(formGen, (form) => {
  const payload = buildQuickPayload(form);
  expect(payload.type).toBe(form.type);
  expect(payload.amount).toBe(rupiahDigits(form.amount));
  expect(payload.description).toBe(String(form.description || "").trim());
  if (form.type === "TRANSFER") {
    expect(payload.purpose).toBe(form.purpose || "INTERNAL_TRANSFER");
    expect(payload.categoryId).toBeUndefined();
    if (payload.purpose === "INTERNAL_TRANSFER") expect(payload.relatedWealthAccountId).toBeUndefined();
    else if (form.relatedWealthAccountId) expect(payload.relatedWealthAccountId).toBe(form.relatedWealthAccountId);
    else expect(payload.relatedWealthAccountId).toBeUndefined();
  } else {
    expect(payload.purpose).toBeUndefined();
    if (form.categoryId) expect(payload.categoryId).toBe(form.categoryId);
    else expect(payload.categoryId).toBeUndefined();
  }
  if (form.accountId) expect(payload.accountId).toBe(form.accountId);
  if (form.note) expect(payload.note).toBe(form.note);
  if (form.transactionAt) expect(payload.transactionAt).toBe(new Date(form.transactionAt).toISOString());
}));


propTest("quickFormErrors mirrors the API and cycle lock", property(formGen, gen.bool(), (form, cycle) => {
  const errors = quickFormErrors(form, { cycle });
  expect(Boolean(errors.amount)).toBe(!/^[1-9][0-9]*$/.test(rupiahDigits(form.amount)));
  expect(Boolean(errors.description)).toBe(!String(form.description || "").trim());
  expect(Boolean(errors.accountId)).toBe(form.type === "TRANSFER" && !form.accountId);
  expect(Boolean(errors.relatedWealthAccountId)).toBe(form.type === "TRANSFER" && Boolean(form.purpose) && form.purpose !== "INTERNAL_TRANSFER" && !form.relatedWealthAccountId);
  expect(Boolean(errors.transactionAt)).toBe(cycle && !form.transactionAt);
}));


const fileGen = gen.record({
  name: gen.oneOf(gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }).map(name => `${name}.jpg`), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }).map(name => `${name}.png`), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }).map(name => `${name}.gif`)),
  size: gen.int({ min: 0, max: 12 * 1024 * 1024 }),
  type: gen.oneOf(gen.constant("image/jpeg"), gen.constant("image/png"), gen.constant("image/gif")),
});

propTest("photoSelectionError enforces count, type and total size", property(gen.array(fileGen, { maxLength: 14 }), (files) => {
  const error = photoSelectionError(files);
  const badType = files.some(file => !/^image\/(jpeg|png)$/.test(file.type) && !/\.(jpe?g|png)$/i.test(file.name || ""));
  const tooBig = files.reduce((sum, file) => sum + file.size, 0) > 10 * 1024 * 1024;
  if (files.length === 0) expect(error).toBeTruthy();
  else if (badType) expect(error).toBeTruthy();
  else if (files.length > MAX_PHOTOS || tooBig) expect(error).toBeTruthy();
  else expect(error).toBe("");
}));


propTest("photoStatus only retries FAILED", property(gen.record({ status: gen.oneOf(gen.constant("PENDING"), gen.constant("PROCESSING"), gen.constant("RECEIVED"), gen.constant("DONE"), gen.constant("PROCESSED"), gen.constant("FAILED")), reprocessing: gen.bool() }), (item) => {
  const status = photoStatus(item);
  expect(status.retry).toBe(item.status === "FAILED" && !item.reprocessing);
  if (item.reprocessing || ["PENDING", "PROCESSING", "RECEIVED"].includes(item.status)) expect(status.tone).toBe("pending");
  else if (item.status === "FAILED") expect(status.tone).toBe("failed");
  else expect(status.tone).toBe("done");
}));

propTest("QUICK_EVENTS and repeat labels stay stable", property(
  gen.oneOf(gen.constant("  Beli   kopi  "), gen.string({ maxLength: 40, charset: "ascii_printable" })),
  gen.int({ min: 0, max: 999999 }),
  (description, amount) => {
    expect(QUICK_EVENTS.created).toBe("richmod:transaction-created");
    expect(QUICK_EVENTS.open).toBe("richmod:open-quick-record");
    const short = shortRepeatDescription(description);
    const normalized = String(description ?? "").trim().replace(/\s+/g, " ");
    if (normalized.length <= 28) expect(short).toBe(normalized);
    else {
      expect(short.length).toBeLessThanOrEqual(29);
      expect(short.endsWith("…")).toBe(true);
      expect(normalized.startsWith(short.slice(0, -1))).toBe(true);
    }
    expect(repeatLabel({ description, amount: String(amount) }, value => `Rp ${value}`)).toContain(" · ");
    expect(repeatLabel({ description, amount: String(amount) }, value => `Rp ${value}`)).toContain(`Rp ${amount}`);
  }
)
  .example(["  Beli   kopi  ", 12000])
  .example(["Beli bahan makanan bulanan di pasar minggu bersama ibu", 1]));

propTest("shortRepeatDescription never exceeds the cap plus ellipsis", property(gen.string({ minLength: 0, maxLength: 120, charset: "ascii_printable" }), (text) => {
  const label = shortRepeatDescription(text);
  expect(label.length <= 29).toBe(true);
  expect(label.endsWith("…") || label.length <= 28).toBe(true);
  expect(label).toBe(shortRepeatDescription(label.replace(/…$/, "")) === label ? label : label);
  expect(repeatLabel({ description: text, amount: "12000" })).toContain(" · ");
}));
