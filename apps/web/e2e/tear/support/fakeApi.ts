import { reply } from "@anomaly/tear/mbt";
import { owner, ledgerBasics } from "../../support/data.js";
import { cycleUser } from "../../support/cycleApi.js";
import { cycleFacts, earlyCycleFacts, stableCycleFacts, cycleCommentary } from "../../../tests/fixtures/cycle-review.mjs";
import { layoutCategories } from "../../support/layoutApi.js";
import { visualUser } from "../../support/visualApi.js";
import { cycleFacts as visualCycleFacts, firstCycleFacts, fullCycleFacts, noSpendingFacts, noWealthFacts } from "../../../tests/fixtures/cycle-review.mjs";

export const PIXEL_PNG_BASE64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";

export const IMAGE_PATH = /\/api\/v1\/documents\/[^/]+\/(thumbnail|content|pages\/\d+\/content)$/;

export const IMAGE_ROUTE_PATTERN = "**/api/v1/documents/*/thumbnail";
export const IMAGE_ROUTE_PATTERNS = [IMAGE_ROUTE_PATTERN, "**/api/v1/documents/*/content", "**/api/v1/documents/*/pages/*/content"];

export function parsePath(rawPath) {
  const [pathname, search = ""] = String(rawPath).split("?", 2);
  const query = new Map();
  if (search) {
    for (const [key, value] of new URLSearchParams(search)) query.set(key, value);
  }
  return { pathname, search: search ? `?${search}` : "", query };
}

export function specOf(body, status = 200, headers) {
  return { status, json: body, ...(headers ? { headers } : {}) };
}

export function replyOf(body, status = 200) {
  return reply.json(status, body);
}

export function baseApi(body, status) {
  return reply.json(typeof status === "number" ? status : 200, body);
}

export function isTelemetry(pathname) {
  return pathname === "/api/v1/telemetry/events";
}

export function isImagePath(pathname) {
  return IMAGE_PATH.test(pathname);
}

export function imagePart() {
  return { status: 200, headers: { "content-type": "image/png" }, text: PIXEL_PNG_BASE64 };
}

export function telemetryPart() {
  return { status: 204, text: "" };
}

export function defaultResolve({ pathname, method, user }) {
  if (pathname === "/api/v1/auth/me") return user ?? owner();
  if (pathname === "/api/v1/telemetry/events") return telemetryPart();
  return undefined;
}

export function ledgerResolve(pathname) {
  const value = ledgerBasics(pathname);
  return value === undefined ? undefined : specOf(value);
}

export function callKey(call) {
  const path = call.path.split("?")[0] ?? call.path;
  return `${call.method} ${path} ${JSON.stringify(call.body ?? null)}`;
}

export function recordCalls(seen, calls) {
  for (const call of calls) {
    const key = callKey(call);
    if (!seen.has(key)) seen.add(key);
  }
  return seen;
}

export function distinctCalls(calls) {
  const seen = new Set();
  const out = [];
  for (const call of calls) {
    const key = callKey(call);
    if (!seen.has(key)) {
      seen.add(key);
      out.push(call);
    }
  }
  return out;
}

export function cycleFlags() {
  return {
    aiAvailable: true,
    generationStatus: 202,
    olderCommentary: false,
    invalidFacts: false,
    merchantsFail: false,
    noSalary: false,
    stable: false,
    failDecisionSave: false,
    decisionsFail: false,
    advisory: false,
  };
}

export function createCycleResolver(flags, notes) {
  const state = flags ?? cycleFlags();
  const map = notes ?? new Map([["2026-07-26", [{ id: "77777777-7777-4777-8777-777777777777", cycleStart: "2026-07-26", body: "Jaga lebih banyak kas likuid.", author: "Dina", authorUserId: "synthetic-user", createdAt: "2026-08-26T10:00:00+07:00" }]]]);
  return function resolveCycle({ pathname, query, method, body }) {
    if (pathname === "/api/v1/reviews") return specOf([]);
    if (pathname === "/api/v1/analytics/cycle-review") {
      const cycleStart = query.get("cycle_start") || undefined;
      const facts = state.stable ? stableCycleFacts() : cycleStart === "2026-09-05" ? earlyCycleFacts(cycleStart) : cycleFacts(cycleStart);
      if (state.advisory) facts.dataQuality.push({ kind: "WEALTH_SNAPSHOT_BEFORE_CYCLE", count: 1, impact: "ANALYSIS_PARTIAL", action: "/wealth" });
      if (state.noSalary) {
        facts.period = { ...facts.period, kind: "CALENDAR_MONTH", start: "2026-09-01", state: "ACTIVE", end: "2026-10-01", measuredUntil: "2026-09-07" };
        facts.cycles = [];
        facts.history = [];
        facts.categoryHistory = { cycleStarts: [], rows: [], other: { amounts: [] } };
        facts.dataQuality.push({ kind: "MISSING_SALARY_ANCHOR", count: 1, impact: "ANALYSIS_PARTIAL", action: "/settings" });
      }
      return state.invalidFacts ? { status: 503, json: facts } : specOf(facts);
    }
    if (pathname === "/api/v1/analytics/cycle-decisions") {
      if (method === "POST") {
        const status = state.failDecisionSave ? 503 : 201;
        const saved = { ...body, id: "88888888-8888-4888-8888-888888888888", author: "Rafi", authorUserId: "synthetic-user", createdAt: "2026-09-06T12:00:00+07:00" };
        if (!state.failDecisionSave) map.set(body.cycleStart, [...(map.get(body.cycleStart) || []), saved]);
        return { status, json: saved };
      }
      const start = query.get("cycle_start");
      const previous = cycleFacts(start).comparison.previous.start;
      return state.decisionsFail ? { status: 500, json: { items: map.get(start) || [], previous: map.get(previous) || [], previousCycleStart: previous } } : specOf({ items: map.get(start) || [], previous: map.get(previous) || [], previousCycleStart: previous });
    }
    if (pathname.endsWith("/revoke")) {
      const id = pathname.split("/").at(-2);
      for (const [start, items] of map) map.set(start, items.filter((item) => item.id !== id));
      return specOf({ status: "REVOKED" });
    }
    if (pathname === "/api/v1/insights") {
      const items = [
        { ...cycleCommentary, historical: true, text: "Historical advice should never display." },
        { ...cycleCommentary, id: "stale-commentary", createdAt: "2026-09-05T12:00:00+07:00", text: "Stale cutoff must never display.", metrics: { ...cycleCommentary.metrics, period_end: "2026-09-06" } },
        state.stable
          ? { ...cycleCommentary, text: "Tidak ada perubahan yang menonjol terhadap tiga siklus sebelumnya.", metrics: { period_kind: "SALARY_CYCLE", period_start: "2026-08-26", period_end: "2026-09-01" } }
          : state.olderCommentary
            ? { ...cycleCommentary, text: "Older daily snapshot is visible.", metrics: { ...cycleCommentary.metrics, period_end: "2026-09-06" } }
            : { ...cycleCommentary },
      ];
      return state.aiAvailable ? specOf(items) : { status: 503, json: items };
    }
    if (pathname === "/api/v1/insights/generate") return state.aiAvailable ? { status: state.generationStatus, json: { id: cycleCommentary.id } } : { status: 503, json: { id: cycleCommentary.id } };
    if (pathname === "/api/v1/analytics/range-summary") return specOf({ income: "24000000", expense: "7000000", refund: "0", netCashflow: "17000000", months: 2, averageMonthlyExpenseRounded: "3500000", peakMonth: "2026-09", peakMonthExpense: "4200000" });
    if (pathname === "/api/v1/analytics/cashflow") return specOf([
      { period: "2026-07", income: "0", expense: "0", refund: "0", netCashflow: "0" },
      { period: "2026-08", income: "12000000", expense: "2800000", netCashflow: "9200000" },
      { period: "2026-09", income: "12000000", expense: "4200000", netCashflow: "7800000" },
      { period: "2026-10", income: "0", expense: "0", refund: "0", netCashflow: "0" },
    ]);
    if (pathname === "/api/v1/analytics/categories") return specOf(cycleFacts().categoryChanges);
    if (pathname.startsWith("/api/v1/wealth/")) return /snapshots\/latest|summary|current-cycle-savings/.test(pathname) ? specOf(null) : specOf([]);
    if (pathname === "/api/v1/analytics/merchants") return state.merchantsFail ? { status: 500, json: cycleFacts().merchantDrivers } : specOf(cycleFacts().merchantDrivers);
    if (pathname === "/api/v1/analytics/members") return specOf(cycleFacts().memberAttribution);
    if (pathname.startsWith("/api/v1/transactions")) {
      return cycleTransactions(pathname, query);
    }
    return undefined;
  };
}

export function cycleTransactions(pathname, query) {
  const transactions = cycleFacts(query.get("cycle") || undefined).categoryChanges[0].transactions.map((item) => ({ ...item, merchantName: item.merchant, categoryName: "Belanja rumah", status: "CONFIRMED" }));
  const exact = query.get("id");
  if (pathname === "/api/v1/transactions") return exact ? specOf(transactions.filter((item) => item.id === exact)) : specOf(transactions);
  if (/\/evidence$|\/audit$/.test(pathname)) return specOf([]);
  return specOf(transactions.find((item) => pathname.endsWith(item.id)) || transactions[0]);
}

export function createLayoutResolver() {
  const categories = layoutCategories();
  const accountList = [
    { id: "acc-1", name: "Rekening Bank Jago Utama Keluarga", accountType: "BANK", trackingPolicy: "SPENDING_ONLY", active: true },
    { id: "acc-2", name: "BCA Tabungan Bersama", accountType: "BANK", trackingPolicy: "FULL_LEDGER", active: true },
  ];
  const memberList = [
    { id: "member-1", displayName: "Rafi Musaddiq", email: "rafi@example.test", role: "OWNER", active: true, telegramConnected: true, passwordInitialized: true },
    { id: "member-2", displayName: "Dina Rahmawati", email: "dina@example.test", role: "MEMBER", active: true, telegramConnected: false, passwordInitialized: true },
  ];
  const transactionList = Array.from({ length: 24 }, (_, index) => ({
    id: `tx-${index + 1}`,
    type: index % 5 === 0 ? "INCOME" : "EXPENSE",
    status: "CONFIRMED",
    amount: String(45000 + index * 15000),
    merchantName: `Merchant Contoh Panjang ${index + 1}`,
    description: `Transaksi harian rumah tangga nomor ${index + 1}`,
    categoryId: categories[index % categories.length].id,
    categoryName: categories[index % categories.length].name,
    accountId: accountList[index % accountList.length].id,
    accountName: accountList[index % accountList.length].name,
    memberName: memberList[index % memberList.length].displayName,
    sourceType: "BANK_EMAIL",
    transactionAt: `2026-09-${String(28 - (index % 20)).padStart(2, "0")}T09:20:00+07:00`,
    updatedAt: "2026-09-28T10:00:00Z",
  }));
  const dailySeries = Array.from({ length: 12 }, (_, index) => ({
    period: `2026-09-${String(index + 1).padStart(2, "0")}`,
    grossExpense: String((index % 4) * 80000 + 120000),
    refund: index === 2 ? "15000" : "0",
    expense: String((index % 4) * 80000 + 120000),
    income: index === 0 ? "12500000" : "0",
  }));
  const wealthAccounts = () => [
    { id: "wa-1", name: "Tabungan utama", institution: "Bank Jago", wealthType: "BANK", usageRole: "SAVINGS", active: true },
    { id: "wa-2", name: "Reksa dana pasar uang", institution: "Bibit", wealthType: "MUTUAL_FUND", usageRole: "INVESTMENT", active: true },
  ];
  const wealthItems = () => [
    { wealthAccountId: "wa-1", name: "Tabungan utama", side: "ASSET", valueIdr: "30000000" },
    { wealthAccountId: "wa-2", name: "Reksa dana pasar uang", side: "ASSET", valueIdr: "20000000" },
  ];
  const snapshots = [
    { id: "wealth-2", observedAt: "2026-09-09T15:00:00+07:00", netWorthIdr: "50000000", assetTotalIdr: "50000000", liabilityTotalIdr: "0", items: wealthItems() },
    { id: "wealth-1", observedAt: "2026-09-08T10:00:00+07:00", netWorthIdr: "48000000", assetTotalIdr: "48000000", liabilityTotalIdr: "0", items: wealthItems() },
  ];
  function alignedCycleFacts() {
    const facts = visualCycleFacts();
    const idMap = new Map([
      ["11111111-1111-4111-8111-111111111111", "cat-1"],
      ["55555555-5555-4555-8555-555555555555", "cat-2"],
      ["66666666-6666-4666-8666-666666666666", "cat-3"],
    ]);
    const remap = (row) => (row?.id && idMap.has(row.id) ? { ...row, id: idMap.get(row.id) } : row);
    const travel = {
      id: "cat-8",
      name: "Perjalanan",
      amount: "631000",
      previous: "0",
      median3: "0",
      deltaVsPrevious: "631000",
      deltaVsMedian3: "631000",
      relativeDeltaVsPrevious: null,
      relativeDeltaVsMedian3: null,
      shareOfExpense: "0.1306",
      contributionToExpenseChange: "0.3100",
      count: 2,
      previousFullCycle: "0",
      deltaVsPreviousFullCycle: "631000",
      relativeDeltaVsPreviousFullCycle: null,
      merchants: [],
      transactions: [],
    };
    facts.categoryChanges = [...facts.categoryChanges.map(remap), travel];
    facts.categoryRanking = {
      ...facts.categoryRanking,
      rows: facts.categoryRanking.rows.map(remap),
      other: {
        ...facts.categoryRanking.other,
        amount: "631000",
        count: 2,
        categoryCount: 1,
        shareOfExpense: "0.1306",
        rows: [{ id: "cat-8", name: "Perjalanan", amount: "631000", count: 2, shareOfExpense: "0.1306" }],
      },
    };
    facts.categoryHistory = {
      ...facts.categoryHistory,
      rows: facts.categoryHistory.rows.map(remap),
      sameDay: facts.categoryHistory.sameDay ? { ...facts.categoryHistory.sameDay, rows: facts.categoryHistory.sameDay.rows.map(remap) } : null,
    };
    return facts;
  }
  return function resolveLayout({ pathname }) {
    if (pathname === "/api/v1/analytics/cycle-review") return specOf(alignedCycleFacts());
    if (pathname === "/api/v1/analytics/cycle-decisions") return specOf({ items: [], previous: [], previousCycleStart: "2026-08-26" });
    if (pathname === "/api/v1/analytics/overview") return specOf({ income: "12500000", expense: "2590000", netCashflow: "9910000", savingsAllocated: "6500000", unallocatedSurplus: "3410000", reviewCount: 1, periodKind: "CURRENT_CYCLE" });
    if (pathname === "/api/v1/analytics/cycle" || pathname === "/api/v1/analytics/cycle/daily") return specOf({ kind: "CURRENT_CYCLE", start: "2026-09-01", end: "2026-09-30", cycleStart: "2026-09-01", daysElapsed: 12, daysTotal: 30, daily: dailySeries });
    if (pathname.startsWith("/api/v1/analytics/range-summary")) return specOf({ income: "25000000", expense: "10690000", refund: "0", netCashflow: "14310000", months: 2, averageMonthlyExpenseRounded: "5345000", peakMonth: "2026-08", peakMonthExpense: "8100000" });
    if (pathname.startsWith("/api/v1/analytics/categories")) return specOf(categories);
    if (pathname.startsWith("/api/v1/analytics/cashflow")) return specOf([{ period: "2026-08", income: "12500000", expense: "8100000", refund: "0", netCashflow: "4400000" }, { period: "2026-09", income: "12500000", expense: "2590000", refund: "0", netCashflow: "9910000" }]);
    if (pathname.startsWith("/api/v1/analytics/merchants")) return specOf([{ name: "Pasar Minggu", amount: "1250000" }]);
    if (pathname.startsWith("/api/v1/analytics/members")) return specOf([{ name: "Rafi", amount: "2590000" }]);
    if (pathname === "/api/v1/insights") return specOf([]);
    if (pathname === "/api/v1/wealth/snapshots/latest") return specOf(snapshots[0]);
    if (pathname === "/api/v1/wealth/accounts") return specOf(wealthAccounts());
    if (pathname === "/api/v1/wealth/history") return specOf(snapshots);
    if (pathname === "/api/v1/wealth/summary") return specOf({ latest: snapshots[0], previous: snapshots[1], netWorthChangeIdr: "2000000", confirmedCashflowIdr: "1500000", valuationAndOtherChangeIdr: "500000" });
    if (pathname === "/api/v1/wealth/current-cycle-savings") return specOf(null);
    if (pathname === "/api/v1/wealth/cycle-recaps" || pathname === "/api/v1/wealth/observations") return specOf([]);
    if (pathname === "/api/v1/transactions/quick-suggestions") return specOf({
      frequent: [
        { description: "Kopi susu", amount: "25000", type: "EXPENSE", categoryId: "cat-1", accountId: "acc-1" },
        { description: "Makan siang", amount: "45000", type: "EXPENSE", categoryId: "cat-2", accountId: "acc-1" },
        { description: "Parkir harian", amount: "10000", type: "EXPENSE", categoryId: "cat-3", accountId: "acc-1" },
        { description: "Belanja pasar", amount: "120000", type: "EXPENSE", categoryId: "cat-1", accountId: "acc-2" },
      ],
      recentCategories: ["cat-1", "cat-2", "cat-3"],
      descriptionMap: {},
    });
    if (/\/api\/v1\/transactions\/[^/]+\/evidence$/.test(pathname)) return specOf([{ id: "ev-1", evidenceType: "BANK_EMAIL", sourceType: "BANK_EMAIL", receivedAt: "2026-09-28T09:20:00+07:00" }]);
    if (/\/api\/v1\/transactions\/[^/]+\/audit$/.test(pathname)) return specOf([{ id: "audit-1", action: "CONFIRM", actorType: "SYSTEM", createdAt: "2026-09-28T09:21:00+07:00" }]);
    if (/\/api\/v1\/transactions\/[^/]+$/.test(pathname)) return specOf(transactionList[0]);
    if (pathname.startsWith("/api/v1/transactions")) return specOf(transactionList);
    if (pathname === "/api/v1/reviews") return specOf([{ id: "review-1", reason: "AMBIGUOUS_CATEGORY", amount: "750000", merchantName: "Transfer ke rekening lain", transactionAt: "2026-09-05T15:00:00+07:00", sourceType: "BANK_EMAIL", proposalStatus: "NEEDS_REVIEW", missingFacts: ["merchant"], description: "Tujuan transfer belum jelas" }]);
    if (pathname === "/api/v1/integration-actions") return specOf([]);
    if (pathname === "/api/v1/categories") return specOf(categories);
    if (pathname === "/api/v1/accounts") return specOf(accountList);
    if (pathname === "/api/v1/household") return specOf({ id: "household-1", name: "Rumah Rafi" });
    if (pathname === "/api/v1/household/members") return specOf(memberList);
    if (pathname === "/api/v1/documents") return specOf([{ id: "doc-1", status: "SUCCEEDED", documentType: "RECEIPT", sourceType: "WEB_IMAGE", createdAt: "2026-09-06T10:00:00+07:00", confidence: 0.93, linkedTransactionIds: ["tx-1"], summary: { merchant: "Pasar Minggu", amount: "185000" }, needsReview: false }]);
    if (pathname === "/api/v1/merchant-aliases") return specOf([{ id: "alias-1", normalizedName: "Pasar Minggu", rawName: "PASAR MINGGU", defaultCategoryName: "Belanja", autoApply: true }]);
    if (pathname === "/api/v1/known-accounts") return specOf([{ id: "known-1", institution: "Bank", displayName: "Rekening keluarga", matchHint: "1234", relationship: "HOUSEHOLD_ACCOUNT" }]);
    if (pathname === "/api/v1/operations/status") return specOf({ status: "HEALTHY", checkedAt: "2026-09-07T10:00:00+07:00", jobs: { pending: 0, failed: 0 }, reviewBacklog: 1, worker: { healthy: true }, llmGateway: { configured: true } });
    if (pathname === "/api/v1/salary/sources") return specOf([{ id: "salary-1", employer: "Richmod Labs", active: true, isPrimary: true }]);
    if (pathname === "/api/v1/bank-email-listeners" || pathname === "/api/v1/financial-email-sources") return specOf([]);
    if (pathname === "/api/v1/integrations/email-ingress") return specOf({ address: "household@example.richmod.link", status: "ACTIVE", lastReceivedAt: "2026-09-06T09:20:00+07:00" });
    if (pathname === "/api/v1/operations/interaction-weekly") return interactionWeekly();
    if (pathname === "/api/v1/admin/overview") return adminOverview();
    if (pathname.startsWith("/api/v1/admin/")) return specOf({ items: [], nextCursor: null });
    return undefined;
  };
}

export function interactionWeekly() {
  const window = { windowDays: 7, timezone: "Asia/Jakarta" };
  const current = { start: "2026-09-01T00:00:00+07:00", end: "2026-09-08T00:00:00+07:00", cardsSent: 160, finishedTelegram: 111, finishedWeb: 30, stillOpen: 19, finishedTelegramRate: 0.69375, typesSent: 2, typesMostlyTelegram: 1, types: [{ reviewType: "UNKNOWN_MERCHANT", sent: 100, finishedTelegram: 90, finishedWeb: 5, stillOpen: 5 }, { reviewType: "TRANSFER_CLASSIFICATION", sent: 60, finishedTelegram: 21, finishedWeb: 25, stillOpen: 14 }], answers: 200, unusableAnswers: 4, unusableAnswerRate: 0.0196, answerSources: { TAP: 120, REPLY: 40, THREAD_REPLY: 10, PLAIN: 25, LABEL_TEXT: 5, VIA_ASSISTANT: 0 }, repeatedInput: 1, brokenReplies: 0, mechanicsReplies: 0, ubahReopened: 3, medianFinishMs: 48000 };
  const previous = { start: "2026-08-25T00:00:00+07:00", end: "2026-09-01T00:00:00+07:00", cardsSent: 160, finishedTelegram: 111, finishedWeb: 30, stillOpen: 19, finishedTelegramRate: 0.69375, typesSent: 2, typesMostlyTelegram: 1, types: [{ reviewType: "UNKNOWN_MERCHANT", sent: 100, finishedTelegram: 90, finishedWeb: 5, stillOpen: 5 }, { reviewType: "TRANSFER_CLASSIFICATION", sent: 60, finishedTelegram: 21, finishedWeb: 25, stillOpen: 14 }], answers: 200, unusableAnswers: 4, unusableAnswerRate: 0.0196, answerSources: { TAP: 120, REPLY: 40, THREAD_REPLY: 10, PLAIN: 25, LABEL_TEXT: 5, VIA_ASSISTANT: 0 }, repeatedInput: 1, brokenReplies: 0, mechanicsReplies: 0, ubahReopened: 3, medianFinishMs: 48000 };
  return specOf({ ...window, current, previous, notYetMeasurable: [] });
}

export function adminOverview() {
  return specOf({ status: "HEALTHY", checkedAt: "2026-09-07T10:00:00Z", worker: { healthy: true, lastHeartbeatAt: "2026-09-07T10:00:00Z" }, jobs: { pending: 0, running: 0, failed24h: 0, lanes: ["INTERACTIVE", "CHAT", "DEFAULT", "BACKGROUND"].map((lane) => ({ lane, pending: 0, running: 0, oldestDueAgeMs: null })) }, llm: { calls24h: 12, failed24h: 0, successRate: 1, p95DurationMs: 820 }, reviews: { open: 1 }, households: { total: 1 }, integrations: { llmGatewayConfigured: true, llmProtocol: "Cloud gateway" }, recentEvents: [] });
}

export function visualCycleReviewFacts(start, scenario = {}) {
  const facts = scenario.firstCycle ? firstCycleFacts(start) : scenario.fullCycle ? fullCycleFacts(start) : scenario.noWealth ? noWealthFacts() : scenario.noSpending ? noSpendingFacts() : visualCycleFacts(start);
  if (scenario.fewCycles) {
    facts.history = facts.history.slice(-2);
    const rows = facts.categoryHistory;
    facts.categoryHistory = { cycleStarts: rows.cycleStarts.slice(-2), rows: rows.rows.map((row) => ({ ...row, amounts: row.amounts.slice(-2), deltaVsPrevious: null })), other: { ...rows.other, amounts: rows.other.amounts.slice(-2), deltaVsPrevious: null }, totals: rows.totals.slice(-2), totalDeltaVsPrevious: null, sameDay: null };
  }
  return facts;
}

export function createVisualResolver({ scenario = {}, authenticated = true } = {}) {
  const transactionList = [
    { id: "tx-1", type: "EXPENSE", status: "CONFIRMED", amount: "185000", merchantName: "Pasar Minggu", categoryName: "Belanja rumah", memberName: "Rafi", sourceType: "BANK_EMAIL", transactionAt: "2026-09-06T09:20:00+07:00", accountName: "Jago utama" },
    { id: "tx-2", type: "INCOME", status: "CONFIRMED", amount: "12500000", merchantName: "Gaji September", categoryName: "Pendapatan", memberName: "Rafi", sourceType: "BANK_EMAIL", transactionAt: "2026-09-01T08:00:00+07:00", accountName: "Jago utama" },
    { id: "tx-3", type: "TRANSFER", status: "NEEDS_REVIEW", amount: "750000", counterpartyName: "Transfer ke rekening lain", categoryName: null, memberName: "Rafi", sourceType: "BANK_EMAIL", transactionAt: "2026-09-05T15:00:00+07:00", accountName: "Jago utama" },
  ];
  const categoryList = [
    { id: "11111111-1111-4111-8111-111111111111", name: "Belanja rumah", amount: "1250000", active: true, slug: "belanja-rumah" },
    { id: "66666666-6666-4666-8666-666666666666", name: "Transportasi", amount: "640000", active: true, slug: "transportasi" },
    { id: "55555555-5555-4555-8555-555555555555", name: "Makan", amount: "420000", active: true, slug: "makan" },
    { id: "cat-4", name: "Tagihan", amount: "280000", active: true, slug: "tagihan" },
  ];
  const overviewCategoryList = ["Belanja rumah", "Transportasi", "Makan", "Tagihan", "Kesehatan", "Pendidikan", "Hiburan", "Hadiah", "Perawatan diri", "Perlengkapan", "Donasi", "Biaya admin", "Lain-lain"].map((name, index) => ({ id: `cal-cat-${index + 1}`, name, amount: String((13 - index) * 180000) }));
  const calendarList = [
    { id: "11111111-1111-4111-8111-111111111111", name: "Belanja rumah", amount: "5400000", share: "0.302" },
    { id: "66666666-6666-4666-8666-666666666666", name: "Transportasi", amount: "3200000", share: "0.179" },
    { id: "55555555-5555-4555-8555-555555555555", name: "Makan", amount: "2850000", share: "0.159" },
    { id: "cal-cat-6", name: "Pendidikan", amount: "1200000", share: "0.067" },
  ];
  const calendarFull = [
    { id: "11111111-1111-4111-8111-111111111111", name: "Belanja rumah", amount: "5400000", share: "0.302" },
    { id: "66666666-6666-4666-8666-666666666666", name: "Transportasi", amount: "3200000", share: "0.179" },
    { id: "55555555-5555-4555-8555-555555555555", name: "Makan", amount: "2850000", share: "0.159" },
    { id: "cal-cat-4", name: "Tagihan", amount: "2240000", share: "0.125" },
    { id: "cal-cat-5", name: "Kesehatan", amount: "1600000", share: "0.089" },
    { id: "cal-cat-6", name: "Pendidikan", amount: "1200000", share: "0.067" },
    { id: "cal-cat-7", name: "Hiburan", amount: "820000", share: "0.046" },
    { id: "cal-cat-8", name: "Lain-lain", amount: "580000", share: "0.033" },
  ];
  const dailySeries = Array.from({ length: 12 }, (_, index) => ({ period: `2026-09-${String(index + 1).padStart(2, "0")}`, grossExpense: String((index % 4) * 80000 + 120000), refund: "0", expense: String((index % 4) * 80000 + 120000), income: index === 0 ? "12500000" : "0" }));
  const snapshots = [
    { id: "wealth-3", observedAt: "2026-09-09T15:00:00+07:00", netWorthIdr: "48250000", assetTotalIdr: "50000000", liabilityTotalIdr: "1750000", items: [
      { wealthAccountId: "wa-1", name: "Tabungan utama", side: "ASSET", valueIdr: "30000000" },
      { wealthAccountId: "wa-2", name: "Reksa dana pasar uang", side: "ASSET", valueIdr: "20000000" },
      { wealthAccountId: "wa-3", name: "Kartu kredit", side: "LIABILITY", valueIdr: "1750000" },
    ] },
    { id: "wealth-2", observedAt: "2026-09-09T09:00:00+07:00", netWorthIdr: "47000000", assetTotalIdr: "48750000", liabilityTotalIdr: "1750000", items: [
      { wealthAccountId: "wa-1", name: "Tabungan utama", side: "ASSET", valueIdr: "30000000" },
      { wealthAccountId: "wa-2", name: "Reksa dana pasar uang", side: "ASSET", valueIdr: "20000000" },
      { wealthAccountId: "wa-3", name: "Kartu kredit", side: "LIABILITY", valueIdr: "1750000" },
    ] },
    { id: "wealth-1", observedAt: "2026-09-08T10:00:00+07:00", netWorthIdr: "46000000", assetTotalIdr: "47750000", liabilityTotalIdr: "1750000", items: [
      { wealthAccountId: "wa-1", name: "Tabungan utama", side: "ASSET", valueIdr: "30000000" },
      { wealthAccountId: "wa-2", name: "Reksa dana pasar uang", side: "ASSET", valueIdr: "20000000" },
      { wealthAccountId: "wa-3", name: "Kartu kredit", side: "LIABILITY", valueIdr: "1750000" },
    ] },
  ];
  return function resolveVisual({ pathname, query }) {
    if (!authenticated && pathname === "/api/v1/auth/me") return { status: 401, json: {} };
    if (pathname === "/api/v1/analytics/cycle-review") return specOf(visualCycleReviewFacts(query.get("cycle_start") || undefined, scenario));
    if (pathname === "/api/v1/analytics/cycle-decisions") return specOf({ items: [], previous: [], previousCycleStart: "2026-08-26" });
    if (pathname === "/api/v1/analytics/overview") return specOf({ income: "12500000", expense: "2590000", netCashflow: "9910000", savingsAllocated: "6500000", unallocatedSurplus: "3410000", reviewCount: 1, periodKind: "CURRENT_CYCLE" });
    if (pathname === "/api/v1/wealth/snapshots/latest") return specOf(snapshots[0]);
    if (pathname === "/api/v1/wealth/accounts") return specOf([
      { id: "wa-1", name: "Tabungan utama", institution: "Bank Jago", wealthType: "BANK", usageRole: "SPENDING", active: true },
      { id: "wa-2", name: "Reksa dana pasar uang", institution: "Bibit", wealthType: "MUTUAL_FUND", usageRole: "SAVINGS", active: true },
      { id: "wa-3", name: "Kartu kredit", institution: "BCA", wealthType: "LOAN", usageRole: "LIABILITY", active: true },
    ]);
    if (pathname === "/api/v1/wealth/history") return specOf(snapshots);
    if (pathname === "/api/v1/wealth/summary") return specOf({ latest: snapshots[0], previous: snapshots[1], netWorthChangeIdr: "2250000", confirmedCashflowIdr: "1500000", valuationAndOtherChangeIdr: "750000" });
    if (pathname === "/api/v1/wealth/current-cycle-savings") return specOf(null);
    if (pathname === "/api/v1/wealth/cycle-recaps") return specOf([]);
    if (pathname === "/api/v1/wealth/observations") return specOf([]);
    if (pathname === "/api/v1/analytics/cycle" || pathname === "/api/v1/analytics/cycle/daily") return specOf({ kind: "CURRENT_CYCLE", start: "2026-09-01", end: "2026-09-30", cycleStart: "2026-09-01", salary: "12500000", spent: "2590000", remaining: "9910000", daysElapsed: 6, daysTotal: 30, daily: dailySeries });
    if (pathname.startsWith("/api/v1/analytics/range-summary")) return specOf({ income: "36800000", expense: "17890000", refund: "0", netCashflow: "18910000", months: 3, averageMonthlyExpenseRounded: "5963333", peakMonth: "2026-08", peakMonthExpense: "8100000" });
    if (pathname.startsWith("/api/v1/analytics/categories")) return specOf(query.get("period") === "last_3_cycles" ? categoryList : (query.get("period") === "calendar" || query.get("period") === "custom") ? calendarFull : overviewCategoryList);
    if (pathname.startsWith("/api/v1/analytics/cashflow")) return specOf([{ period: "2026-06", income: "0", expense: "0", refund: "0", netCashflow: "0" }, { period: "2026-07", income: "11800000", expense: "7200000", refund: "0", netCashflow: "4600000" }, { period: "2026-08", income: "12500000", expense: "8100000", refund: "0", netCashflow: "4400000" }, { period: "2026-09", income: "12500000", expense: "2590000", refund: "0", netCashflow: "9910000" }, { period: "2026-10", income: "0", expense: "0", refund: "0", netCashflow: "0" }, { period: "2026-11", income: "0", expense: "0", refund: "0", netCashflow: "0" }]);
    if (pathname.startsWith("/api/v1/analytics/merchants")) return specOf([{ id: "m-1", name: "Pasar Minggu", amount: "4200000", share: "0.235" }, { id: "m-2", name: "Grab", amount: "2640000", share: "0.148" }, { id: "m-3", name: "PLN", amount: "1920000", share: "0.107" }, { id: "m-4", name: "Superindo", amount: "1480000", share: "0.083" }]);
    if (pathname.startsWith("/api/v1/analytics/members")) return specOf([{ id: "member-1", name: "Rafi", amount: "11890000", share: "0.665" }, { id: "member-2", name: "Dina", amount: "6000000", share: "0.335" }]);
    if (pathname === "/api/v1/insights") return specOf([]);
    if (/\/api\/v1\/transactions\/[^/]+\/evidence$/.test(pathname)) return specOf([{ id: "ev-1", evidenceType: "BANK_EMAIL", sourceType: "BANK_EMAIL", receivedAt: "2026-09-06T09:20:00+07:00" }]);
    if (/\/api\/v1\/transactions\/[^/]+\/audit$/.test(pathname)) return specOf([{ id: "audit-1", action: "CONFIRM", actorType: "SYSTEM", createdAt: "2026-09-06T09:21:00+07:00" }]);
    if (/\/api\/v1\/transactions\/[^/]+$/.test(pathname)) return specOf(transactionList.find((item) => pathname.endsWith(item.id)) || transactionList[0]);
    if (pathname.startsWith("/api/v1/transactions")) return specOf(transactionList);
    if (pathname === "/api/v1/reviews") return specOf([{ id: "review-1", reason: "AMBIGUOUS_CATEGORY", amount: "750000", merchantName: "Transfer ke rekening lain", transactionAt: "2026-09-05T15:00:00+07:00", sourceType: "BANK_EMAIL", proposalStatus: "NEEDS_REVIEW", missingFacts: ["merchant"], description: "Tujuan transfer belum jelas" }]);
    if (pathname === "/api/v1/integration-actions") return specOf([]);
    if (pathname === "/api/v1/categories") return specOf(categoryList);
    if (pathname === "/api/v1/accounts") return specOf([{ id: "account-1", name: "Jago utama", accountType: "BANK", trackingPolicy: "SPENDING_ONLY", active: true }]);
    if (pathname === "/api/v1/household") return specOf({ id: "household-1", name: "Rumah Rafi" });
    if (pathname === "/api/v1/household/members") return specOf([
      { id: "member-1", displayName: "Rafi", email: "rafi@example.test", role: "OWNER", active: true, telegramConnected: true },
      { id: "member-2", displayName: "Dina", email: "dina@example.test", role: "MEMBER", active: true, telegramConnected: false },
    ]);
    if (pathname === "/api/v1/documents") return specOf([{ id: "doc-1", status: "SUCCEEDED", documentType: "RECEIPT", sourceType: "WEB_IMAGE", createdAt: "2026-09-06T10:00:00+07:00", confidence: 0.93, linkedTransactionIds: ["tx-1"], summary: { merchant: "Pasar Minggu", amount: "185000" }, needsReview: false }]);
    if (/\/api\/v1\/documents\/[^/]+\/pages$/.test(pathname)) return specOf([{ index: 0 }, { index: 1 }]);
    if (/\/api\/v1\/documents\/[^/]+\/extraction$/.test(pathname)) return specOf([{ stage: "RECEIPT", schemaVersion: 1, validated: true, output: { merchant: "Pasar Minggu", amount: "185000" } }]);
    if (pathname === "/api/v1/merchant-aliases") return specOf([{ id: "alias-1", normalizedName: "Pasar Minggu", rawName: "PASAR MINGGU", defaultCategoryName: "Belanja rumah", autoApply: true }]);
    if (pathname === "/api/v1/known-accounts") return specOf([{ id: "known-1", institution: "Bank", displayName: "Rekening keluarga", matchHint: "1234", relationship: "HOUSEHOLD" }]);
    if (pathname === "/api/v1/operations/status") return specOf({ status: "HEALTHY", checkedAt: "2026-09-07T10:00:00+07:00", jobs: { pending: 0, failed: 0 }, reviewBacklog: 1, worker: { healthy: true }, llmGateway: { configured: true } });
    if (pathname === "/api/v1/salary/sources") return specOf([{ id: "salary-1", employer: "Richmod Labs", active: true, isPrimary: true }]);
    if (pathname === "/api/v1/bank-email-listeners") return specOf([]);
    if (pathname === "/api/v1/integrations/email-ingress") return specOf({ address: "household@example.richmod.link", status: "ACTIVE", lastReceivedAt: "2026-09-06T09:20:00+07:00" });
    if (pathname === "/api/v1/operations/interaction-weekly") return interactionWeekly();
    if (pathname === "/api/v1/admin/overview") return adminOverview();
    if (pathname === "/api/v1/admin/jobs/job-1234567890abcdef") return specOf({ id: "job-1234567890abcdef", type: "SYNC", lane: "DEFAULT", status: "SUCCEEDED", attempts: 1, maxAttempts: 3, createdAt: "2026-09-07T09:57:00Z", startedAt: "2026-09-07T09:58:00Z", finishedAt: "2026-09-07T09:58:02Z", references: {}, retries: [] });
    if (pathname === "/api/v1/admin/jobs") return specOf({ items: [{ id: "job-1234567890abcdef", status: "SUCCEEDED", type: "SYNC", lane: "DEFAULT", attempts: 1, maxAttempts: 3, startedAt: "2026-09-07T09:58:00Z", finishedAt: "2026-09-07T09:58:02Z", updatedAt: "2026-09-07T09:58:02Z" }], nextCursor: null });
    if (pathname.startsWith("/api/v1/admin/")) return specOf({ items: [], nextCursor: null });
    return undefined;
  };
}

export function createFakeApiResolver(options = {}) {
  const user = options.user ?? owner();
  const flags = options.flags ?? cycleFlags();
  const cycleResolve = options.cycle === false ? null : createCycleResolver(flags);
  const layoutResolve = options.layout === false ? null : createLayoutResolver();
  const visualResolve = options.visual === false ? null : createVisualResolver({ scenario: options.scenario ?? {}, authenticated: options.authenticated ?? true });
  const custom = options.resolve ?? null;
  return function resolveFakeApi(call) {
    const { pathname, query } = parsePath(call.path);
    const request = { pathname, path: pathname, query, search: parsePath(call.path).search, method: call.method, body: call.body ?? null, headers: call.headers ?? {}, user };
    if (isTelemetry(pathname)) return telemetryPart();
    if (isImagePath(pathname)) return imagePart();
    if (custom) {
      const customResult = custom(request);
      if (customResult !== undefined) return customResult;
    }
    if (pathname === "/api/v1/auth/me") {
      if (options.signedOut) return { status: 401, json: {} };
      if (visualResolve && options.authenticated === false) return { status: 401, json: {} };
      return specOf(user);
    }
    const fromCycle = cycleResolve ? cycleResolve(request) : undefined;
    if (fromCycle !== undefined) return fromCycle;
    const fromLayout = layoutResolve ? layoutResolve(request) : undefined;
    if (fromLayout !== undefined) return fromLayout;
    const fromVisual = visualResolve ? visualResolve(request) : undefined;
    if (fromVisual !== undefined) return fromVisual;
    const fromLedger = ledgerResolve(pathname);
    if (fromLedger !== undefined) return fromLedger;
    return specOf([]);
  };
}

export function imageBytesPart(spec) {
  const status = spec.status ?? 200;
  const isBase64 = typeof spec.text === "string" && /^[A-Za-z0-9+/=\s]+$/.test(spec.text) && spec.text.length > 0 && !spec.text.includes(" ");
  let bytes;
  if (spec.bytes) bytes = Uint8Array.from(spec.bytes);
  else if (isBase64) bytes = Uint8Array.from(Buffer.from(spec.text, "base64"));
  else bytes = new TextEncoder().encode(spec.text ?? "");
  const headers = { ...(spec.headers ?? {}), "content-type": "image/png" };
  const head = Object.entries(headers).map(([k, v]) => `${k}: ${v}\r\n`).join("") + `Content-Length: ${bytes.length}\r\nConnection: close\r\n\r\n`;
  const headBytes = new TextEncoder().encode(head);
  const all = new Uint8Array(headBytes.length + bytes.length);
  all.set(headBytes, 0);
  all.set(bytes, headBytes.length);
  return { kind: "respond", bytes: Array.from(all) };
}

export function resolveToPart(result) {
  if (result === undefined || result === null) return reply.json(200, result ?? null);
  if (typeof result === "object" && "kind" in result && (result.kind === "respond" || result.kind === "cut" || result.kind === "end" || result.kind === "send")) return result;
  if (typeof result === "object" && "status" in result && ("json" in result || "text" in result || "headers" in result)) {
    if ("json" in result) return reply.json(result.status, result.json);
    if ("text" in result && result.headers?.["content-type"]?.includes("image/png")) return imageBytesPart(result);
    return { kind: "respond", text: `HTTP/1.1 ${result.status} Status\r\n${Object.entries(result.headers ?? {}).map(([k, v]) => `${k}: ${v}\r\n`).join("")}Content-Length: ${new TextEncoder().encode(result.text ?? "").length}\r\nConnection: close\r\n\r\n${result.text ?? ""}` };
  }
  return reply.json(200, result);
}

export { owner, cycleUser, visualUser };
