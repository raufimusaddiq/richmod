import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { auditActionLabel, auditActionText, actorText, evidenceTypeText } from "../app/lib/labels.js";
import { VOID_CONFIRM_MESSAGE, canVoidTransaction, mergeSummary, reverseMergeConfirmMessage, reverseMergeFailure, voidFailure, createErrorMessage, dateRangeError, hasActiveFilters, isScopedToTransaction, listSearch, transactionsErrorMessage, trapTarget, pageLabel, pageSize, resultCountLabel, canEditTransaction, editErrorMessage, editFormErrors, editInitialValues, editOptionsReady, editPayload, editSelectOptions, editableFields, editDateBounds } from "../app/lib/transactionForm.js";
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
  expect(isScopedToTransaction(search)).toBe(spec.id);
  const listed = listSearch(search);
  const listedParams = new URLSearchParams(listed);
  expect(listedParams.has("open")).toBe(false);
  if (params.has("limit")) expect(listedParams.get("limit")).toBe(params.get("limit"));
  else expect(listedParams.get("limit")).toBe("50");
}).example([{ q: "grab", type: null, open: false, id: false, limit: "50", cursor: false, extra: "sort=x" }]));


propTest("editable amounts preserve rupiah with or without Indonesian grouping", property(
  gen.int({ min: 1, max: 999999999 }), gen.bool(), (n, grouped) => {
    const tx = { type: "EXPENSE", factsEditable: true, amount: "0" };
    const amount = grouped ? n.toLocaleString("id-ID") : String(n);
    expect(editFormErrors({ amount }, tx).amount).toBeUndefined();
    expect(editPayload(tx, { amount }, ["amount"]).amount).toBe(String(n));
    expect(editFormErrors({ amount: `${amount},5` }, tx).amount).toBeTruthy();
  }
));

propTest("audit actions show Indonesian labels with a safe fallback", property(gen.stringOf(gen.char({ charset: "alphanumeric" }), { minLength: 2, maxLength: 16 }), (code) => {
  const text = auditActionText(code);
  expect(text.length).toBeGreaterThan(0);
  if (/_/.test(code) || /^[a-z]/.test(code)) expect(text).not.toBe(code);
  expect(/_/.test(text)).toBe(false);
  expect(auditActionText("")).toBe("—");
  expect(auditActionText(undefined)).toBe("—");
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
  if (transaction.factsEditable && ["", "0", "2.5"].includes(value.amount)) expect(errors.amount).toBeTruthy();
  if (transaction.factsEditable && value.transactionDate && value.transactionDate > addDays("2026-09-06", 40000)) expect(errors.transactionDate).toBeTruthy();
}));


const editFields = ["categoryId", "accountId", "merchantName", "description", "note", "amount", "transactionDate"];

const editTxGen = gen.record({
  type: gen.constantFrom("EXPENSE", "INCOME", "TRANSFER"),
  categoryId: gen.option(gen.string({ minLength: 1, maxLength: 4, charset: "alphanumeric" })),
  accountId: gen.option(gen.string({ minLength: 1, maxLength: 4, charset: "alphanumeric" })),
  merchantName: gen.option(gen.string({ maxLength: 6, charset: "alphanumeric" })),
  description: gen.option(gen.string({ maxLength: 8, charset: "alphanumeric" })),
  note: gen.option(gen.string({ maxLength: 8, charset: "alphanumeric" })),
  factsEditable: gen.bool(),
  amount: gen.option(gen.constantFrom("5000", "12000")),
  transactionAt: gen.option(gen.constant("2026-09-06T08:35:00Z")),
});

const editFormGen = gen.record({
  categoryId: gen.constantFrom("", "c0", "c1"),
  accountId: gen.constantFrom("", "a0", "a1"),
  merchantName: gen.oneOf(gen.constant(""), gen.string({ maxLength: 6, charset: "alphanumeric" })),
  description: gen.oneOf(gen.constant(""), gen.constant(" "), gen.string({ maxLength: 8, charset: "alphanumeric" })),
  note: gen.oneOf(gen.constant(""), gen.constant(" "), gen.string({ maxLength: 8, charset: "alphanumeric" })),
  amount: gen.constantFrom("", "5000", "12.000"),
  transactionDate: gen.constantFrom("", "2026-09-05", "2026-09-06"),
});

propTest("edit: payload only carries touched changed fields and never wipes untouched ones", property(editTxGen, editFormGen, gen.array(gen.constantFrom(...editFields), { maxLength: 4 }), gen.bool(), (tx, form, touched, explicit) => {
  const payload = editPayload(tx, form, explicit ? touched : undefined);
  const touchedSet = new Set(touched);
  expect(Object.keys(payload).every(key => editFields.includes(key))).toBe(true);
  if (explicit) expect(Object.keys(payload).every(key => touchedSet.has(key))).toBe(true);
  expect(Object.values(payload).every(value => value !== undefined)).toBe(true);
  if (tx.type === "TRANSFER") {
    expect(payload.categoryId).toBeUndefined();
    expect(payload.accountId).toBeUndefined();
  }
  if (payload.description !== undefined) expect(payload.description).toBe(String(form.description || "").trim());
  if (payload.note !== undefined) expect(payload.note).toBe(String(form.note || "").trim() || null);
  if (payload.categoryId !== undefined) expect(payload.categoryId).toBe(form.categoryId || null);
  if (payload.accountId !== undefined) expect(payload.accountId).toBe(form.accountId || null);
  if (explicit) {
    for (const key of editFields) if (!touchedSet.has(key)) expect(payload[key]).toBeUndefined();
  }
})
  .example([{ type: "INCOME", description: null, categoryId: null }, { categoryId: "c1", accountId: "", description: "", note: "" }, ["categoryId"], true])
  .example([{ type: "EXPENSE", categoryId: "c0", description: "Lama", note: "n" }, { categoryId: "", accountId: "a1", description: " Kopi ", note: " " }, ["categoryId", "accountId", "description", "note"], true]));

propTest("edit: form preserves assigned selections and waits for its lists", property(
  gen.constantFrom("EXPENSE", "TRANSFER"),
  gen.bool(),
  gen.bool(),
  gen.option(gen.constantFrom("c1", "c2")),
  gen.option(gen.constantFrom("a1", "a2")),
  (type, categoriesLoaded, accountsLoaded, categoryId, accountId) => {
    const transaction = { id: "t1", type, status: "CONFIRMED", categoryId, categoryName: categoryId ? `Kategori ${categoryId}` : undefined, accountId, accountName: accountId ? `Akun ${accountId}` : undefined };
    const fields = editableFields(transaction);
    expect(editOptionsReady(transaction, { categoriesLoaded, accountsLoaded })).toBe((!fields.category || categoriesLoaded) && (!fields.account || accountsLoaded));
    const values = editInitialValues(transaction);
    expect(values.categoryId).toBe(categoryId || "");
    expect(values.accountId).toBe(accountId || "");
    if (fields.category && categoryId) {
      const options = editSelectOptions([{ id: "other", name: "Lain", active: true }], categoryId, `Kategori ${categoryId}`);
      expect(options.map(item => item.id)).toContain(categoryId);
      expect(options[0].id).toBe(categoryId);
    }
    const own = { type: "EXPENSE", description: "Lama", amount: "5000", transactionAt: "2026-09-06T08:35:00Z", factsEditable: true };
    expect(editInitialValues(own).transactionDate).toBe("2026-09-06");
    expect(editDateBounds(new Date("2026-09-07T03:00:00Z"))).toEqual({ min: "2025-08-03", max: "2026-09-07" });
  }
)
  .example(["EXPENSE", false, true, "c1", "a1"]));

propTest("edit options ready follows the editable-fields facts", property(gen.constantFrom("EXPENSE", "TRANSFER"), gen.bool(), gen.bool(), (type, categoriesLoaded, accountsLoaded) => {
  const fields = editableFields({ type });
  expect(editOptionsReady({ type }, { categoriesLoaded, accountsLoaded })).toBe((!fields.category || categoriesLoaded) && (!fields.account || accountsLoaded));
}));

const EDIT_ERRORS = {
  REVIEW_OPEN: /tinjauan dulu/,
  STALE_EDIT: /sudah berubah/,
  TRANSACTION_VOIDED: /dibatalkan/,
  INVALID_CATEGORY: /Kategori tidak valid/,
  INVALID_AMOUNT: /angka bulat/,
  DATE_IN_FUTURE: /belum terjadi/,
};

propTest("edit error messages map Indonesian copy and never leak the raw server text", property(
  gen.constantFrom(400, 409, 500, 503),
  gen.constantFrom(...Object.keys(EDIT_ERRORS), "OTHER"),
  gen.string({ maxLength: 16, charset: "ascii_printable" }),
  (status, code, raw) => {
    const message = editErrorMessage(status, { code, error: raw });
    expect(message).not.toBe(raw);
    expect(message.length).toBeGreaterThan(0);
    if (status === 409 && EDIT_ERRORS[code]) expect(message).toMatch(EDIT_ERRORS[code]);
    if (code === "INVALID_CATEGORY") expect(message).not.toMatch(/categoryId/);
    if (status >= 500 && !EDIT_ERRORS[code]) expect(message).toMatch(/Coba lagi/);
    expect(auditActionText("UPDATE_DETAILS")).toBe("Detail transaksi diubah");
  }
)
  .example([409, "REVIEW_OPEN", "resolve this"]));

propTest("void: the button is offered for CONFIRMED only", property(gen.constantFrom("CONFIRMED", "NEEDS_REVIEW", "VOIDED", undefined), gen.bool(), (status, hasId) => {
  expect(canVoidTransaction({ id: hasId ? "t1" : undefined, status })).toBe(hasId && status === "CONFIRMED");
  expect(canVoidTransaction(null)).toBe(false);
}));

propTest("voidFailure follows the status and code facts and never leaks server text", property(gen.int({ min: 400, max: 599 }), gen.bool(), gen.bool(), gen.string({ maxLength: 16, charset: "ascii_printable" }), (status, reviewOpen, mergeTarget, raw) => {
  expect(VOID_CONFIRM_MESSAGE).toMatch(/keluar dari semua total/);
  expect(VOID_CONFIRM_MESSAGE).toMatch(/tetap tersimpan di riwayat/);
  const outcome = voidFailure(status, { code: reviewOpen ? "REVIEW_OPEN" : mergeTarget ? "MERGE_TARGET" : "OTHER", error: raw });
  expect(outcome.message).not.toMatch(/boom|raw server text|MERGE_TARGET|review endpoint/);
  if (status === 409 && reviewOpen) {
    expect(outcome.kind).toBe("review");
    expect(outcome.message).toMatch(/Tinjauan/);
  } else if (status === 409 && mergeTarget) {
    expect(outcome.kind).toBe("error");
    expect(outcome.reload).toBe(true);
    expect(outcome.message).toMatch(/penggabungan yang masih aktif/);
    expect(outcome.message).toMatch(/Pisahkan penggabungan/);
  } else if (status === 409 || status === 404) {
    expect(outcome.kind).toBe("error");
    expect(outcome.reload).toBe(true);
  } else {
    expect(outcome.kind).toBe("error");
    expect(outcome.message).not.toMatch(/^Transaksi dibatalkan/);
  }
  if (status >= 500) expect(outcome.message).toMatch(/Coba lagi/);
  expect(VOID_CONFIRM_MESSAGE).toMatch(/keluar dari semua total/);
  expect(VOID_CONFIRM_MESSAGE).toMatch(/tetap tersimpan di riwayat/);
})
  .example([409, true, false, "resolve this transaction through the review endpoint"])
  .example([409, false, true, "raw server text"]));

propTest("merge summary names the counterpart and role for generated merges", property(gen.constantFrom("TARGET", "SOURCE", "OTHER"), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), gen.stringOf(gen.char({ charset: "alphanumeric" }), { minLength: 1, maxLength: 6 }), (role, labelText, amount) => {
  const summary = mergeSummary({ id: "m", role, otherLabel: labelText, otherAmount: amount });
  expect(summary).toContain(labelText);
  expect(summary).toContain(amount);
  if (role === "TARGET") expect(summary).toMatch(/^Menyerap transaksi duplikat: /);
  else expect(summary).toMatch(/^Digabung ke transaksi lain: /);
  expect(mergeSummary({ id: "m3", role: "TARGET" })).toMatch(/Transaksi lain/);
  const confirm = reverseMergeConfirmMessage({ id: "m", role, otherLabel: labelText, otherAmount: amount });
  expect(confirm).toMatch(/Tidak ada transaksi yang dihapus/);
  expect(confirm).toMatch(/kembali ke Tinjauan/);
}));

propTest("merge: a refused or failed reversal is never reported as success and re-reads when the record moved", property(gen.int({ min: 400, max: 599 }), (status) => {
  const outcome = reverseMergeFailure(status);
  expect(outcome.kind).toBe("error");
  expect(outcome.message).not.toMatch(/^Penggabungan dipisahkan/);
  if (status === 404 || status === 409) expect(outcome.reload).toBe(true);
  else expect(outcome.reload).not.toBe(true);
  if (status >= 500) expect(outcome.message).toMatch(/Coba lagi/);
}));

const GO_AUDIT_CODES = ["CREATE", "UPDATE_DETAILS", "LINK_BANK_EMAIL_EVIDENCE", "LINK_RECEIPT_EVIDENCE", "LINK_SCREENSHOT_EVIDENCE", "AUTO_CONFIRM_RECEIPT", "AUTO_CONFIRM_SCREENSHOT_ROW", "CREATE_RECEIPT_REVIEW", "CREATE_SCREENSHOT_REVIEW", "CREATE_FROM_PAYSLIP", "CREATE_FROM_TELEGRAM", "REMEMBER_MERCHANT", "EDIT_TRANSACTION", "CONFIRM_PENDING_BATCH", "REVIEW_DISTINCT_EVENT", "REVIEW_INCOME_CHOICE", "STAGE_EVIDENCE_DISPUTE", "SET_SCREENSHOT_AMOUNT", "REOPEN_LEGACY_UNCATEGORIZED", "ROLLBACK_REOPEN_LEGACY_UNCATEGORIZED"];

propTest("every transaction audit action written by Go has an Indonesian label", property(gen.int({ min: 0, max: GO_AUDIT_CODES.length - 1 }), gen.string({ maxLength: 12, charset: "alphanumeric" }), (index, unknown) => {
  expect(auditActionLabel[GO_AUDIT_CODES[index]]).toBeTruthy();
  for (const code of GO_AUDIT_CODES) expect(auditActionLabel[code]).toBeTruthy();
  expect(auditActionLabel.CORRECT_TRANSACTION_CLASSIFICATION).toBeUndefined();
  expect(auditActionText("Link receipt evidence")).toBe(auditActionLabel.LINK_RECEIPT_EVIDENCE);
  expect(auditActionText(`${unknown}_${index}`).length).toBeGreaterThan(0);
})
  .example([0, "x"]));

propTest("T-30: the results heading shows the real total, not the page size", property(gen.int({ min: 0, max: 500 }), gen.int({ min: 0, max: 100 }), gen.int({ min: 0, max: 500 }), (total, shown, offset) => {
  const label = resultCountLabel(total, shown, offset);
  if (total <= shown) expect(label).toBe(`${total} transaksi`);
  else expect(label).toBe(`${offset + 1}–${offset + shown} dari ${total} transaksi`);
  expect(pageLabel(offset, shown, 50)).toBe(shown ? `Halaman ${Math.floor(offset / 50) + 1} · ${offset + 1}–${offset + shown}` : "");
  expect(resultCountLabel(null, shown, offset)).toBe(`${shown} transaksi`);
}));


propTest("T-37: the page label and range use the ?limit= page size", property(gen.constantFrom("1", "20", "50", "0", "abc", "-3"), gen.int({ min: 0, max: 200 }), (rawLimit, offset) => {
  const search = `?limit=${rawLimit}`;
  const parsed = Number.parseInt(rawLimit, 10);
  const expectedSize = parsed > 0 ? parsed : 50;
  expect(pageSize(search)).toBe(expectedSize);
  const size = pageSize(search);
  expect(pageLabel(offset, 1, size)).toBe(`Halaman ${Math.floor(offset / size) + 1} · ${offset + 1}–${offset + 1}`);
}).example(["1", 50]));
