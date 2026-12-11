import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { component } from "./support/component.mjs";
import { renderToStaticMarkup } from "react-dom/server";
import React from "react";
import { canUndoResolution, categoryAnswers, inboxView, legacyViewTarget, resolutionSummary, resolvedLine } from "../app/lib/reviewInbox.js";
import { editFormErrors, editPayload, editableFields, editErrorMessage } from "../app/lib/transactionForm.js";

const categories = [
  { id: "c1", name: "Makan", active: true }, { id: "c2", name: "Transport", active: true },
  { id: "c3", name: "Belanja", active: true }, { id: "c4", name: "Tagihan", active: true }, { id: "c5", name: "Lama", active: false },
];

const viewGen = gen.oneOf(gen.constant("actions"), gen.constant("email"), gen.constant("history"), gen.constant(null), gen.constant("transaction"));

propTest("old view links move to Keluarga Sumber otomatis and inbox view falls back to transactions", property(viewGen, gen.oneOf(gen.constant("?view=history"), gen.constant("?view=transactions"), gen.constant(""), gen.constant("?view=actions")), (view, search) => {
  if (view === "actions") expect(legacyViewTarget(view)).toBe("/household?tab=sumber#tindakan");
  else if (view === "email") expect(legacyViewTarget(view)).toBe("/household?tab=sumber#email-masuk-terakhir");
  else expect(legacyViewTarget(view)).toBeNull();
  expect(inboxView(search)).toBe(search === "?view=history" ? "history" : "transactions");
})
  .example(["actions", "?view=history"])
  .example(["email", "?view=transactions"])
  .example(["history", ""])
  .example([null, "?view=actions"]));

propTest("old ?view=actions and ?view=email links move to Keluarga > Sumber otomatis", property(gen.constant(0), () => {
  expect(legacyViewTarget("actions")).toBe("/household?tab=sumber#tindakan");
  expect(legacyViewTarget("email")).toBe("/household?tab=sumber#email-masuk-terakhir");
  expect(legacyViewTarget("history")).toBeNull();
  expect(legacyViewTarget(null)).toBeNull();
  expect(inboxView("?view=history")).toBe("history");
  expect(inboxView("?view=transactions")).toBe("transactions");
  expect(inboxView("")).toBe("transactions");
}));

const suggestedGen = gen.record({
  id: gen.constantFrom("c1", "c2", "c3", "c4", "c5", "missing"),
  name: gen.constantFrom("Makan", "Transport", "Belanja", "Tagihan", "Lama"),
  count: gen.int({ min: 0, max: 9 }),
  reason: gen.constantFrom("MERCHANT_HISTORY", "HOUSEHOLD_RECENT"),
});

propTest("category answers: top three ranked, sering dipakai only on merchant history, the rest behind Kategori lain", property(gen.array(suggestedGen, { maxLength: 6 }), (suggested) => {
  const { answers, others } = categoryAnswers({ suggestedCategories: suggested }, categories);
  expect(answers.length).toBeLessThanOrEqual(3);
  const activeIds = new Set(categories.filter(item => item.active !== false).map(item => item.id));
  expect(answers.every(item => activeIds.has(item.id))).toBe(true);
  expect(others.every(item => activeIds.has(item.id))).toBe(true);
  expect(answers.map(item => item.id)).toEqual(suggested.filter(item => activeIds.has(item.id)).slice(0, 3).map(item => item.id));
  const expectedOften = suggested.filter(item => activeIds.has(item.id)).slice(0, 3);
  answers.forEach((item, index) => {
    expect(item.often).toBe(index === 0 && expectedOften[index].reason === "MERCHANT_HISTORY");
  });
  for (const other of others) {
    expect(answers.some(item => item.id === other.id)).toBe(false);
  }
})
  .example([[{ id: "c2", name: "Transport", count: 4, reason: "MERCHANT_HISTORY" }, { id: "c1", name: "Makan", count: 2, reason: "MERCHANT_HISTORY" }, { id: "c3", name: "Belanja", count: 1, reason: "HOUSEHOLD_RECENT" }, { id: "c4", name: "Tagihan", count: 1, reason: "HOUSEHOLD_RECENT" }]]));

propTest("category answers pins the original cases", property(gen.constant(0), () => {
  const item = { suggestedCategories: [
    { id: "c2", name: "Transport", count: 4, reason: "MERCHANT_HISTORY" }, { id: "c1", name: "Makan", count: 2, reason: "MERCHANT_HISTORY" },
    { id: "c3", name: "Belanja", count: 1, reason: "HOUSEHOLD_RECENT" }, { id: "c4", name: "Tagihan", count: 1, reason: "HOUSEHOLD_RECENT" },
  ] };
  const { answers, others } = categoryAnswers(item, categories);
  expect(answers.map(a => a.id)).toEqual(["c2", "c1", "c3"]);
  expect(answers.map(a => a.often)).toEqual([true, false, false]);
  expect(others.map(o => o.id)).toEqual(["c4"]);
  const fill = categoryAnswers({ suggestedCategories: [{ id: "c1", name: "Makan", count: 5, reason: "HOUSEHOLD_RECENT" }] }, categories);
  expect(fill.answers[0].often).toBe(false);
  expect(categoryAnswers({}, categories).answers).toEqual([]);
}));

propTest("an expense card renders ready answers, a Kategori lain disclosure and Ingat untuk", property(gen.constant(0), () => {
  const ReviewCards = component("app/components/ReviewCards.js").default;
  const html = renderToStaticMarkup(React.createElement(ReviewCards, {
    items: [{ id: "t1", type: "EXPENSE", amount: "25000", transactionAt: "2026-11-20T07:20:00Z", merchantName: "Grab", sourceType: "BANK_EMAIL", reason: "AMBIGUOUS_CATEGORY", missingFacts: ["category"], allowedActions: ["CONFIRM_REVIEW", "IGNORE"], presentation: "DECISION",
      suggestedCategories: [{ id: "c2", name: "Transport", count: 4, reason: "MERCHANT_HISTORY" }, { id: "c1", name: "Makan", count: 2, reason: "MERCHANT_HISTORY" }] }],
    categories, accounts: [], wealthAccounts: [], busy: {}, action() {},
  }));
  expect(html).toMatch(/Masuk kategori apa\?/);
  expect(html).toMatch(/<button[^>]*class="answer top"[^>]*>Transport<small>sering dipakai<\/small>/);
  expect(html).toMatch(/>Makan<\/button>/);
  expect(html).toMatch(/Kategori lain…/);
  expect(html).toMatch(/Ingat untuk Grab/);
  expect(html).not.toMatch(/<select name="categoryId"/);
}));

propTest("a card with no suggestions still offers Kategori lain, and no memory option without a merchant", property(gen.constant(0), () => {
  const ReviewCards = component("app/components/ReviewCards.js").default;
  const html = renderToStaticMarkup(React.createElement(ReviewCards, {
    items: [{ id: "t2", type: "EXPENSE", amount: "1000", transactionAt: "2026-11-20T07:20:00Z", description: "Warung", missingFacts: ["category"], allowedActions: ["CONFIRM_REVIEW", "IGNORE"], presentation: "DECISION" }],
    categories, accounts: [], wealthAccounts: [], busy: {}, action() {},
  }));
  expect(html).toMatch(/Kategori lain…/);
  expect(html).not.toMatch(/sering dipakai/);
}));

propTest("inline confirmation line: label, amount and what happened, with Urungkan calling reopen", property(gen.constant(0), () => {
  const item = { id: "t1", merchantName: "Grab", amount: "25000" };
  expect(resolvedLine({ ...item, type: "EXPENSE", reviewItemId: "ri1" }, "confirm", { categoryId: "c2" }, categories)).toEqual({ id: "t1", reopenId: "ri1", transactionId: "t1", canUndo: true, label: "Grab", amount: "25000", summary: "→ Transport" });
  const tx = { id: "t1", type: "EXPENSE", reviewItemId: "ri1" };
  expect(canUndoResolution(tx, "confirm", {})).toBe(true);
  expect(canUndoResolution({ ...tx, reviewItemId: undefined }, "confirm", {})).toBe(false);
  expect(canUndoResolution({ ...tx, type: "TRANSFER" }, "confirm", {})).toBe(false);
  for (const name of ["merge", "classify-transfer", "reject"]) expect(canUndoResolution(tx, name, {})).toBe(false);
  const canonical = { id: "ri9", subjectType: "cycle_residual_case" };
  for (const action of ["IGNORE", "LEAVE_UNALLOCATED", "SET_WEALTH_ACCOUNT", "SET_FINANCIAL_EMAIL_ENTITIES"]) expect(canUndoResolution(canonical, "resolve", { action })).toBe(true);
  for (const action of ["PRIMARY_SALARY", "ORDINARY_INCOME", "ALLOCATE_RETAINED_BALANCE", "MERGE_EXISTING"]) expect(canUndoResolution(canonical, "resolve", { action })).toBe(false);
  expect(canUndoResolution({ ...canonical, presentation: "NOTICE" }, "resolve", { action: "IGNORE" })).toBe(false);
  expect(resolvedLine(canonical, "resolve", { action: "IGNORE" }).transactionId).toBeNull();
  expect(resolutionSummary("reject", null, categories)).toBe("diabaikan");
  expect(resolutionSummary("classify-transfer", { classification: "OWN_ACCOUNT" })).toBe("rekening sendiri");
  expect(resolutionSummary("resolve", { action: "IGNORE" })).toBe("diabaikan");
}));

propTest("undo eligibility follows the subject and action rules", property(
  gen.record({
    subjectType: gen.oneOf(gen.constant(null), gen.constant("cycle_residual_case")),
    presentation: gen.oneOf(gen.constant(undefined), gen.constant("NOTICE"), gen.constant("DECISION")),
    reviewItemId: gen.option(gen.constant("ri1")),
    type: gen.constantFrom("EXPENSE", "INCOME", "REFUND", "TRANSFER", "UNCLASSIFIED"),
  }),
  gen.constantFrom("confirm", "resolve", "merge", "reject", "classify-transfer"),
  gen.record({
    action: gen.oneOf(gen.constant(undefined), gen.constantFrom("IGNORE", "LEAVE_UNALLOCATED", "SET_WEALTH_ACCOUNT", "SET_FINANCIAL_EMAIL_ENTITIES", "PRIMARY_SALARY", "ORDINARY_INCOME", "ALLOCATE_RETAINED_BALANCE", "MERGE_EXISTING")),
    classification: gen.constantFrom("OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "EXPENSE", "IGNORE"),
    categoryId: gen.oneOf(gen.constant(undefined), gen.constant("c2"), gen.constant("missing")),
  }),
  (item, name, body) => {
    const subject = { id: "x1", ...item };
    const result = canUndoResolution(subject, name, body);
    expect(typeof result).toBe("boolean");
    if (item.presentation === "NOTICE") expect(result).toBe(false);
    else if (item.subjectType) expect(result).toBe(name === "resolve" && ["IGNORE", "LEAVE_UNALLOCATED", "SET_WEALTH_ACCOUNT", "SET_FINANCIAL_EMAIL_ENTITIES"].includes(body.action));
    else expect(result).toBe(name === "confirm" && Boolean(item.reviewItemId) && ["EXPENSE", "INCOME", "REFUND"].includes(item.type));
    const summary = resolutionSummary(name, body, categories);
    expect(typeof summary).toBe("string");
    expect(summary.length).toBeGreaterThan(0);
  },
));

const txGen = gen.record({
  id: gen.constant("x"),
  type: gen.constantFrom("EXPENSE", "TRANSFER", "INCOME"),
  merchantName: gen.constantFrom("QRIS GRAB*1234", ""),
  counterpartyName: gen.constant("QRIS GRAB*1234"),
  description: gen.constant("d"),
  note: gen.constant(null),
  factsEditable: gen.bool(),
});

const patchGen = gen.record({
  merchantName: gen.oneOf(gen.constant("  Grab   Ride "), gen.constant("QRIS GRAB*1234"), gen.constant(""), gen.constant("a".repeat(161))),
  description: gen.constant("d"),
  note: gen.constant(""),
});

propTest("Tempat · Ubah: merchantName is sent only when it changes and only for non-transfers", property(txGen, patchGen, (txValue, patch) => {
  const fields = editableFields(txValue);
  expect(fields.place).toBe(txValue.type !== "TRANSFER");
  expect(fields.category).toBe(txValue.type !== "TRANSFER");
  expect(fields.description).toBe(true);
  const payload = editPayload(txValue, patch);
  if (txValue.type === "TRANSFER") {
    expect(payload.merchantName).toBeUndefined();
  } else {
    const place = String(patch.merchantName || "").trim().replace(/\s+/g, " ");
    if (place && place !== (txValue.merchantName || "")) expect(payload.merchantName).toBe(place);
    else expect(payload.merchantName).toBeUndefined();
  }
  expect(editErrorMessage(409, { code: "TRANSFER_FIELD_LOCKED" })).toMatch(/tempat/);
})
  .example([{ id: "x", type: "EXPENSE", merchantName: "QRIS GRAB*1234", counterpartyName: "QRIS GRAB*1234", description: "d", note: null, factsEditable: false }, { merchantName: "  Grab   Ride ", description: "d", note: "" }]));

propTest("Tempat Ubah pins the original cases", property(gen.constant(0), () => {
  const tx = { id: "x", type: "EXPENSE", merchantName: "QRIS GRAB*1234", counterpartyName: "QRIS GRAB*1234", description: "d", note: null };
  expect(editableFields(tx).place).toBe(true);
  expect(editableFields({ type: "TRANSFER" }).place).toBe(false);
  expect(editPayload(tx, { merchantName: "  Grab   Ride ", description: "d", note: "" })).toEqual({ merchantName: "Grab Ride" });
  expect(editPayload(tx, { merchantName: "QRIS GRAB*1234", description: "d", note: "" })).toEqual({});
  expect(editPayload(tx, { merchantName: "", description: "d", note: "" })).toEqual({});
  expect(editPayload({ ...tx, type: "TRANSFER" }, { merchantName: "X", description: "d", note: "" })).toEqual({});
  expect(editFormErrors({ merchantName: "a".repeat(161), description: "d" }, tx).merchantName).toBeTruthy();
  expect(editErrorMessage(409, { code: "TRANSFER_FIELD_LOCKED" })).toMatch(/tempat/);
}));
