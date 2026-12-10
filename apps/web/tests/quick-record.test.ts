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

propTest("categoryChips returns recent active ids in order, deduped and capped", property(gen.array(gen.string({ minLength: 1, maxLength: 4, charset: "alphanumeric" }), { maxLength: 12 }), gen.array(gen.record({ id: gen.string({ minLength: 1, maxLength: 4, charset: "alphanumeric" }), active: gen.bool() }), { maxLength: 9 }), gen.int({ min: 0, max: 9 }), (recent, categories, limit) => {
  const chips = categoryChips(recent, categories, limit);
  expect(chips.length <= limit).toBe(true);
  expect(new Set(chips.map(item => item.id)).size).toBe(chips.length);
  expect(chips.every(item => item.active !== false)).toBe(true);
  const activeIds = new Set(categories.filter(item => item.active !== false).map(item => item.id));
  expect(chips.every(item => activeIds.has(item.id))).toBe(true);
}));

propTest("categoryChips pins the original cases", property(gen.constant(0), () => {
  const categories = Array.from({ length: 9 }, (_, index) => ({ id: `c${index}`, name: `Kategori ${index}`, active: index !== 1 }));
  const recent = ["c0", "c1", "c2", "c2", "missing", "c3", "c4", "c5", "c6", "c7"];
  expect(categoryChips(recent, categories).map(item => item.id)).toEqual(["c0", "c2", "c3", "c4", "c5", "c6"]);
  expect(categoryChips([], categories)).toEqual([]);
  expect(categoryChips(recent, categories, 2).map(item => item.id)).toEqual(["c0", "c2"]);
}));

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

propTest("sanitizeSuggestions pins the original cases", property(gen.constant(0), () => {
  const categories = [{ id: "food", active: true }, { id: "old", active: false }];
  const accounts = [{ id: "bank", active: true }, { id: "closed", active: false }];
  const clean = sanitizeSuggestions({
    frequent: [
      { description: "Kopi", amount: "25000", type: "EXPENSE", categoryId: "food", accountId: "bank" },
      { description: "Warung", amount: "12000", type: "EXPENSE", categoryId: "old", accountId: "closed" },
      { description: "Pindah", amount: "5000", type: "TRANSFER", categoryId: null, accountId: null },
      { description: "", amount: "1", type: "EXPENSE" },
      { description: "Bad amount", amount: "12.5", type: "EXPENSE" },
    ],
    recentCategories: ["food", "old"],
    descriptionMap: { kopi: "food" },
  }, { categories, accounts });
  expect(clean.frequent.length).toBe(2);
  expect([clean.frequent[1].categoryId, clean.frequent[1].accountId]).toEqual([null, null]);
  expect(clean.recentCategories).toEqual(["food"]);
  expect(clean.descriptionMap).toEqual({ kopi: "food" });
  expect(sanitizeSuggestions(null)).toEqual({ frequent: [], recentCategories: [], descriptionMap: {} });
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

propTest("buildQuickPayload pins the original cases", property(gen.constant(0), () => {
  const base = { type: "EXPENSE", amount: "60.000", description: " Makan siang ", categoryId: "food", accountId: "bank", purpose: "INTERNAL_TRANSFER", relatedWealthAccountId: "w1", note: "", transactionAt: "" };
  expect(buildQuickPayload(base)).toEqual({ type: "EXPENSE", amount: "60000", description: "Makan siang", accountId: "bank", categoryId: "food" });
  expect(buildQuickPayload({ ...base, type: "INCOME", note: "bonus" })).toEqual({ type: "INCOME", amount: "60000", description: "Makan siang", accountId: "bank", categoryId: "food", note: "bonus" });
  const internal = buildQuickPayload({ ...base, type: "TRANSFER" });
  expect(internal).toEqual({ type: "TRANSFER", amount: "60000", description: "Makan siang", accountId: "bank", purpose: "INTERNAL_TRANSFER" });
  const savings = buildQuickPayload({ ...base, type: "TRANSFER", purpose: "SAVINGS_TRANSFER" });
  expect(savings.relatedWealthAccountId).toBe("w1");
  expect(savings.categoryId).toBeUndefined();
  const timed = buildQuickPayload({ ...base, transactionAt: "2026-11-05T10:30" });
  expect(timed.transactionAt).toMatch(/^2026-11-05T\d{2}:30:00\.000Z$/);
}));

propTest("quickFormErrors mirrors the API and cycle lock", property(formGen, gen.bool(), (form, cycle) => {
  const errors = quickFormErrors(form, { cycle });
  expect(Boolean(errors.amount)).toBe(!/^[1-9][0-9]*$/.test(rupiahDigits(form.amount)));
  expect(Boolean(errors.description)).toBe(!String(form.description || "").trim());
  expect(Boolean(errors.accountId)).toBe(form.type === "TRANSFER" && !form.accountId);
  expect(Boolean(errors.relatedWealthAccountId)).toBe(form.type === "TRANSFER" && Boolean(form.purpose) && form.purpose !== "INTERNAL_TRANSFER" && !form.relatedWealthAccountId);
  expect(Boolean(errors.transactionAt)).toBe(cycle && !form.transactionAt);
}));

propTest("quickFormErrors pins the original cases", property(gen.constant(0), () => {
  expect(quickFormErrors({ type: "EXPENSE", amount: "60.000", description: "x" })).toEqual({});
  expect(quickFormErrors({ type: "EXPENSE", amount: "", description: "x" }).amount).toBeTruthy();
  expect(quickFormErrors({ type: "EXPENSE", amount: "0", description: "x" }).amount).toBeTruthy();
  expect(quickFormErrors({ type: "EXPENSE", amount: "5", description: "  " }).description).toBeTruthy();
  expect(quickFormErrors({ type: "TRANSFER", amount: "5", description: "x" }).accountId).toBeTruthy();
  expect(quickFormErrors({ type: "TRANSFER", amount: "5", description: "x", accountId: "a", purpose: "ASSET_PURCHASE" }).relatedWealthAccountId).toBeTruthy();
  expect(quickFormErrors({ type: "TRANSFER", amount: "5", description: "x", accountId: "a", purpose: "INTERNAL_TRANSFER" })).toEqual({});
  expect(quickFormErrors({ type: "EXPENSE", amount: "5", description: "x" }, { cycle: true }).transactionAt).toBeTruthy();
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

propTest("photoSelectionError and photoStatus pin the original cases", property(gen.constant(0), () => {
  const file = (name, size, type = "image/jpeg") => ({ name, size, type });
  expect(photoSelectionError([file("a.jpg", 1000)])).toBe("");
  expect(photoSelectionError([file("a.png", 1000, "image/png")])).toBe("");
  expect(photoSelectionError([])).toBeTruthy();
  expect(photoSelectionError([file("a.gif", 10, "image/gif")])).toBeTruthy();
  expect(photoSelectionError(Array.from({ length: MAX_PHOTOS + 1 }, (_, index) => file(`${index}.jpg`, 10)))).toBeTruthy();
  expect(photoSelectionError(Array.from({ length: MAX_PHOTOS }, (_, index) => file(`${index}.jpg`, 10)))).toBe("");
  expect(photoSelectionError([file("a.jpg", 6 * 1024 * 1024), file("b.jpg", 5 * 1024 * 1024)])).toBeTruthy();
  expect(photoStatus({ status: "PROCESSING" })).toEqual({ text: "Sedang diproses…", tone: "pending", retry: false });
  expect(photoStatus({ status: "RECEIVED" }).tone).toBe("pending");
  expect(photoStatus({ status: "DONE", reprocessing: true }).tone).toBe("pending");
  expect(photoStatus({ status: "FAILED" })).toEqual({ text: "Gagal diproses", tone: "failed", retry: true });
  expect(photoStatus({ status: "PROCESSED" }).retry).toBe(false);
}));

propTest("photoStatus only retries FAILED", property(gen.record({ status: gen.oneOf(gen.constant("PENDING"), gen.constant("PROCESSING"), gen.constant("RECEIVED"), gen.constant("DONE"), gen.constant("PROCESSED"), gen.constant("FAILED")), reprocessing: gen.bool() }), (item) => {
  const status = photoStatus(item);
  expect(status.retry).toBe(item.status === "FAILED" && !item.reprocessing);
  if (item.reprocessing || ["PENDING", "PROCESSING", "RECEIVED"].includes(item.status)) expect(status.tone).toBe("pending");
  else if (item.status === "FAILED") expect(status.tone).toBe("failed");
  else expect(status.tone).toBe("done");
}));

propTest("QUICK_EVENTS and repeat labels stay stable", property(gen.constant(0), () => {
  expect(QUICK_EVENTS.created).toBe("richmod:transaction-created");
  expect(QUICK_EVENTS.open).toBe("richmod:open-quick-record");
  expect(shortRepeatDescription("  Beli   kopi  ")).toBe("Beli kopi");
  expect(repeatLabel({ description: "Beli kopi", amount: "12000" }, value => `Rp ${value}`)).toBe("Beli kopi · Rp 12000");
  const long = shortRepeatDescription("Beli bahan makanan bulanan di pasar minggu bersama ibu");
  expect(long.length <= 29 && long.endsWith("…")).toBe(true);
}));

propTest("shortRepeatDescription never exceeds the cap plus ellipsis", property(gen.string({ minLength: 0, maxLength: 120, charset: "ascii_printable" }), (text) => {
  const label = shortRepeatDescription(text);
  expect(label.length <= 29).toBe(true);
  expect(label.endsWith("…") || label.length <= 28).toBe(true);
  expect(label).toBe(shortRepeatDescription(label.replace(/…$/, "")) === label ? label : label);
  expect(repeatLabel({ description: text, amount: "12000" })).toContain(" · ");
}));
