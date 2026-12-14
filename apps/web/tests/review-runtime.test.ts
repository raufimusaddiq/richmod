import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { component } from "./support/component.mjs";
import { renderToStaticMarkup } from "react-dom/server";
import React from "react";

const TransferCard = component("app/components/review/TransferCard.js").default;
const CanonicalCard = component("app/components/review/CanonicalCard.js").default;
const ReviewCard = component("app/components/review/ReviewCard.js").default;
const ReviewCards = component("app/components/ReviewCards.js").default;

propTest("legacy account replacement asks for the missing classification", property(gen.bool(), (includeInactive) => {
  const wealthAccounts = [{ id: "replacement", name: "Synthetic replacement", active: true, side: "ASSET", usageRole: "INVESTMENT" }];
  if (includeInactive) wealthAccounts.push({ id: "inactive", name: "Synthetic inactive", active: false, side: "ASSET", usageRole: "INVESTMENT" });
  const html = renderToStaticMarkup(React.createElement(TransferCard, {
    item: { id: "synthetic", type: "TRANSFER", missingFacts: ["wealth_account"], knownFacts: {} },
    categories: [], wealthAccounts, action() {},
  }));
  expect(html).toMatch(/select name="classification" required=""/);
  expect(html).toMatch(/value="ASSET_PURCHASE"/);
  expect(html).toMatch(/value="INVESTMENT_ACCOUNT"/);
  expect(html).toMatch(/Synthetic replacement/);
  if (includeInactive) expect(html).not.toMatch(/Synthetic inactive/);
  expect(html).not.toMatch(/Rekening sendiri|Catat sebagai penghasilan/);
})
  .example([true]));

propTest("transfer date residual renders a required date field and blocks finalization", property(gen.bool(), gen.bool(), (hasRelationship, hasDate) => {
  const missingFacts = [...(hasRelationship ? [] : ["transfer_relationship"]), ...(hasDate ? [] : ["transaction_at"])];
  const html = renderToStaticMarkup(React.createElement(TransferCard, {
    item: { id: "synthetic", type: "UNCLASSIFIED", amount: "100", transactionAt: "2026-10-03", missingFacts },
    categories: [], wealthAccounts: [], action() {},
  }));
  if (!hasDate) {
    expect(html).toMatch(/type="date" required=""/);
    expect(html).toMatch(/<button disabled="">Rekening sendiri/);
    expect(html).toMatch(/<button disabled="">Rekening keluarga/);
  }
  expect(html).toMatch(/<button class="danger">Abaikan/);
})
  .example([false, false]));

propTest("recovery offers active compatible replacements without changing classification", property(gen.constantFrom("ASSET_PURCHASE", "INVESTMENT_ACCOUNT"), (classification) => {
  const html = renderToStaticMarkup(React.createElement(ReviewCards, {
    items: [{ id: "synthetic", type: "TRANSFER", missingFacts: ["wealth_account"], knownFacts: { relationship_choice: classification } }],
    categories: [], wealthAccounts: [
      { id: "active", name: "Synthetic replacement", active: true, side: "ASSET", usageRole: "INVESTMENT" },
      { id: "inactive", name: "Synthetic inactive", active: false, side: "ASSET", usageRole: "INVESTMENT" },
      { id: "liability", name: "Synthetic liability", active: true, side: "LIABILITY" },
      { id: "other", name: "Synthetic other", active: true, side: "ASSET", usageRole: "OTHER" },
    ], action() {},
  }));
  expect(html).toMatch(/select name="wealthAccountId" required=""/);
  expect(html).toMatch(/Synthetic replacement/);
  expect(html).not.toMatch(/Synthetic inactive|Synthetic liability|Rekening sendiri|Catat sebagai penghasilan/);
  if (classification === "INVESTMENT_ACCOUNT") expect(html).not.toMatch(/Synthetic other/);
  else expect(html).toMatch(/Synthetic other/);
})
  .example(["ASSET_PURCHASE"])
  .example(["INVESTMENT_ACCOUNT"]));

propTest("incoming screenshot review offers income and internal transfers, never outgoing choices", property(gen.bool(), (withWealth) => {
  const html = renderToStaticMarkup(React.createElement(ReviewCards, {
    items: [{ id: "synthetic", type: "INCOME", reviewType: "TRANSFER_CLASSIFICATION", amount: "100", transactionAt: "2026-10-03", missingFacts: ["transfer_relationship"], allowedActions: ["CLASSIFY_TRANSFER", "OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "IGNORE"] }],
    categories: [], wealthAccounts: withWealth ? [{ id: "w", name: "Investasi", active: true }] : [], action() {},
  }));
  expect(html).toMatch(/Rekening sendiri/);
  expect(html).toMatch(/Rekening keluarga/);
  expect(html).toMatch(/Catat sebagai penghasilan/);
  expect(html).not.toMatch(/Investasi \/ RDN|Beli aset|Catat sebagai pengeluaran/);
})
  .example([false]));

propTest("an acknowledge-only review renders as a notice, not a decision", property(gen.constantFrom("FINANCIAL_EMAIL_FACTS", "WEALTH_OBSERVATION_CONFIRMATION"), gen.bool(), (reviewType, withAccounts) => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType, subjectType: reviewType === "FINANCIAL_EMAIL_FACTS" ? "financial_email_observation" : "wealth_observation", presentation: "NOTICE", amount: "100", allowedActions: ["IGNORE"] },
    categories: [], accounts: [], wealthAccounts: withAccounts ? [{ id: "w", name: "Tabungan", active: true }] : [], action() {},
  }));
  expect(html).toMatch(/>Mengerti</);
  expect(html).toMatch(/Tidak ada yang perlu diputuskan/);
  expect(html).not.toMatch(/FINANCIAL_EMAIL_FACTS|FINANCIAL EMAIL FACTS|Abaikan/);
  expect(html).not.toMatch(/Gunakan akun ini/);
})
  .example(["FINANCIAL_EMAIL_FACTS", false])
  .example(["WEALTH_OBSERVATION_CONFIRMATION", true]));

propTest("a bank email review offers bank fact completion, never document reprocessing", property(gen.constantFrom("DOCUMENT_EXTRACTION_LOW_CONFIDENCE", "BANK_EMAIL_FACTS"), gen.bool(), (reviewType, withEvidence) => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType, subjectType: "source_event", presentation: "DECISION", amount: "100", allowedActions: ["COMPLETE_BANK_FACTS", "IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [], action() {}, evidence: withEvidence ? [{ id: "e1" }] : [],
  }));
  expect(html).toMatch(/Lengkapi detail/);
  expect(html).not.toMatch(/Proses ulang|DOCUMENT_EXTRACTION/);
})
  .example(["DOCUMENT_EXTRACTION_LOW_CONFIDENCE", true]));

propTest("a transfer case with no candidates offers a new transfer with bounded purposes", property(gen.array(gen.constantFrom("INTERNAL_TRANSFER", "SAVINGS_TRANSFER", "ASSET_PURCHASE"), { minLength: 1, maxLength: 2 }), (purposes) => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "TRANSFER_CLASSIFICATION", subjectType: "source_event", presentation: "DECISION", amount: "100", transferCandidates: [], purposeChoices: purposes, allowedActions: ["CONFIRM_NEW_TRANSFER", "IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/select name="purpose" required=""/);
  if (purposes.includes("INTERNAL_TRANSFER")) expect(html).toMatch(/Rekening sendiri/);
  else expect(html).not.toMatch(/Rekening sendiri/);
  expect(html).toMatch(/Ini transfer baru/);
  for (const purpose of purposes) expect(html).toContain(`value="${purpose}"`);
})
  .example([["INTERNAL_TRANSFER", "SAVINGS_TRANSFER"]]));

propTest("choosing the wealth account is the single resolving action", property(gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), gen.int({ min: 1000, max: 999999 }).map(String), (institution, accountHint) => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "WEALTH_OBSERVATION_CONFIRMATION", subjectType: "wealth_observation", presentation: "DECISION", amount: "100", institution, accountHint, allowedActions: ["SET_WEALTH_ACCOUNT", "IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [{ id: "w", name: `Tabungan ${institution}`, active: true }], action() {},
  }));
  expect(html).toMatch(/Memilih akun menyelesaikan tinjauan ini/);
  expect(html).toMatch(/Gunakan akun ini/);
  expect(html).not.toMatch(/opsional/);
})
  .example(["Bank", "1234"]));

propTest("a review without a printed date offers one-tap date choices", property(gen.array(gen.record({
  key: gen.constantFrom("TODAY", "YESTERDAY", "MESSAGE_DATE"),
  label: gen.constantFrom("Hari ini", "Kemarin", "Tanggal pesan"),
  date: gen.int({ min: 1, max: 28 }).map(day => `2026-10-${String(day).padStart(2, "0")}`),
}), { minLength: 1, maxLength: 3 }), (dateChoices) => {
  const html = renderToStaticMarkup(React.createElement(ReviewCard, {
    item: { id: "synthetic", type: "EXPENSE", reason: "MISSING_TRANSACTION_DATE", amount: "100", transactionAt: "2026-10-03T00:00:00Z", categoryId: "c", missingFacts: ["transaction_at"], dateChoices },
    categories: [], wealthAccounts: [], action() {},
  }));
  for (const choice of dateChoices) expect(html).toContain(`${choice.label} · ${choice.date}`);
  expect(html).toMatch(/Tanggal belum diketahui/);
})
  .example([[{ key: "TODAY", label: "Hari ini", date: "2026-10-05" }]]));

const candidateGen = gen.record({
  id: gen.constantFrom("a", "b", "c"),
  type: gen.constantFrom("TRANSFER", "UNCLASSIFIED"),
  mergeable: gen.option(gen.bool()),
  description: gen.constantFrom("Refused transfer", "Accepted row", "Unmarked row", "Transfer A", "Transfer B"),
});

propTest("a merge button is enabled only for a candidate the server marked mergeable", property(gen.array(candidateGen, { minLength: 1, maxLength: 3 }), gen.oneOf(gen.constant(undefined), gen.constant("INTERNAL_TRANSFER")), (candidates, proposedPurpose) => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "TRANSFER_CLASSIFICATION", subjectType: "source_event", presentation: "DECISION", amount: "100", proposedPurpose, allowedActions: ["MERGE_EXISTING", "CONFIRM_NEW_TRANSFER", "IGNORE"], transferCandidates: candidates.map((candidate, index) => ({ amount: "100", transactionAt: "2026-10-03T00:00:00Z", ...candidate, description: `${candidate.description} #${index}` })) },
    categories: [], accounts: [], wealthAccounts: [], action() {},
  }));
  candidates.forEach((candidate, index) => {
    const enabled = candidate.mergeable === true;
    const label = `${candidate.description} #${index}`;
    if (enabled) expect(html).toMatch(new RegExp(`<button type="button">.*?<span>[^<]*· ${label}<\\/span>`));
    else expect(html).toMatch(new RegExp(`<button type="button" disabled="">.*?<span>[^<]*· ${label}<\\/span>`));
  });
  expect(html).not.toMatch(/value="TRANSFER"/);
})
  .example([[{ id: "a", type: "TRANSFER", mergeable: false, description: "Refused transfer" }], "INTERNAL_TRANSFER"])
  .example([[{ id: "b", type: "UNCLASSIFIED", mergeable: true, description: "Accepted row" }], "INTERNAL_TRANSFER"]));
