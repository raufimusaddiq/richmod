import { reply } from "@anomaly/tear/mbt";

export type Tx = {
  id: string;
  type: "EXPENSE" | "INCOME";
  status: string;
  amount: string;
  merchantName: string;
  description: string;
  categoryId: string;
  categoryName: string;
  accountId: string;
  accountName: string;
  memberName: string;
  sourceType: string;
  transactionAt: string;
  updatedAt: string;
};

export type Review = {
  id: string;
  type: "EXPENSE";
  reason: string;
  amount: string;
  merchantName: string;
  transactionAt: string;
  sourceType: string;
  status: string;
  missingFacts: string[];
  suggestedCategories: { id: string; name: string; reason: string }[];
};

export type ApiState = {
  path: string;
  settleLeft: number;
  signedIn: boolean;
  ledger: Tx[];
  reviews: Review[];
  expenseDelta: string;
  pendingDelta: string | null;
  previousExpense: string;
  nextId: number;
  recordPosts: number;
  recordCount: number;
  failedLogin: boolean;
  confirmations: number;
  confirmRequested: boolean;
  lastRecord: { type: "EXPENSE" | "INCOME"; amount: string; description: string } | null;
  expectPath: string | null;
};

export type Spec = { status: number; json: unknown; headers?: Record<string, string> };

const HOUSEHOLD = { id: "household-1", name: "Rumah Rafi" };

const OWNER = {
  id: "user-1",
  displayName: "Rafi",
  email: "rafi@example.test",
  isSuperAdmin: false,
  householdName: "Rumah Rafi",
  household: { id: "household-1", role: "OWNER", name: "Rumah Rafi" },
};

const CATEGORIES = [
  { id: "cat-1", name: "Belanja rumah", amount: "1250000", active: true, slug: "belanja-rumah" },
  { id: "cat-2", name: "Transportasi", amount: "640000", active: true, slug: "transportasi" },
  { id: "cat-3", name: "Makan", amount: "420000", active: true, slug: "makan" },
  { id: "cat-4", name: "Tagihan", amount: "280000", active: true, slug: "tagihan" },
  { id: "cat-5", name: "Kesehatan", amount: "91000", active: true, slug: "kesehatan" },
];

const ACCOUNTS = [
  { id: "acc-1", name: "Jago utama", accountType: "BANK", trackingPolicy: "SPENDING_ONLY", active: true },
  { id: "acc-2", name: "BCA bersama", accountType: "BANK", trackingPolicy: "FULL_LEDGER", active: true },
];

const MEMBERS = [
  { id: "member-1", displayName: "Rafi", email: "rafi@example.test", role: "OWNER", active: true, telegramConnected: true, passwordInitialized: true },
  { id: "member-2", displayName: "Dina", email: "dina@example.test", role: "MEMBER", active: true, telegramConnected: false, passwordInitialized: true },
];

const WEALTH_ACCOUNTS = [
  { id: "wa-1", name: "Tabungan utama", institution: "Bank Jago", wealthType: "BANK", usageRole: "SAVINGS", side: "ASSET", active: true },
  { id: "wa-2", name: "Reksa dana pasar uang", institution: "Bibit", wealthType: "MUTUAL_FUND", usageRole: "INVESTMENT", side: "ASSET", active: true },
];

const SNAPSHOTS = [
  {
    id: "wealth-2",
    observedAt: "2026-09-09T15:00:00+07:00",
    netWorthIdr: "50000000",
    assetTotalIdr: "50000000",
    liabilityTotalIdr: "0",
    items: [
      { wealthAccountId: "wa-1", name: "Tabungan utama", side: "ASSET", valueIdr: "30000000" },
      { wealthAccountId: "wa-2", name: "Reksa dana pasar uang", side: "ASSET", valueIdr: "20000000" },
    ],
  },
  {
    id: "wealth-1",
    observedAt: "2026-09-08T10:00:00+07:00",
    netWorthIdr: "48000000",
    assetTotalIdr: "48000000",
    liabilityTotalIdr: "0",
    items: [
      { wealthAccountId: "wa-1", name: "Tabungan utama", side: "ASSET", valueIdr: "30000000" },
      { wealthAccountId: "wa-2", name: "Reksa dana pasar uang", side: "ASSET", valueIdr: "18000000" },
    ],
  },
];

const DAILY = Array.from({ length: 12 }, (_, index) => ({
  period: `2026-09-${String(index + 1).padStart(2, "0")}`,
  grossExpense: String((index % 4) * 80000 + 120000),
  refund: "0",
  expense: String((index % 4) * 80000 + 120000),
  income: index === 0 ? "12500000" : "0",
}));

function fixtureTransaction(index: number): Tx {
  const category = CATEGORIES[index % CATEGORIES.length];
  const incoming = index === 1;
  return {
    id: `tx-${index + 1}`,
    type: incoming ? "INCOME" : "EXPENSE",
    status: "CONFIRMED",
    amount: incoming ? "12500000" : String(45000 + index * 15000),
    merchantName: incoming ? "Gaji September" : ["Pasar Minggu", "Grab", "Warung Bu Tini"][index % 3],
    description: incoming ? "Gaji September" : ["Belanja pasar", "Perjalanan", "Makan siang"][index % 3],
    categoryId: category.id,
    categoryName: category.name,
    accountId: ACCOUNTS[index % ACCOUNTS.length].id,
    accountName: ACCOUNTS[index % ACCOUNTS.length].name,
    memberName: MEMBERS[index % MEMBERS.length].displayName,
    sourceType: "BANK_EMAIL",
    transactionAt: `2026-09-${String(28 - index).padStart(2, "0")}T09:20:00+07:00`,
    updatedAt: "2026-09-28T10:00:00Z",
  };
}

function pendingReview(): Review {
  return {
    id: "review-1",
    type: "EXPENSE",
    reason: "AMBIGUOUS_CATEGORY",
    amount: "750000",
    merchantName: "Transfer ke rekening lain",
    transactionAt: "2026-09-05T15:00:00+07:00",
    sourceType: "BANK_EMAIL",
    status: "NEEDS_REVIEW",
    missingFacts: ["category"],
    suggestedCategories: [
      { id: "cat-1", name: "Belanja rumah", reason: "MERCHANT_HISTORY" },
      { id: "cat-3", name: "Makan", reason: "RECENT" },
      { id: "cat-2", name: "Transportasi", reason: "RECENT" },
    ],
  };
}

const FIXTURE_LEDGER = [fixtureTransaction(0), fixtureTransaction(1), fixtureTransaction(2)];

function groupedDigits(digits: string) {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ".");
}

export const PUBLIC_FIXTURE_TEXT = [
  HOUSEHOLD.name,
  ...new Set(FIXTURE_LEDGER.map((tx) => tx.merchantName)),
  `Rp ${groupedDigits(FIXTURE_LEDGER.find((tx) => tx.type === "INCOME")!.amount)}`,
];

export function createInitialState(): ApiState {
  return {
    path: "/",
    settleLeft: 0,
    signedIn: false,
    ledger: [...FIXTURE_LEDGER],
    reviews: [pendingReview()],
    expenseDelta: "-900000",
    pendingDelta: null,
    previousExpense: "3500000",
    nextId: 4,
    recordPosts: 0,
    recordCount: 0,
    failedLogin: false,
    confirmations: 0,
    confirmRequested: false,
    lastRecord: null,
    expectPath: null,
  };
}

export function toPart(spec: Spec): ReturnType<typeof reply.json> {
  return reply.json(spec.status, spec.json as never) as ReturnType<typeof reply.json>;
}

function overview(state: ApiState) {
  return {
    periodKind: "CURRENT_CYCLE",
    income: "12000000",
    expense: "4500000",
    netCashflow: "7500000",
    savingsAllocated: "1000000",
    unallocatedSurplus: "6500000",
    reviewCount: state.reviews.length,
    expenseDelta: state.expenseDelta,
    previousExpense: state.previousExpense,
    previousDays: 30,
    elapsedDays: 12,
  };
}

function recordCreated(state: ApiState, body: any): Tx {
  const type = body?.type === "INCOME" ? "INCOME" : "EXPENSE";
  const amount = String(body?.amount ?? "0");
  const description = String(body?.description ?? "");
  const category = CATEGORIES[0];
  const tx: Tx = {
    id: `tx-new-${state.nextId++}`,
    type,
    status: "CONFIRMED",
    amount,
    merchantName: description,
    description,
    categoryId: category.id,
    categoryName: category.name,
    accountId: ACCOUNTS[0].id,
    accountName: ACCOUNTS[0].name,
    memberName: "Rafi",
    sourceType: "WEB_MANUAL",
    transactionAt: "2026-09-10T10:00:00+07:00",
    updatedAt: "2026-09-10T10:00:00Z",
  };
  state.ledger = [tx, ...state.ledger];
  return tx;
}

export function resolveApi(state: ApiState, call: { path: string; method: string; body?: unknown }): Spec {
  const [pathname, search = ""] = call.path.split("?", 2);
  const query = new Map(new URLSearchParams(search));
  const method = call.method;
  if (pathname === "/api/v1/telemetry/events") return { status: 204, json: null };

  if (pathname === "/api/v1/auth/login" && method === "POST") {
    const password = String((call.body as any)?.password ?? "");
    if (password !== "benar") {
      state.failedLogin = true;
      return { status: 401, json: { error: "invalid" } };
    }
    state.signedIn = true;
    state.failedLogin = false;
    return { status: 200, json: {} };
  }
  if (pathname === "/api/v1/auth/logout" && method === "POST") {
    state.signedIn = false;
    return { status: 200, json: {} };
  }
  if (pathname === "/api/v1/auth/me") {
    if (!state.signedIn) {
      return { status: 401, json: {} };
    }
    return { status: 200, json: OWNER };
  }
  if (!state.signedIn) return { status: 401, json: { error: "unauthorized" } };

  if (pathname === "/api/v1/household") return { status: 200, json: HOUSEHOLD };
  if (pathname === "/api/v1/household/members") return { status: 200, json: MEMBERS };
  if (pathname === "/api/v1/categories") return { status: 200, json: CATEGORIES };
  if (pathname === "/api/v1/accounts") return { status: 200, json: ACCOUNTS };
  if (pathname === "/api/v1/wealth/accounts") return { status: 200, json: WEALTH_ACCOUNTS };
  if (pathname === "/api/v1/reviews" && method === "GET") {
    return { status: 200, json: state.reviews, headers: { "X-Decision-Count": String(state.reviews.length) } };
  }
  if (pathname === "/api/v1/reviews/resolved") return { status: 200, json: [] };
  if (/^\/api\/v1\/reviews\/[^/]+\/confirm$/.test(pathname) && method === "POST") {
    state.reviews = [];
    state.confirmations += 1;
    return { status: 200, json: {} };
  }
  if (pathname === "/api/v1/integration-actions") return { status: 200, json: [] };
  if (pathname === "/api/v1/analytics/overview") {
    if (state.pendingDelta !== null) {
      state.expenseDelta = state.pendingDelta;
      state.pendingDelta = null;
    }
    return { status: 200, json: overview(state) };
  }
  if (pathname === "/api/v1/analytics/cycle" || pathname === "/api/v1/analytics/cycle/daily") {
    return { status: 200, json: { kind: "CURRENT_CYCLE", start: "2026-09-01", end: "2026-09-30", cycleStart: "2026-09-01", open: false, daysElapsed: 12, daysTotal: 30, daily: DAILY } };
  }
  if (pathname.startsWith("/api/v1/analytics/categories")) return { status: 200, json: CATEGORIES };
  if (pathname === "/api/v1/analytics/cashflow") return { status: 200, json: [{ period: "2026-08", income: "12500000", expense: "8100000", refund: "0", netCashflow: "4400000" }, { period: "2026-09", income: "12500000", expense: "4500000", refund: "0", netCashflow: "7500000" }] };
  if (pathname === "/api/v1/wealth/snapshots/latest") return { status: 200, json: SNAPSHOTS[0] };
  if (pathname === "/api/v1/wealth/history") return { status: 200, json: SNAPSHOTS };
  if (pathname === "/api/v1/wealth/summary") return { status: 200, json: { latest: SNAPSHOTS[0], previous: SNAPSHOTS[1], netWorthChangeIdr: "2000000", confirmedCashflowIdr: "1500000", valuationAndOtherChangeIdr: "500000" } };
  if (pathname === "/api/v1/wealth/current-cycle-savings") return { status: 200, json: null };
  if (pathname === "/api/v1/wealth/cycle-recaps" || pathname === "/api/v1/wealth/observations") return { status: 200, json: [] };
  if (pathname === "/api/v1/transactions/quick-suggestions") {
    return {
      status: 200,
      json: {
        frequent: [
          { description: "Kopi susu", amount: "25000", type: "EXPENSE", categoryId: "cat-1", accountId: "acc-1" },
          { description: "Makan siang", amount: "45000", type: "EXPENSE", categoryId: "cat-3", accountId: "acc-1" },
        ],
        recentCategories: ["cat-1", "cat-3", "cat-2"],
        descriptionMap: {},
      },
    };
  }
  if (pathname === "/api/v1/transactions" && method === "POST") {
    return { status: 200, json: recordCreated(state, call.body) };
  }
  if (pathname === "/api/v1/transactions" && method === "GET") {
    return { status: 200, json: state.ledger, headers: { "X-Total-Count": String(state.ledger.length) } };
  }
  if (/^\/api\/v1\/transactions\/[^/]+\/evidence$/.test(pathname)) return { status: 200, json: [] };
  if (/^\/api\/v1\/transactions\/[^/]+\/audit$/.test(pathname)) return { status: 200, json: [] };
  if (/^\/api\/v1\/transactions\/[^/]+$/.test(pathname) && method === "GET") {
    const id = pathname.split("/").at(-1);
    return { status: 200, json: state.ledger.find((tx) => tx.id === id) ?? state.ledger[0] };
  }
  if (pathname === "/api/v1/documents") return { status: 200, json: [] };
  if (pathname === "/api/v1/merchant-aliases") return { status: 200, json: [] };
  if (pathname === "/api/v1/known-accounts") return { status: 200, json: [] };
  if (pathname === "/api/v1/salary/sources") return { status: 200, json: [{ id: "salary-1", employer: "Richmod Labs", active: true, isPrimary: true }] };
  if (pathname === "/api/v1/bank-email-listeners" || pathname === "/api/v1/financial-email-sources") return { status: 200, json: [] };
  if (pathname === "/api/v1/integrations/email-ingress") return { status: 200, json: { address: "household@example.richmod.link", status: "ACTIVE", lastReceivedAt: "2026-09-06T09:20:00+07:00" } };
  if (pathname === "/api/v1/operations/status") return { status: 200, json: { status: "HEALTHY", checkedAt: "2026-09-07T10:00:00+07:00", jobs: { pending: 0, failed: 0 }, reviewBacklog: state.reviews.length, worker: { healthy: true }, llmGateway: { configured: true } } };
  return { status: 200, json: [] };
}
