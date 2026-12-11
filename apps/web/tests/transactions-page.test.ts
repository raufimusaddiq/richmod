import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { auditActionLabel, auditActionText, actorText, evidenceTypeText } from "../app/lib/labels.js";
import { VOID_CONFIRM_MESSAGE, canVoidTransaction, mergeSummary, reverseMergeConfirmMessage, reverseMergeFailure, voidFailure, createErrorMessage, createFormErrors, dateRangeError, hasActiveFilters, isScopedToTransaction, listSearch, normalizeAmount, transactionsErrorMessage, trapTarget, activeFilterCount, pageLabel, pageSize, resultCountLabel, canEditTransaction, editErrorMessage, editFormErrors, editInitialValues, editOptionsReady, editPayload, editSelectOptions, editableFields, editDateBounds } from "../app/lib/transactionForm.js";
import { money } from "../app/lib/format.js";
import { ratioLabel } from "../app/lib/cycleReview.js";
import { duration, percent, ms } from "../app/lib/adminFormat.js";

const FILTER_KEYS = ["q", "from", "to", "type", "categoryId", "memberId", "status", "accountId", "source", "merchantId", "cycle", "review"];
const pad = value => String(value).padStart(2, "0");
const dayString = (year, month, day) => `${year}-${pad(month)}-${pad(day)}`;
const addDays = (dateValue, days) => {
  const date = new Date(`${dateValue}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
};

const dateGen = gen.record({
  year: gen.int({ min: 2024, max: 2030 }),
  month: gen.int({ min: 1, max: 12 }),
  day: gen.int({ min: 1, max: 28 }),
  delta: gen.int({ min: -60, max: 60 }),
});

propTest("trapTarget cycles Tab and Shift+Tab inside the dialog", property(gen.array(gen.string({ minLength: 1, maxLength: 3, charset: "alphanumeric" }), { minLength: 1, maxLength: 5 }), gen.int({ min: -1, max: 5 }), gen.bool(), (rawItems, index, shift) => {
  const items = [...new Set(rawItems)];
  if (items.length === 0) return;
  const active = index < 0 ? "outside" : items[index % items.length];
  const result = trapTarget(items, active, shift, "dialog");
  const pos = items.indexOf(active);
  if (shift && (pos === 0 || pos === -1)) expect(result).toBe(items[items.length - 1]);
  else if (!shift && (pos === items.length - 1 || pos === -1)) expect(result).toBe(items[0]);
  else expect(result).toBeNull();
}).example([["a", "b", "c"], 2, false]));

propTest("focus trap pins the original cases", property(gen.constant(0), () => {
  const [a, b, c] = ["a", "b", "c"], dialog = "dialog", items = [a, b, c];
  expect(trapTarget(items, c, false, dialog)).toBe(a);
  expect(trapTarget(items, a, true, dialog)).toBe(c);
  expect(trapTarget(items, dialog, true, dialog)).toBe(c);
  expect(trapTarget(items, "outside", false, dialog)).toBe(a);
  expect(trapTarget(items, b, false, dialog)).toBeNull();
  expect(trapTarget(items, b, true, dialog)).toBeNull();
  expect(trapTarget([], "x", false, dialog)).toBe(dialog);
}));

propTest("an inverted date range is caught before the request, in Indonesian", property(dateGen, (value) => {
  const from = dayString(value.year, value.month, value.day);
  const to = addDays(from, value.delta);
  const message = dateRangeError(from, to);
  if (value.delta < 0) expect(message).toMatch(/tidak boleh setelah/);
  else expect(message).toBe("");
  expect(dateRangeError("", to)).toBe("");
  expect(dateRangeError(from, "")).toBe("");
  expect(dateRangeError("bad", to)).toBe("");
}).example([{ year: 2026, month: 11, day: 10, delta: -300 }]));

propTest("API errors are mapped to Indonesian copy and never shown raw", property(gen.int({ min: 400, max: 599 }), gen.string({ maxLength: 24, charset: "ascii_printable" }), (status, raw) => {
  const message = transactionsErrorMessage(status, { error: raw });
  expect(message).not.toBe(raw);
  expect(/from date|amount must/.test(message)).toBe(false);
  expect(message.length).toBeGreaterThan(0);
  expect(createErrorMessage(status, { error: raw })).not.toBe(raw);
  expect(createErrorMessage(status, { error: raw })).not.toMatch(/amount/);
}).example([400, "from date must not be after to date"]));

propTest("API error copy pins the original cases", property(gen.constant(0), () => {
  const raw = "from date must not be after to date";
  expect(transactionsErrorMessage(400, { error: raw })).not.toMatch(/from date/);
  expect(transactionsErrorMessage(400, { error: raw })).toMatch(/Dari/);
  expect(transactionsErrorMessage(400, { error: "limit must be between 1 and 250" })).toBe("Filter tidak valid. Periksa kembali filter lalu coba lagi.");
  expect(transactionsErrorMessage(500, { error: "boom" })).toBe("Transaksi belum dapat dimuat. Coba lagi.");
  expect(transactionsErrorMessage(401, { error: "x" })).toBe("Sesi berakhir atau akses ditolak. Masuk kembali.");
  expect(createErrorMessage(422, { error: "amount must be positive" })).not.toMatch(/amount/);
  expect(createErrorMessage(500, { error: "boom" })).toMatch(/belum dapat disimpan/);
}));

const searchGen = gen.record({
  q: gen.option(gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" })),
  type: gen.option(gen.constantFrom("EXPENSE", "INCOME", "TRANSFER")),
  open: gen.bool(),
  id: gen.bool(),
  limit: gen.option(gen.constantFrom("1", "20", "50", "abc", "0")),
  cursor: gen.bool(),
  extra: gen.constantFrom("sort=x", "from=2026-01-01", "cycle=2026-08-26"),
});

function buildSearch(spec) {
  const query = new URLSearchParams();
  if (spec.q != null) query.set("q", spec.q);
  if (spec.type != null) query.set("type", spec.type);
  if (spec.open) query.set("open", "abc");
  if (spec.id) query.set("id", "abc");
  if (spec.limit != null) query.set("limit", spec.limit);
  if (spec.cursor) query.set("cursor", "abc");
  query.set(...spec.extra.split("="));
  return `?${query}`;
}

propTest("a failed load keeps the visible results and offers a filter reset", property(searchGen, (spec) => {
  const search = buildSearch(spec);
  const params = new URLSearchParams(search);
  const expectedCount = FILTER_KEYS.filter(key => params.get(key)).length;
  expect(hasActiveFilters(search)).toBe(expectedCount > 0);
  expect(activeFilterCount(search)).toBe(expectedCount);
  expect(isScopedToTransaction(search)).toBe(spec.id);
  const listed = listSearch(search);
  const listedParams = new URLSearchParams(listed);
  expect(listedParams.has("open")).toBe(false);
  if (params.has("limit")) expect(listedParams.get("limit")).toBe(params.get("limit"));
  else expect(listedParams.get("limit")).toBe("50");
}).example([{ q: "grab", type: null, open: false, id: false, limit: "50", cursor: false, extra: "sort=x" }]));

propTest("filter and scope pins the original cases", property(gen.constant(0), () => {
  expect(hasActiveFilters("?q=grab&limit=50")).toBe(true);
  expect(hasActiveFilters("?limit=50&cursor=abc")).toBe(false);
  expect(listSearch("?id=abc&q=grab")).toBe("?id=abc&q=grab&limit=50");
  expect(listSearch("?limit=20")).toBe("?limit=20");
  expect(isScopedToTransaction("?id=abc")).toBe(true);
  expect(isScopedToTransaction("?q=x")).toBe(false);
  expect(isScopedToTransaction("?open=abc")).toBe(false);
  expect(listSearch("?open=abc&limit=50")).toBe("?limit=50");
  expect(listSearch("?id=abc&open=abc")).toBe("?id=abc&limit=50");
  expect(hasActiveFilters("?open=abc&limit=50")).toBe(false);
  expect(activeFilterCount("?limit=50&cursor=x")).toBe(0);
  expect(activeFilterCount("?q=grab&type=EXPENSE&limit=50")).toBe(2);
  expect(activeFilterCount("?id=abc")).toBe(0);
  expect(activeFilterCount("?q=grab&type=EXPENSE")).toBe(2);
  expect(hasActiveFilters("?sort=x")).toBe(false);
  expect(activeFilterCount("?sort=x")).toBe(0);
  expect(hasActiveFilters("?open=abc&limit=50&sort=x")).toBe(false);
  for (const key of FILTER_KEYS) {
    expect(hasActiveFilters(`?${key}=1`)).toBe(true);
    expect(activeFilterCount(`?${key}=1`)).toBe(1);
  }
}));

const amountStringGen = gen.oneOf(
  gen.stringOf(gen.char({ charset: "alphanumeric" }), { minLength: 0, maxLength: 12 }),
  gen.string({ minLength: 1, maxLength: 15, charset: "ascii_printable" }),
  gen.constant("25.000"),
  gen.constant("1.250.000"),
  gen.constant("2.5"),
  gen.constant("0"),
  gen.constant(""),
);

propTest("locale-formatted amounts are normalized, malformed ones rejected", property(amountStringGen, (rawAmount) => {
  const normalized = normalizeAmount(rawAmount);
  if (/^[1-9]\d{0,2}(\.\d{3})+$/.test(String(rawAmount).trim())) expect(normalized).toBe(String(rawAmount).trim().replace(/\./g, ""));
  else expect(normalized).toBe(String(rawAmount || "").trim());
  const errors = createFormErrors({ type: "EXPENSE", amount: rawAmount, description: "Kopi" });
  if (/^[1-9][0-9]*$/.test(normalized)) expect(errors.amount).toBeUndefined();
  else expect(errors.amount).toBeTruthy();
}).example(["25.000"]));

propTest("add form validates required fields inline", property(gen.constantFrom("EXPENSE", "INCOME", "TRANSFER"), gen.string({ maxLength: 8, charset: "ascii_printable" }), gen.bool(), gen.bool(), (type, amount, hasAccount, cycle) => {
  const values = { type, amount, description: " ", accountId: hasAccount ? "a1" : "" };
  const errors = createFormErrors(values, { cycle });
  if (!/^[1-9][0-9]*$/.test(normalizeAmount(amount))) expect(errors.amount).toBeTruthy();
  expect(errors.description).toBeTruthy();
  if (type === "TRANSFER" && !hasAccount) expect(errors.accountId).toBeTruthy();
  if (cycle) expect(errors.transactionAt).toBeTruthy();
}).example(["EXPENSE", "", false, false]));

propTest("add form pins the original cases", property(gen.constant(0), () => {
  expect(Object.keys(createFormErrors({ type: "EXPENSE", amount: "", description: " " })).sort()).toEqual(["amount", "description"]);
  expect(createFormErrors({ type: "EXPENSE", amount: "25000", description: "Kopi" })).toEqual({});
  expect(createFormErrors({ type: "EXPENSE", amount: "0", description: "x" }).amount).toBeTruthy();
  expect(createFormErrors({ type: "TRANSFER", amount: "1", description: "x" }).accountId).toBeTruthy();
  expect(createFormErrors({ type: "EXPENSE", amount: "1", description: "x" }, { cycle: true }).transactionAt).toBeTruthy();
  expect(normalizeAmount("25.000")).toBe("25000");
  expect(normalizeAmount("1.250.000")).toBe("1250000");
  expect(normalizeAmount("2.5")).toBe("2.5");
  expect(createFormErrors({ type: "EXPENSE", amount: "25.000", description: "Kopi" })).toEqual({});
  expect(createFormErrors({ type: "EXPENSE", amount: "2.5", description: "x" }).amount).toBeTruthy();
}));

propTest("audit actions show Indonesian labels with a safe fallback", property(gen.stringOf(gen.char({ charset: "alphanumeric" }), { minLength: 2, maxLength: 16 }), (code) => {
  const text = auditActionText(code);
  expect(text.length).toBeGreaterThan(0);
  if (/_/.test(code) || /^[a-z]/.test(code)) expect(text).not.toBe(code);
  expect(/_/.test(text)).toBe(false);
  expect(auditActionText("")).toBe("—");
  expect(auditActionText(undefined)).toBe("—");
}));

propTest("audit and label pins the original cases", property(gen.constant(0), () => {
  for (const code of ["UPDATE_REVIEW_DETAIL", "RESOLVE_REVIEW", "CREATE_FROM_BANK_EMAIL"]) {
    expect(auditActionLabel[code]).toBeTruthy();
    expect(auditActionText(code)).not.toBe(code);
    expect(auditActionText(code)).not.toMatch(/_/);
  }
  expect(auditActionText("SOME_NEW_ACTION")).toBe("Some new action");
  expect(auditActionText("")).toBe("—");
  expect(auditActionText(undefined)).toBe("—");
  expect(auditActionText("CONFIRMED")).toBe("Transaksi dikonfirmasi");
  expect(auditActionText("VOIDED")).toBe("Transaksi diabaikan");
  expect(auditActionLabel.VOID).toBeUndefined();
  for (const code of ["WORKER", "TELEGRAM_CALLBACK", "USER", "SYSTEM", "TELEGRAM"]) expect(actorText(code)).not.toMatch(/[A-Z_]{4,}/);
  expect(evidenceTypeText("MANUAL_ENTRY")).toBe("Input manual");
  expect(evidenceTypeText("SOME_NEW_KIND")).toBe("Some new kind");
  expect(auditActionText("Auto confirm screenshot row")).toBe("Baris tangkapan layar dikonfirmasi otomatis");
  expect(money("-2777998")).toBe("−Rp 2.777.998");
  expect(ratioLabel("-0.165")).toBe("−16,5%");
  expect(percent(1)).toBe("100,0%");
  expect(ms(40800)).toBe("40,8 dtk");
  expect(duration(3660000)).toBe("1 j 1 m");
  expect(duration(8000)).toBe("8 dtk");
  expect(duration(20867600)).toBe("5 j 47 m");
}));

propTest("edit: only live transactions are editable and transfers lock category and account", property(gen.constantFrom("CONFIRMED", "NEEDS_REVIEW", "VOIDED", undefined), gen.bool(), gen.constantFrom("EXPENSE", "INCOME", "TRANSFER"), (status, hasId, type) => {
  expect(canEditTransaction({ id: hasId ? "t" : undefined, status })).toBe(hasId && status === "CONFIRMED");
  const fields = editableFields({ type });
  expect(fields.category).toBe(type !== "TRANSFER");
  expect(fields.account).toBe(type !== "TRANSFER");
  expect(fields.place).toBe(type !== "TRANSFER");
  expect(fields.description).toBe(true);
  expect(fields.note).toBe(true);
}));

propTest("edit gates pin the original cases", property(gen.constant(0), () => {
  for (const status of ["CONFIRMED"]) expect(canEditTransaction({ id: "t", status })).toBe(true);
  expect(canEditTransaction({ id: "t", status: "NEEDS_REVIEW" })).toBe(false);
  expect(canEditTransaction({ id: "t", status: "VOIDED" })).toBe(false);
  expect(canEditTransaction({ status: "CONFIRMED" })).toBe(false);
  expect(editableFields({ type: "TRANSFER" })).toEqual({ category: false, account: false, place: false, description: true, note: true, amount: false, date: false });
  expect(editableFields({ type: "INCOME" }).category).toBe(true);
}));

const editValuesGen = gen.record({
  description: gen.oneOf(gen.constant(""), gen.constant(" "), gen.constant("Kopi"), gen.string({ minLength: 0, maxLength: 12, charset: "ascii_printable" })),
  noteLength: gen.int({ min: 0, max: 2100 }),
  amount: gen.constantFrom("", "0", "5", "25000", "12.000", "2.5"),
  transactionDate: gen.constantFrom("", "2026-09-06", "2999-01-01", "2020-01-01"),
});

propTest("edit: validation rejects blank, overlong and stale facts", property(editValuesGen, gen.oneOf(gen.constant({}), gen.constant({ description: "Lama" }), gen.constant({ description: "Lama", factsEditable: true, amount: "5000", transactionAt: "2026-09-06T08:35:00Z" })), (value, transaction) => {
  const errors = editFormErrors({ description: value.description, note: "x".repeat(value.noteLength), amount: value.amount, transactionDate: value.transactionDate }, transaction);
  const trimmed = String(value.description || "").trim();
  if (!trimmed && trimmed !== String(transaction.description || "")) expect(errors.description).toBeTruthy();
  if (trimmed.length > 500) expect(errors.description).toBeTruthy();
  if (value.noteLength > 2000) expect(errors.note).toBeTruthy();
  if (transaction.factsEditable && !/^[1-9][0-9]*$/.test(normalizeAmount(value.amount))) expect(errors.amount).toBeTruthy();
  if (transaction.factsEditable && value.transactionDate && value.transactionDate > addDays("2026-09-06", 40000)) expect(errors.transactionDate).toBeTruthy();
}));

propTest("edit: validation pins the original cases", property(gen.constant(0), () => {
  expect(editFormErrors({ description: "  " }, { description: "Lama" }).description).toBeTruthy();
  expect(editFormErrors({ description: "x".repeat(501) }).description).toBeTruthy();
  expect(editFormErrors({ description: "ok", note: "x".repeat(2001) }).note).toBeTruthy();
  expect(editFormErrors({ description: "Kopi", note: "" })).toEqual({});
  expect(editFormErrors({ description: "", note: "" }, { description: null })).toEqual({});
  expect(editFormErrors({ description: "", note: "" }, { description: "Lama" }).description).toBeTruthy();
  const own = { type: "EXPENSE", description: "Lama", amount: "5000", transactionAt: "2026-09-06T08:35:00Z", factsEditable: true };
  expect(editFormErrors({ description: "x", amount: "0", transactionDate: "2999-01-01" }, own).amount).toBeTruthy();
  expect(editFormErrors({ description: "x", amount: "5", transactionDate: "2999-01-01" }, own).transactionDate).toBeTruthy();
  expect(editFormErrors({ description: "x", merchantName: "y".repeat(161) }).merchantName).toBeTruthy();
}));

propTest("edit: payload only carries touched changed fields", property(gen.constant(0), () => {
  expect(editPayload({ type: "INCOME", description: null, categoryId: null }, { categoryId: "c1", accountId: "", description: "", note: "" })).toEqual({ categoryId: "c1" });
  expect(editPayload({ type: "EXPENSE", categoryId: "c0", description: "Lama", note: "n" }, { categoryId: "", accountId: "a1", description: " Kopi ", note: " " }, new Set(["categoryId", "accountId", "description", "note"]))).toEqual({ categoryId: null, accountId: "a1", description: "Kopi", note: null });
  expect(editPayload({ type: "EXPENSE", categoryId: "c0", accountId: "a0", description: "Lama", note: null }, { categoryId: "c0", accountId: "a0", description: "Baru", note: "" })).toEqual({ description: "Baru" });
  expect(editPayload({ type: "EXPENSE", description: "Lama" }, { categoryId: "", accountId: "", description: "Lama", note: "" })).toEqual({});
  const own = { type: "EXPENSE", description: "Lama", amount: "5000", transactionAt: "2026-09-06T08:35:00Z", factsEditable: true };
  expect(editPayload(own, { description: "Lama", amount: "12.000", transactionDate: "2026-09-05" })).toEqual({ amount: "12000", transactionDate: "2026-09-05" });
  expect(editPayload(own, { description: "Lama", amount: "5000", transactionDate: "2026-09-06" })).toEqual({});
  expect(editPayload({ ...own, factsEditable: false }, { description: "Lama", amount: "12000", transactionDate: "2026-09-05" })).toEqual({});
  expect(Object.keys(editPayload({ type: "TRANSFER" }, { categoryId: "c", accountId: "a", description: "x", note: "n" })).sort()).toEqual(["description", "note"]);
}));

propTest("edit: untouched fields and unselected selects never wipe category or account", property(gen.constant(0), () => {
  const tx = { type: "EXPENSE", categoryId: "c0", accountId: "a0", merchantName: "Kopi Kenangan", description: "Kopi", note: "pagi" };
  expect(editPayload(tx, { categoryId: "", accountId: "", merchantName: "Kopi Kenangan", description: "Kopi susu", note: "pagi" }, new Set(["description"]))).toEqual({ description: "Kopi susu" });
  expect(editPayload(tx, { categoryId: "", accountId: "", merchantName: "Lain", description: "Baru", note: "" }, new Set())).toEqual({});
  expect(editPayload(tx, { categoryId: "", accountId: "", merchantName: "Kopi Kenangan", description: "Kopi susu", note: "pagi" })).toEqual({ description: "Kopi susu" });
  expect(editPayload(tx, { categoryId: "", accountId: "a0", merchantName: "Kopi Kenangan", description: "Kopi", note: "pagi" }, new Set(["categoryId"]))).toEqual({ categoryId: null });
  expect(editPayload(tx, { categoryId: "c0", accountId: "", merchantName: "Kopi Kenangan", description: "Kopi", note: "pagi" }, { accountId: true })).toEqual({ accountId: null });
  expect(editPayload(tx, { categoryId: "c0", accountId: "a0", merchantName: "Kopi Kenangan", description: "Kopi", note: "pagi" }, ["categoryId", "accountId"])).toEqual({});
  expect(editPayload(tx, { categoryId: "c1", accountId: "a1", merchantName: "Baru", description: "Kopi", note: "sore" }, ["note"])).toEqual({ note: "sore" });
}));

propTest("edit: form waits for category and account option lists and preserves assigned selections", property(gen.constant(0), () => {
  const expense = { id: "t1", type: "EXPENSE", status: "CONFIRMED", categoryId: "c1", categoryName: "Makan", accountId: "a1", accountName: "BCA" };
  const transfer = { id: "t2", type: "TRANSFER", status: "CONFIRMED", description: "Pindah" };
  expect(editOptionsReady(expense, { categoriesLoaded: false, accountsLoaded: false })).toBe(false);
  expect(editOptionsReady(expense, { categoriesLoaded: true, accountsLoaded: false })).toBe(false);
  expect(editOptionsReady(expense, { categoriesLoaded: false, accountsLoaded: true })).toBe(false);
  expect(editOptionsReady(expense, { categoriesLoaded: true, accountsLoaded: true })).toBe(true);
  expect(editOptionsReady(transfer, { categoriesLoaded: false, accountsLoaded: false })).toBe(true);
  expect(editInitialValues(expense)).toEqual({ categoryId: "c1", accountId: "a1", merchantName: "", description: "", note: "", amount: "", transactionDate: "" });
  expect(editSelectOptions([{ id: "c2", name: "Transport", active: true }, { id: "c1", name: "Makan", active: false }], "c1", "Makan").map(item => item.id)).toEqual(["c2", "c1"]);
  expect(editSelectOptions([{ id: "c2", name: "Transport", active: true }], "c1", "Makan").map(item => item.id)).toEqual(["c1", "c2"]);
  const own = { type: "EXPENSE", description: "Lama", amount: "5000", transactionAt: "2026-09-06T08:35:00Z", factsEditable: true };
  expect(editInitialValues(own).transactionDate).toBe("2026-09-06");
  expect(editDateBounds(new Date("2026-09-07T03:00:00Z"))).toEqual({ min: "2025-08-03", max: "2026-09-07" });
}));

propTest("edit options ready follows the editable-fields oracle", property(gen.constantFrom("EXPENSE", "TRANSFER"), gen.bool(), gen.bool(), (type, categoriesLoaded, accountsLoaded) => {
  const fields = editableFields({ type });
  expect(editOptionsReady({ type }, { categoriesLoaded, accountsLoaded })).toBe((!fields.category || categoriesLoaded) && (!fields.account || accountsLoaded));
}));

propTest("edit: errors map to Indonesian and the audit action has a label", property(gen.constant(0), () => {
  expect(editErrorMessage(409, { code: "REVIEW_OPEN" })).toMatch(/tinjauan dulu/);
  expect(editErrorMessage(409, { code: "STALE_EDIT" })).toMatch(/sudah berubah/);
  expect(editErrorMessage(409, { code: "TRANSACTION_VOIDED" })).toMatch(/dibatalkan/);
  expect(editErrorMessage(400, { code: "INVALID_CATEGORY", error: "categoryId must identify" })).not.toMatch(/categoryId/);
  expect(editErrorMessage(500)).toMatch(/Coba lagi/);
  expect(auditActionText("UPDATE_DETAILS")).toBe("Detail transaksi diubah");
}));

propTest("edit error messages never leak the raw server text", property(gen.int({ min: 400, max: 599 }), gen.string({ maxLength: 16, charset: "ascii_printable" }), (status, raw) => {
  const message = editErrorMessage(status, { error: raw });
  expect(message).not.toBe(raw);
  expect(message.length).toBeGreaterThan(0);
}));

propTest("void: the button is offered for CONFIRMED only", property(gen.constantFrom("CONFIRMED", "NEEDS_REVIEW", "VOIDED", undefined), gen.bool(), (status, hasId) => {
  expect(canVoidTransaction({ id: hasId ? "t1" : undefined, status })).toBe(hasId && status === "CONFIRMED");
  expect(canVoidTransaction(null)).toBe(false);
}));

propTest("void: the confirm dialog is danger-styled and says the row leaves the totals but stays in history", property(gen.constant(0), () => {
  expect(VOID_CONFIRM_MESSAGE).toMatch(/keluar dari semua total/);
  expect(VOID_CONFIRM_MESSAGE).toMatch(/tetap tersimpan di riwayat/);
}));

propTest("void: a refused or failed request is never reported as success", property(gen.constant(0), () => {
  const review = voidFailure(409, { code: "REVIEW_OPEN", error: "resolve this transaction through the review endpoint" });
  expect(review.kind).toBe("review");
  expect(review.message).toMatch(/Tinjauan/);
  expect(review.message).not.toMatch(/review endpoint/);
  const merged = voidFailure(409, { code: "MERGE_TARGET", error: "raw server text" });
  expect(merged.kind).toBe("error");
  expect(merged.reload).toBe(true);
  expect(merged.message).toMatch(/penggabungan yang masih aktif/);
  expect(merged.message).toMatch(/Pisahkan penggabungan/);
  expect(merged.message).not.toMatch(/raw server text|MERGE_TARGET/);
  expect(voidFailure(409, { error: "resolve this transaction through the review endpoint" }).kind).not.toBe("review");
  const stale = voidFailure(409, { error: "invalid transaction status transition" });
  expect(stale.kind).toBe("error");
  expect(stale.reload).toBe(true);
  for (const status of [400, 401, 403, 404, 500, 502]) {
    const outcome = voidFailure(status, { error: "boom" });
    expect(outcome.kind).toBe("error");
    expect(outcome.message).not.toMatch(/boom|^Transaksi dibatalkan/);
  }
  expect(voidFailure(500).message).toMatch(/Coba lagi/);
}));

propTest("voidFailure follows the status and code oracle", property(gen.int({ min: 400, max: 599 }), gen.bool(), gen.bool(), (status, reviewOpen, mergeTarget) => {
  const outcome = voidFailure(status, { code: reviewOpen ? "REVIEW_OPEN" : mergeTarget ? "MERGE_TARGET" : "OTHER" });
  if (status === 409 && reviewOpen) {
    expect(outcome.kind).toBe("review");
    expect(outcome.message).toMatch(/Tinjauan/);
  } else if (status === 409 && mergeTarget) {
    expect(outcome.kind).toBe("error");
    expect(outcome.reload).toBe(true);
  } else if (status === 409 || status === 404) {
    expect(outcome.kind).toBe("error");
    if (status === 409) expect(outcome.reload).toBe(true);
    if (status === 404) expect(outcome.reload).toBe(true);
  } else {
    expect(outcome.kind).toBe("error");
    expect(outcome.message).not.toMatch(/^Transaksi dibatalkan/);
  }
}));

propTest("merge: the drawer lists active merges and offers Pisahkan penggabungan behind the confirm dialog", property(gen.constant(0), () => {
  const target = { id: "m1", role: "TARGET", otherLabel: "Kopi dobel", otherAmount: "25000" };
  const source = { id: "m2", role: "SOURCE", otherLabel: "Kopi", otherAmount: "25000" };
  expect(mergeSummary(target, value => `Rp ${value}`)).toMatch(/^Menyerap transaksi duplikat: Kopi dobel · Rp 25000\.$/);
  expect(mergeSummary(source)).toMatch(/^Digabung ke transaksi lain: Kopi · 25000\.$/);
  expect(mergeSummary({ id: "m3", role: "TARGET" })).toMatch(/Transaksi lain/);
  const message = reverseMergeConfirmMessage(target);
  expect(message).toMatch(/kembali ke Tinjauan/);
  expect(message).toMatch(/Tidak ada transaksi yang dihapus/);
}));

propTest("merge summary names the counterpart and role for generated merges", property(gen.constantFrom("TARGET", "SOURCE", "OTHER"), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), gen.stringOf(gen.char({ charset: "alphanumeric" }), { minLength: 1, maxLength: 6 }), (role, labelText, amount) => {
  const summary = mergeSummary({ id: "m", role, otherLabel: labelText, otherAmount: amount });
  expect(summary).toContain(labelText);
  expect(summary).toContain(amount);
  if (role === "TARGET") expect(summary).toMatch(/^Menyerap transaksi duplikat: /);
  else expect(summary).toMatch(/^Digabung ke transaksi lain: /);
  const confirm = reverseMergeConfirmMessage({ id: "m", role, otherLabel: labelText, otherAmount: amount });
  expect(confirm).toMatch(/Tidak ada transaksi yang dihapus/);
}));

propTest("merge: a refused or failed reversal is never reported as success and re-reads when the record moved", property(gen.int({ min: 400, max: 599 }), (status) => {
  const outcome = reverseMergeFailure(status);
  expect(outcome.kind).toBe("error");
  expect(outcome.message).not.toMatch(/^Penggabungan dipisahkan/);
  if (status === 404 || status === 409) expect(outcome.reload).toBe(true);
  else expect(outcome.reload).not.toBe(true);
  if (status >= 500) expect(outcome.message).toMatch(/Coba lagi/);
}));

propTest("every transaction audit action written by Go has an Indonesian label", property(gen.constant(0), () => {
  const codes = ["CREATE", "UPDATE_DETAILS", "LINK_BANK_EMAIL_EVIDENCE", "LINK_RECEIPT_EVIDENCE", "LINK_SCREENSHOT_EVIDENCE", "AUTO_CONFIRM_RECEIPT", "AUTO_CONFIRM_SCREENSHOT_ROW", "CREATE_RECEIPT_REVIEW", "CREATE_SCREENSHOT_REVIEW", "CREATE_FROM_PAYSLIP", "CREATE_FROM_TELEGRAM", "REMEMBER_MERCHANT", "EDIT_TRANSACTION", "CONFIRM_PENDING_BATCH", "REVIEW_DISTINCT_EVENT", "REVIEW_INCOME_CHOICE", "STAGE_EVIDENCE_DISPUTE", "SET_SCREENSHOT_AMOUNT", "REOPEN_LEGACY_UNCATEGORIZED", "ROLLBACK_REOPEN_LEGACY_UNCATEGORIZED"];
  for (const code of codes) expect(auditActionLabel[code]).toBeTruthy();
  expect(auditActionLabel.CORRECT_TRANSACTION_CLASSIFICATION).toBeUndefined();
  expect(auditActionText("Link receipt evidence")).toBe(auditActionLabel.LINK_RECEIPT_EVIDENCE);
}));

propTest("T-30: the results heading shows the real total, not the page size", property(gen.int({ min: 0, max: 500 }), gen.int({ min: 0, max: 100 }), gen.int({ min: 0, max: 500 }), (total, shown, offset) => {
  const label = resultCountLabel(total, shown, offset);
  if (total <= shown) expect(label).toBe(`${total} transaksi`);
  else expect(label).toBe(`${offset + 1}–${offset + shown} dari ${total} transaksi`);
  expect(pageLabel(offset, shown, 50)).toBe(shown ? `Halaman ${Math.floor(offset / 50) + 1} · ${offset + 1}–${offset + shown}` : "");
  expect(resultCountLabel(null, shown, offset)).toBe(`${shown} transaksi`);
}));

propTest("T-30 pins the original cases", property(gen.constant(0), () => {
  expect(resultCountLabel(120, 50, 0)).toBe("1–50 dari 120 transaksi");
  expect(resultCountLabel(120, 50, 50)).toBe("51–100 dari 120 transaksi");
  expect(resultCountLabel(120, 20, 100)).toBe("101–120 dari 120 transaksi");
  expect(resultCountLabel(3, 3, 0)).toBe("3 transaksi");
  expect(resultCountLabel(null, 3, 0)).toBe("3 transaksi");
  expect(resultCountLabel(0, 0, 0)).toBe("0 transaksi");
  expect(pageLabel(50, 50, 50)).toBe("Halaman 2 · 51–100");
  expect(pageLabel(0, 0, 50)).toBe("");
}));

propTest("T-37: the page label and range use the ?limit= page size", property(gen.constantFrom("1", "20", "50", "0", "abc", "-3"), gen.int({ min: 0, max: 200 }), (rawLimit, offset) => {
  const search = `?limit=${rawLimit}`;
  const parsed = Number.parseInt(rawLimit, 10);
  const expectedSize = parsed > 0 ? parsed : 50;
  expect(pageSize(search)).toBe(expectedSize);
  const size = pageSize(search);
  expect(pageLabel(offset, 1, size)).toBe(`Halaman ${Math.floor(offset / size) + 1} · ${offset + 1}–${offset + 1}`);
}).example(["1", 50]));

propTest("T-37 pins the original cases", property(gen.constant(0), () => {
  expect(pageSize("?limit=1")).toBe(1);
  expect(pageSize("?limit=20")).toBe(20);
  expect(pageSize("")).toBe(50);
  expect(pageSize("?limit=0")).toBe(50);
  expect(pageSize("?limit=abc")).toBe(50);
  expect(pageLabel(50, 1, pageSize("?limit=1"))).toBe("Halaman 51 · 51–51");
}));
