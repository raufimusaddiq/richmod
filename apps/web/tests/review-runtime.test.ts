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

propTest("legacy account replacement asks for the missing classification", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(TransferCard, {
    item: { id: "synthetic", type: "TRANSFER", missingFacts: ["wealth_account"], knownFacts: {} },
    categories: [], wealthAccounts: [{ id: "replacement", name: "Synthetic replacement", active: true, side: "ASSET", usageRole: "INVESTMENT" }], action() {},
  }));
  expect(html).toMatch(/select name="classification" required=""/);
  expect(html).toMatch(/value="ASSET_PURCHASE"/);
  expect(html).toMatch(/value="INVESTMENT_ACCOUNT"/);
  expect(html).not.toMatch(/Rekening sendiri|Catat sebagai penghasilan/);
}));

const classificationGen = gen.constantFrom("ASSET_PURCHASE", "INVESTMENT_ACCOUNT");

propTest("recovery offers active compatible replacements without changing classification", property(classificationGen, (classification) => {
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

propTest("transfer date residual renders a required date field and blocks finalization", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(TransferCard, {
    item: { id: "synthetic", type: "UNCLASSIFIED", amount: "100", transactionAt: "2026-10-03", missingFacts: ["transfer_relationship", "transaction_at"] },
    categories: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/type="date" required=""/);
  expect(html).toMatch(/<button disabled="">Rekening sendiri/);
  expect(html).toMatch(/<button disabled="">Rekening rumah tangga/);
  expect(html).toMatch(/<button class="danger">Abaikan/);
}));

propTest("incoming screenshot review offers income and internal transfers, never outgoing choices", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(ReviewCards, {
    items: [{ id: "synthetic", type: "INCOME", reviewType: "TRANSFER_CLASSIFICATION", amount: "100", transactionAt: "2026-10-03", missingFacts: ["transfer_relationship"], allowedActions: ["CLASSIFY_TRANSFER", "OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "IGNORE"] }],
    categories: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/Rekening sendiri/);
  expect(html).toMatch(/Rekening rumah tangga/);
  expect(html).toMatch(/Catat sebagai penghasilan/);
  expect(html).not.toMatch(/Investasi \/ RDN|Beli aset|Catat sebagai pengeluaran/);
}));

propTest("an acknowledge-only review renders as a notice, not a decision", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "FINANCIAL_EMAIL_FACTS", subjectType: "financial_email_observation", presentation: "NOTICE", amount: "100", allowedActions: ["IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/>Mengerti</);
  expect(html).toMatch(/Tidak ada yang perlu diputuskan/);
  expect(html).not.toMatch(/FINANCIAL_EMAIL_FACTS|FINANCIAL EMAIL FACTS|Abaikan/);
}));

propTest("a bank email review offers bank fact completion, never document reprocessing", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", subjectType: "source_event", presentation: "DECISION", amount: "100", allowedActions: ["COMPLETE_BANK_FACTS", "IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/Lengkapi detail/);
  expect(html).not.toMatch(/Proses ulang|DOCUMENT_EXTRACTION/);
}));

propTest("a transfer case with no candidates offers a new transfer with bounded purposes", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "TRANSFER_CLASSIFICATION", subjectType: "source_event", presentation: "DECISION", amount: "100", transferCandidates: [], purposeChoices: ["INTERNAL_TRANSFER", "SAVINGS_TRANSFER"], allowedActions: ["CONFIRM_NEW_TRANSFER", "IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/select name="purpose" required=""/);
  expect(html).toMatch(/Rekening sendiri/);
  expect(html).toMatch(/Ini transfer baru/);
}));

propTest("choosing the wealth account is the single resolving action", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "WEALTH_OBSERVATION_CONFIRMATION", subjectType: "wealth_observation", presentation: "DECISION", amount: "100", institution: "Bank", accountHint: "1234", allowedActions: ["SET_WEALTH_ACCOUNT", "IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [{ id: "w", name: "Tabungan", active: true }], action() {},
  }));
  expect(html).toMatch(/Memilih akun menyelesaikan tinjauan ini/);
  expect(html).toMatch(/Gunakan akun ini/);
  expect(html).not.toMatch(/opsional/);
}));

propTest("a review without a printed date offers one-tap date choices", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(ReviewCard, {
    item: { id: "synthetic", type: "EXPENSE", reason: "MISSING_TRANSACTION_DATE", amount: "100", transactionAt: "2026-10-03T00:00:00Z", categoryId: "c", missingFacts: ["transaction_at"], dateChoices: [{ key: "TODAY", label: "Hari ini", date: "2026-10-05" }, { key: "YESTERDAY", label: "Kemarin", date: "2026-10-04" }, { key: "MESSAGE_DATE", label: "Tanggal pesan", date: "2026-10-03" }] },
    categories: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/Hari ini · 2026-10-05/);
  expect(html).toMatch(/Kemarin · 2026-10-04/);
  expect(html).toMatch(/Tanggal pesan · 2026-10-03/);
  expect(html).toMatch(/Tanggal belum diketahui/);
}));

propTest("without a proposed purpose only classified transfers can be merged into", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "TRANSFER_CLASSIFICATION", subjectType: "source_event", presentation: "DECISION", amount: "100", purposeChoices: ["INTERNAL_TRANSFER"], allowedActions: ["MERGE_EXISTING", "CONFIRM_NEW_TRANSFER", "IGNORE"], transferCandidates: [{ id: "t", type: "TRANSFER", amount: "100", transactionAt: "2026-10-03T00:00:00Z", description: "Transfer A", mergeable: true }, { id: "u", type: "UNCLASSIFIED", amount: "100", transactionAt: "2026-10-03T00:00:00Z", description: "Transfer B", mergeable: false }] },
    categories: [], accounts: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/<button type="button">.*?Transfer A/);
  expect(html).toMatch(/<button type="button" disabled="">.*?Transfer B/);
}));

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

propTest("a merge button is enabled only for a candidate the server marked mergeable pins", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "TRANSFER_CLASSIFICATION", subjectType: "source_event", presentation: "DECISION", amount: "100", proposedPurpose: "INTERNAL_TRANSFER", allowedActions: ["MERGE_EXISTING", "CONFIRM_NEW_TRANSFER", "IGNORE"], transferCandidates: [{ id: "a", type: "TRANSFER", amount: "100", transactionAt: "2026-10-03T00:00:00Z", description: "Refused transfer", mergeable: false }, { id: "b", type: "UNCLASSIFIED", amount: "100", transactionAt: "2026-10-03T00:00:00Z", description: "Accepted row", mergeable: true }, { id: "c", type: "TRANSFER", amount: "100", transactionAt: "2026-10-03T00:00:00Z", description: "Unmarked row" }] },
    categories: [], accounts: [], wealthAccounts: [], action() {},
  }));
  expect(html).toMatch(/<button type="button" disabled="">.*?Refused transfer/);
  expect(html).toMatch(/<button type="button">.*?Accepted row/);
  expect(html).toMatch(/<button type="button" disabled="">.*?Unmarked row/);
}));

propTest("a notice wins over the typed card, so no refused button renders", property(gen.constant(0), () => {
  const html = renderToStaticMarkup(React.createElement(CanonicalCard, {
    item: { id: "synthetic", reviewType: "WEALTH_OBSERVATION_CONFIRMATION", subjectType: "wealth_observation", presentation: "NOTICE", amount: "100", allowedActions: ["IGNORE"] },
    categories: [], accounts: [], wealthAccounts: [{ id: "w", name: "Tabungan", active: true }], action() {},
  }));
  expect(html).toMatch(/>Mengerti</);
  expect(html).not.toMatch(/Gunakan akun ini/);
}));
