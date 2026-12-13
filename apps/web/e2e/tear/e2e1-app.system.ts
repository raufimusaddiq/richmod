import { expect } from "@anomaly/tear/mbt";
import { makeHostForViewport } from "./support/host.ts";
import { createFakeApiResolver, resolveToPart } from "./support/fakeApi.ts";
import { makeScriptedTest, makeWebHost, type CaseDef, type Req, type State } from "./e2e1-script.ts";

const TRANSACTION = {
  id: "tx-1",
  type: "EXPENSE",
  status: "CONFIRMED",
  amount: "185000",
  merchantName: "Pasar Minggu",
  categoryName: "Belanja rumah",
  memberName: "Rafi",
  sourceType: "BANK_EMAIL",
  transactionAt: "2026-09-06T09:20:00+07:00",
  accountName: "Jago utama",
};

type Doc = Record<string, any>;

const document = (index: number, overrides: Doc = {}): Doc => ({
  id: `doc-${index}`,
  status: "SUCCEEDED",
  documentType: "RECEIPT",
  sourceType: "WEB_IMAGE",
  createdAt: "2026-09-06T10:00:00+07:00",
  confidence: 0.93,
  linkedTransactionIds: [],
  summary: { merchant: `Toko ${index}`, amount: "185000" },
  needsReview: false,
  ...overrides,
});

let docs: Doc[] = [];
let extractionFail = false;
let memberPosted = false;
let reviewsFail = false;
let adminUsersFail = false;
let authMeFail = false;
let cycleDays: Array<Record<string, string>> | null = null;
let latestWealth: any = null;
let ledger: Doc[] = [];
let overviewOverride: Doc | null = null;
let integrationActions: Doc[] = [];
let slowTransactions = false;

const WEALTH = { id: "wealth-9", netWorthIdr: "48250000", assetTotalIdr: "50000000", liabilityTotalIdr: "1750000", observedAt: "2026-09-09T15:00:00+07:00", items: [{ wealthAccountId: "wa-1", name: "Tabungan", side: "ASSET", valueIdr: "50000000" }, { wealthAccountId: "wa-3", name: "Kartu", side: "LIABILITY", valueIdr: "1750000" }] };

const REVIEWS = [{ id: "review-1", reason: "AMBIGUOUS_CATEGORY", amount: "750000", merchantName: "Transfer ke rekening lain", transactionAt: "2026-09-05T15:00:00+07:00", sourceType: "BANK_EMAIL", proposalStatus: "NEEDS_REVIEW", missingFacts: ["merchant"], description: "Tujuan transfer belum jelas" }];

const USERS = [
  { id: "user-1", displayName: "Rafi", email: "rafi@example.test", active: true, households: 1, passwordInitialized: true, googleLinked: true, isSuperAdmin: true },
  { id: "user-2", displayName: "Dina", email: "dina@example.test", active: true, households: 1, passwordInitialized: false, googleLinked: false, isSuperAdmin: false },
];

const daily = () => Array.from({ length: 6 }, (_, index) => ({ period: `2026-09-${String(index + 1).padStart(2, "0")}`, expense: String(100000 + index * 50000), refund: "0", grossExpense: String(100000 + index * 50000), income: "0" }));

function reset() {
  docs = [];
  extractionFail = false;
  memberPosted = false;
  reviewsFail = false;
  adminUsersFail = false;
  authMeFail = false;
  cycleDays = null;
  latestWealth = WEALTH;
  ledger = [TRANSACTION, { ...TRANSACTION, id: "tx-2", merchantName: "Grab" }];
  overviewOverride = null;
  integrationActions = [];
  slowTransactions = false;
}

reset();

const base = createFakeApiResolver({
  user: { id: "user-1", displayName: "Rafi", email: "rafi@example.test", isSuperAdmin: true, householdName: "Rumah Rafi", household: { role: "OWNER" } },
  resolve: (req) => {
    if (req.pathname === "/api/v1/auth/me" && authMeFail) return { status: 500, json: {} };
    if (req.pathname === "/api/v1/documents" && req.method === "GET") {
      return docs;
    }
    if (/\/api\/v1\/documents\/[^/]+\/pages$/.test(req.pathname)) return [{ index: 0 }];
    if (/\/api\/v1\/documents\/[^/]+\/extraction$/.test(req.pathname)) {
      if (extractionFail) return { status: 500, json: {} };
      return [{ stage: "RECEIPT", schemaVersion: 1, validated: true, output: { merchant: "Toko 1", amount: "185000" } }];
    }
    if (/\/api\/v1\/documents\/[^/]+\/reprocess$/.test(req.pathname)) return {};
    if (req.pathname === "/api/v1/reviews") {
      if (reviewsFail) return { status: 500, json: {} };
      return [{ id: "review-1", reason: "AMBIGUOUS_CATEGORY", amount: "750000", merchantName: "Transfer ke rekening lain", transactionAt: "2026-09-05T15:00:00+07:00", sourceType: "BANK_EMAIL", proposalStatus: "NEEDS_REVIEW", missingFacts: ["merchant"], description: "Tujuan transfer belum jelas" }];
    }
    if (req.pathname === "/api/v1/household/members" && req.method === "POST") {
      memberPosted = true;
      return { id: "member-9" };
    }
    if (req.pathname === "/api/v1/admin/users" && req.method === "GET") {
      if (adminUsersFail) return { status: 500, json: { error: "x" } };
      return USERS;
    }
    if (req.pathname === "/api/v1/admin/users/user-2" && req.method === "PATCH") return { status: 409, json: { error: "FINAL_SUPER_ADMIN_REQUIRED" } };
    if (req.pathname === "/api/v1/analytics/cycle/daily") {
      const days = cycleDays ?? daily();
      return { daily: days, daysElapsed: days.length };
    }
    if (req.pathname === "/api/v1/analytics/overview") {
      return { periodKind: "CURRENT_CYCLE", income: "12000000", expense: "4500000", netCashflow: "7500000", savingsAllocated: "1000000", unallocatedSurplus: "6500000", reviewCount: 0, ...(overviewOverride ?? {}) };
    }
    if (req.pathname === "/api/v1/transactions") return ledger;
    if (req.pathname === "/api/v1/wealth/snapshots/latest") return latestWealth;
    if (req.pathname === "/api/v1/integration-actions") return integrationActions;
    return undefined;
  },
});

function resolveBase(call: Req) {
  const search = [...call.query].map(([key, value]) => `${key}=${value}`).join("&");
  return resolveToPart(base({ path: call.pathname + (search ? `?${search}` : ""), method: call.method, body: call.body }));
}

const OBSERVE = `(() => {
  const text = (sel) => document.querySelector(sel)?.textContent?.trim() ?? null;
  const attr = (sel, name) => document.querySelector(sel)?.getAttribute(name) ?? null;
  const active = document.activeElement;
  const cards = [...document.querySelectorAll(".document-card")];
  return {
    pathname: location.pathname,
    search: location.search,
    heading: text("h1"),
    active: active ? active.tagName.toLowerCase() : null,
    activeClass: typeof active?.className === "string" ? active.className : "",
    activeLabel: active?.getAttribute("aria-label") ?? active?.textContent?.trim()?.slice(0, 80) ?? null,
    activeInDrawer: Boolean(active?.closest('[role="dialog"]')),
    toast: (() => { const node = document.querySelector(".toast"); return node ? { role: node.getAttribute("role"), live: node.getAttribute("aria-live"), glyphHidden: node.querySelector("span")?.getAttribute("aria-hidden") ?? null, close: Boolean(node.querySelector('button[aria-label="Tutup notifikasi"]')) } : null; })(),
    alertTexts: [...document.querySelectorAll('[role="alert"]')].map((node) => node.textContent?.trim().slice(0, 200) ?? ""),
    statusNodes: [...document.querySelectorAll('[role="status"]')].map((node) => ({ label: node.getAttribute("aria-label"), live: node.getAttribute("aria-live"), busy: node.getAttribute("aria-busy"), noteHidden: node.querySelector(".skeleton-note")?.getAttribute("aria-hidden") ?? null })),
    transactionRows: document.querySelectorAll(".transaction-row").length,
    heroAmount: text(".home-hero-amount"),
    dailyTooltip: text(".daily-spend .chart-tooltip"),
    wealthHref: attr("a.overview-wealth", "href"),
    wealthStrong: text("a.overview-wealth strong"),
    wealthText: text("a.overview-wealth"),
    dailyChartLabel: attr(".daily-spend [role='img']", "aria-label"),
    applicationCount: document.querySelectorAll("[role='application']").length,
    trendCaption: [...document.querySelectorAll(".overview-trend details table caption")].map((node) => node.textContent?.trim() ?? ""),
    welcomeHeading: [...document.querySelectorAll("h2")].some((node) => node.textContent?.trim() === "Mulai catat keuangan keluarga") ? "Mulai catat keuangan keluarga" : null,
    quickDialog: (() => { const node = document.querySelector("dialog.quick-record[open]"); return node ? node.textContent?.slice(0, 400) ?? "" : null; })(),
    setupNotice: (() => { const node = [...document.querySelectorAll("a.home-notice")].find((item) => /langkah setup/.test(item.textContent ?? "")); return node ? { href: node.getAttribute("href"), text: node.textContent?.trim() } : null; })(),
    documentCards: cards.length,
    documentTitles: [...document.querySelectorAll(".document-card h2")].map((node) => (node.textContent ?? "").replace(/\\s/g, " ")),
    documentCardTexts: cards.map((node) => (node.textContent ?? "").replace(/\\u00a0/g, " ")),
    needsReviewLabels: cards.map((node) => [...node.querySelectorAll("*")].filter((child) => child.children.length === 0 && child.textContent?.trim() === "Perlu ditinjau").length),
    firstImage: (() => { const node = document.querySelector(".document-card img"); return node ? { alt: node.getAttribute("alt"), loading: node.getAttribute("loading"), src: node.getAttribute("src") } : null; })(),
    showMoreCount: [...document.querySelectorAll("button")].filter((node) => node.textContent?.trim() === "Tampilkan lebih banyak").length,
    filterPressed: [...document.querySelectorAll('[role="group"][aria-label="Filter status dokumen"] button')].map((node) => (node.textContent?.trim() ?? "") + "=" + node.getAttribute("aria-pressed")),
    emptyHeading: [...document.querySelectorAll("h2")].map((node) => node.textContent?.trim()).find((value) => value === "Tidak ada dokumen pada filter ini") ?? null,
    bodyText: document.body.textContent ?? "",
    uploadHint: document.body.textContent?.includes("JPG atau PNG · maksimal 10 MB total · maksimal 10 gambar") ?? false,
    submitDisabled: (() => { const node = [...document.querySelectorAll("button")].find((item) => item.textContent?.trim() === "Unggah & kenali"); return node ? node.disabled : null; })(),
    fileInfo: document.body.textContent?.match(/\\d+ gambar · [\\d.]+ MB total/)?.[0] ?? null,
    drawerOpen: Boolean(document.querySelector('[role="dialog"][aria-label="Detail dokumen"]')),
    drawerModal: attr('[role="dialog"][aria-label="Detail dokumen"]', "aria-modal"),
    region: (() => { const node = document.querySelector('[role="region"][aria-label^="Hasil ekstraksi"]'); return node ? { label: node.getAttribute("aria-label"), tabindex: node.getAttribute("tabindex") } : null; })(),
    drawerAlert: Boolean(document.querySelector('[role="dialog"][aria-label="Detail dokumen"] [role="alert"]')),
    statusBadges: cards.map((node) => node.querySelector(".status")?.textContent?.trim() ?? null),
    tabs: [...document.querySelectorAll('[role="tablist"] [role="tab"]')].map((node) => ({ text: node.textContent?.trim(), selected: node.getAttribute("aria-selected"), tabindex: node.getAttribute("tabindex"), controls: node.getAttribute("aria-controls"), focused: document.activeElement === node })),
    tabpanelId: attr('[role="tabpanel"]', "id"),
    tabpanelText: text("#inbox-panel"),
    adminTableLabels: (() => { const row = [...document.querySelectorAll("tr")].find((node) => node.textContent?.includes("dina@example.test")); return row ? [...row.querySelectorAll("td")].map((node) => node.getAttribute("data-label")) : []; })(),
    dinaRowText: [...document.querySelectorAll("tr")].find((node) => node.textContent?.includes("dina@example.test"))?.textContent ?? null,
    rafiRowText: [...document.querySelectorAll("tr")].find((node) => node.textContent?.includes("rafi@example.test"))?.textContent ?? null,
    dialogText: document.querySelector("dialog[open]")?.textContent?.trim() ?? null,
    wrappers: [...document.querySelectorAll(".review-table-wrap, .heat-wrap")].map((node) => ({ tabindex: node.getAttribute("tabindex"), role: node.getAttribute("role"), label: node.getAttribute("aria-label") })),
    rechartsWrappers: [...document.querySelectorAll(".recharts-wrapper")].map((node) => Boolean(node.closest("[role='img'][aria-label], [aria-label]"))),
  };
})()`;

const observe = (page: any) => page.evaluate(OBSERVE);

const webHost = makeWebHost("desktop", observe);
const mobileHost = makeWebHost("mobile", observe);

const cases: CaseDef[] = [
  {
    name: "loading screen announces itself with a name and busy state, note decorative",
    viewports: ["desktop"],
    hold: ["/api/v1/transactions"],
    holdFrom: 1,
    steps: [
      { act: { kind: "goto", url: "/transactions" } },
      { act: { kind: "eval", key: "loading", expr: "[...document.querySelectorAll('[role=\"status\"]')].map(node => ({ label: node.getAttribute('aria-label'), live: node.getAttribute('aria-live'), busy: node.getAttribute('aria-busy'), noteHidden: node.querySelector('.skeleton-note')?.getAttribute('aria-hidden') ?? null }))" }, whileHeld: true },
      { act: { kind: "flag", set: { release: "/api/v1/transactions" } }, whileHeld: true },
      { act: { kind: "wait", sel: ".transaction-row" } },
    ],
    assert: (snap, obs) => {
      expect(obs.loading.find((node: any) => node.label === "Memuat data"), "status-present").toEqual({ label: "Memuat data", live: "polite", busy: "true", noteHidden: "true" });
      expect(snap.statusNodes.some((node: any) => node.label === "Memuat data"), "skeleton-gone").toEqual(false);
      expect(snap.transactionRows > 0, "rows-visible").toEqual(true);
    },
  },
  {
    name: "Periksa keyboard navigation keeps selection and focus together across all tabs",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/inbox" } },
      { act: { kind: "focus", sel: '[role="tab"]' } },
      { act: { kind: "press", key: "ArrowRight" } },
      { act: { kind: "eval", key: "afterArrow", expr: "[...document.querySelectorAll('[role=\\\"tab\\\"]')].map(node => ({ selected: node.getAttribute('aria-selected'), tabindex: node.getAttribute('tabindex'), focused: document.activeElement === node }))" } },
      { act: { kind: "press", key: "End" } },
      { act: { kind: "eval", key: "last", expr: "document.activeElement?.textContent?.trim()" } },
      { act: { kind: "press", key: "Home" } },
    ],
    assert: (snap, obs) => {
      expect(snap.tabs.length, "three-tabs").toEqual(3);
      expect(obs.last, "end-focuses-sources").toEqual("Sumber data");
      expect(snap.tabs[0].controls, "first-controls").toEqual("inbox-panel");
      expect(snap.tabpanelId, "panel-id").toEqual("inbox-panel");
      expect(obs.afterArrow[1], "arrow-right").toEqual({ selected: "true", tabindex: "0", focused: true });
      expect(snap.tabs[0], "after-home").toEqual({ text: "Menunggu · 1", selected: "true", tabindex: "0", controls: "inbox-panel", focused: true });
      expect(snap.tabs[1], "second-tabindex").toEqual({ text: "Sudah kamu periksa", selected: "false", tabindex: "-1", controls: "inbox-panel", focused: false });
    },
  },
  {
    name: "the old /reviews and /actions links keep working",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/reviews" } },
      { act: { kind: "eval", key: "reviews", expr: "location.pathname + location.search" } },
      { act: { kind: "goto", url: "/actions" } },
    ],
    assert: (snap, obs) => {
      expect(obs.reviews, "reviews-redirect").toEqual("/inbox?view=transactions");
      expect(snap.pathname, "actions-path").toEqual("/household");
      expect(new URLSearchParams(snap.search).get("tab"), "actions-tab").toEqual("sumber");
    },
  },
  {
    name: "a failed review list offers a retry, and a failed optional list never hides the reviews",
    viewports: ["desktop"],
    setup: () => { reviewsFail = true; },
    steps: [
      { act: { kind: "goto", url: "/inbox" } },
      { act: { kind: "eval", key: "failedAlert", expr: "document.querySelector('[role=\\\"alert\\\"]')?.textContent?.trim() ?? null" } },
      { act: { kind: "flag", set: { healthy: true } } },
      { act: { kind: "click", sel: 'button:has-text("Coba lagi")' } },
      { act: { kind: "wait", sel: '#inbox-panel:has-text("Transfer ke rekening lain")' } },
      { act: { kind: "eval", key: "afterRetry", expr: "document.querySelector('#inbox-panel')?.textContent?.includes('Transfer ke rekening lain') ?? false" } },
      { act: { kind: "flag", set: { categoriesFail: true } } },
      { act: { kind: "reload" } },
      { act: { kind: "wait", sel: '#inbox-panel:has-text("Transfer ke rekening lain")' } },
      { act: { kind: "eval", key: "afterReload", expr: "document.querySelector('#inbox-panel')?.textContent?.includes('Transfer ke rekening lain') ?? false" } },
    ],
    resolve: (req, s) => {
      if (req.pathname === "/api/v1/reviews") {
        if (!s.flags.healthy) return { status: 500, json: {} };
        return REVIEWS;
      }
      if (req.pathname === "/api/v1/categories") return s.flags.categoriesFail ? { status: 500, json: { error: "x" } } : undefined;
      return undefined;
    },
    assert: (_snap, obs) => {
      expect(obs.failedAlert?.includes("Data belum dapat dimuat. Coba lagi."), "failure-named").toEqual(true);
      expect(obs.afterRetry, "retry-loads").toEqual(true);
      expect(obs.afterReload, "optional-failure-keeps-reviews").toEqual(true);
    },
  },
  {
    name: "toasts and card glyphs are decorative; a toast is a polite status with a named close",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/household" } },
      { act: { kind: "click", sel: '#tambah-anggota summary' } },
      { act: { kind: "fill", sel: 'input[aria-label="Nama anggota"]', value: "Sari" } },
      { act: { kind: "fill", sel: 'input[aria-label="Email anggota"]', value: "sari@example.test" } },
      { act: { kind: "click", sel: 'button:has-text("Tambahkan")' } },
    ],
    assert: (snap) => {
      expect(snap.toast, "toast").toEqual({ role: "status", live: "polite", glyphHidden: "true", close: true });
    },
  },
  {
    name: "a transaction drawer traps Tab, closes with Escape and gives focus back",
    viewports: ["desktop", "mobile"],
    steps: [
      { act: { kind: "goto", url: "/transactions" } },
      { act: { kind: "click", sel: ".transaction-row" } },
      { act: { kind: "wait", sel: '[role="dialog"][aria-label="Detail transaksi"]' } },
      { act: { kind: "eval", key: "focusIn", expr: "Boolean(document.activeElement?.closest('[role=\\\"dialog\\\"]'))" } },
      { act: { kind: "press", key: "Tab", times: 30 } },
      { act: { kind: "eval", key: "afterTab", expr: "Boolean(document.activeElement?.closest('[role=\\\"dialog\\\"]'))" } },
      { act: { kind: "press", key: "Shift+Tab", times: 30 } },
      { act: { kind: "eval", key: "afterShiftTab", expr: "Boolean(document.activeElement?.closest('[role=\\\"dialog\\\"]'))" } },
      { act: { kind: "press", key: "Escape" } },
    ],
    assert: (snap, obs) => {
      expect(obs.focusIn, "focus-moves-in").toEqual(true);
      expect(obs.afterTab, "tab-stays-inside").toEqual(true);
      expect(obs.afterShiftTab, "shift-tab-stays-inside").toEqual(true);
      expect(snap.drawerOpen, "drawer-closed").toEqual(false);
      expect(snap.activeClass.includes("transaction-row"), "focus-returned-to-row").toEqual(true);
    },
  },
  {
    name: "every scrolling table wrapper is focusable, a named region",
    viewports: ["desktop", "mobile"],
    steps: [
      { act: { kind: "goto", url: "/analytics" } },
      { act: { kind: "eval", key: "open-details", expr: "(() => { document.querySelectorAll('details').forEach(d => { d.open = true; }); return true; })()" } },
    ],
    assert: (snap) => {
      expect(snap.wrappers.length >= 3, "at-least-three").toEqual(true);
      for (const [index, wrapper] of (snap.wrappers as any[]).entries()) {
        expect(wrapper.tabindex, `tabindex-${index}`).toEqual("0");
        expect(wrapper.role, `role-${index}`).toEqual("region");
        expect(/geser untuk semua kolom$/.test(String(wrapper.label)), `label-${index}`).toEqual(true);
      }
    },
  },
  {
    name: "the report charts are named images or links, never focusable applications",
    viewports: ["desktop", "mobile"],
    steps: [
      { act: { kind: "goto", url: "/analytics" } },
      { act: { kind: "eval", key: "open-details", expr: "(() => { document.querySelectorAll('details').forEach(d => { d.open = true; }); return true; })()" } },
    ],
    assert: (snap) => {
      expect(snap.applicationCount, "no-application-role").toEqual(0);
      expect((snap.rechartsWrappers as boolean[]).length > 0, "charts-present").toEqual(true);
      expect((snap.rechartsWrappers as boolean[]).filter((named) => !named).length, "every-chart-named").toEqual(0);
    },
  },
  {
    name: "the console keeps its eight tabs as a real tablist with arrow and Home/End keys",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/admin" } },
      { act: { kind: "eval", key: "initial", expr: "[...document.querySelectorAll('[role=tab]')].map(node => node.getAttribute('aria-selected'))" } },
      { act: { kind: "focus", sel: '[role="tab"]' } },
      { act: { kind: "press", key: "ArrowRight" } },
      { act: { kind: "eval", key: "afterArrow", expr: "({ focused: document.activeElement?.textContent?.trim() ?? null, selected: [...document.querySelectorAll('[role=\\\"tab\\\"]')].map(node => node.getAttribute('aria-selected')), search: location.search })" } },
      { act: { kind: "press", key: "End" } },
    ],
    assert: (snap, obs) => {
      expect(obs.initial[0], "first-selected").toEqual("true");
      expect(obs.afterArrow.focused, "arrow-focus").toEqual("Tinjauan");
      expect(obs.afterArrow.selected[1], "arrow-selected").toEqual("true");
      expect(obs.afterArrow.search, "arrow-url").toEqual("?tab=reviews");
      expect(snap.tabs.map((tab: any) => tab.text), "tab-labels").toEqual(["Ringkasan", "Tinjauan", "Proses", "Model AI", "Log", "Keluarga", "Pengguna", "Audit"]);
      expect(snap.tabs[0].controls, "first-controls").toEqual("admin-panel");
      expect(snap.tabpanelId, "panel-id").toEqual("admin-panel");
      expect(snap.tabs[7].selected, "end-selected").toEqual("true");
    },
  },
  {
    name: "a changed user needs confirmation, and a refused change reads as Indonesian guidance",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/admin?tab=users" } },
      { act: { kind: "click", sel: 'tr:has-text("dina@example.test") button:has-text("Nonaktifkan")' } },
      { act: { kind: "wait", sel: "dialog[open]" } },
      { act: { kind: "eval", key: "confirmText", expr: "document.querySelector('dialog[open]')?.textContent?.trim() ?? null" } },
      { act: { kind: "click", sel: "dialog[open] button:has-text('Batal')" } },
      { act: { kind: "count", key: "patchCalls", prefix: "/api/v1/admin/users/user-2" } },
      { act: { kind: "click", sel: 'tr:has-text("dina@example.test") button:has-text("Nonaktifkan")' } },
      { act: { kind: "click", sel: 'dialog[open] button[type="submit"]' } },
    ],
    assert: (snap, obs, state) => {
      expect(obs.confirmText.includes("Nonaktifkan dina@example.test?"), "confirm-names-user").toEqual(true);
      expect(state.flags.patchCalls, "cancel-changes-nothing").toEqual([]);
      expect(snap.alertTexts.some((text: string) => text.includes("Harus tersisa minimal satu Super Admin aktif.")), "409-guidance").toEqual(true);
      expect(snap.dinaRowText?.includes("Belum"), "row-still-there").toEqual(true);
    },
  },
  {
    name: "a failed list shows the failure with a retry instead of Memuat forever",
    viewports: ["desktop"],
    setup: () => { adminUsersFail = true; },
    steps: [
      { act: { kind: "goto", url: "/admin?tab=users" } },
      { act: { kind: "eval", key: "failed", expr: "({ alert: document.querySelector('[role=\\\"alert\\\"]')?.textContent?.trim() ?? null, stillLoading: document.body.textContent.includes('Memuat pengguna…') })" } },
      { act: { kind: "count", key: "reviewCallsBefore", prefix: "/api/v1/reviews" } },
      { act: { kind: "flag", set: { healthy: true } } },
      { act: { kind: "click", sel: 'button:has-text("Coba lagi")' } },
      { act: { kind: "count", key: "reviewCallsAfter", prefix: "/api/v1/reviews" } },
    ],
    resolve: (req, s) => (req.pathname === "/api/v1/admin/users" ? (s.flags.healthy ? USERS : { status: 500, json: { error: "x" } }) : undefined),
    assert: (snap, obs) => {
      expect(obs.failed.alert?.includes("Tidak dapat memuat data."), "failure-named").toEqual(true);
      expect(obs.failed.stillLoading, "not-stuck-loading").toEqual(false);
      expect(snap.dinaRowText !== null, "dina-row-visible").toEqual(true);
    },
  },
  {
    name: "tables keep their column labels on every cell so a stacked phone row still names its values",
    viewports: ["desktop", "mobile"],
    steps: [{ act: { kind: "goto", url: "/admin?tab=users" } }],
    assert: (snap) => {
      expect(snap.adminTableLabels, "data-labels").toEqual(["Pengguna", "Email", "Status", "Keluarga", "Kata sandi", "Peran", "Aksi"]);
      expect(snap.rafiRowText?.includes("Diatur · Google"), "google-linked-vs-inactive").toEqual(true);
      expect(snap.dinaRowText?.includes("Belum"), "inactive-password").toEqual(true);
    },
  },
  {
    name: "a session that cannot be read says so with a retry, and a retry recovers the console",
    viewports: ["desktop"],
    setup: () => { authMeFail = true; },
    steps: [
      { act: { kind: "goto", url: "/admin" } },
      { act: { kind: "eval", key: "failed", expr: "document.querySelector('[role=\\\"alert\\\"]')?.textContent?.trim() ?? null" } },
      { act: { kind: "flag", set: { meHealthy: true } } },
      { act: { kind: "click", sel: 'button:has-text("Coba lagi")' } },
    ],
    resolve: (req, s) => (req.pathname === "/api/v1/auth/me" && s.flags.meHealthy ? { id: "user-1", displayName: "Rafi", email: "rafi@example.test", isSuperAdmin: true, householdName: "Rumah Rafi", household: { role: "OWNER" } } : undefined),
    assert: (snap, obs) => {
      expect(obs.failed?.includes("Sesi belum dapat diperiksa"), "session-failure-named").toEqual(true);
      expect(snap.tabs.length, "tablist-visible").toEqual(8);
    },
  },
  {
    name: "the list shows twelve at a time behind one show-more, with lazy previews",
    viewports: ["desktop", "mobile"],
    setup: () => { docs = Array.from({ length: 30 }, (_, index) => document(index + 1)); },
    steps: [
      { act: { kind: "goto", url: "/documents" } },
      { act: { kind: "eval", key: "before", expr: "({ cards: document.querySelectorAll('.document-card').length, more: [...document.querySelectorAll('button')].filter(node => node.textContent?.trim() === 'Tampilkan lebih banyak').length, image: (() => { const node = document.querySelector('.document-card img'); return node ? { alt: node.getAttribute('alt'), loading: node.getAttribute('loading'), src: node.getAttribute('src') } : null; })() })" } },
      { act: { kind: "click", sel: ".document-more button" } },
    ],
    assert: (snap, obs) => {
      expect(obs.before.cards, "twelve-first").toEqual(12);
      expect(obs.before.more, "single-pagination").toEqual(1);
      expect(obs.before.image, "lazy-preview").toEqual({ alt: "Pratinjau dokumen keuangan", loading: "lazy", src: "/api/v1/documents/doc-1/thumbnail" });
      expect(snap.documentCards, "twenty-four-after").toEqual(24);
    },
  },
  {
    name: "status filters expose their state and say when nothing loaded matches",
    viewports: ["desktop"],
    setup: () => { docs = [document(1), document(2)]; },
    steps: [
      { act: { kind: "goto", url: "/documents" } },
      { act: { kind: "eval", key: "initialPressed", expr: "[...document.querySelectorAll(\"[role=group][aria-label='Filter status dokumen'] button\")].map(node => (node.textContent?.trim() ?? '') + '=' + node.getAttribute('aria-pressed'))" } },
      { act: { kind: "click", sel: '[role="group"][aria-label="Filter status dokumen"] button:has-text("Gagal")' } },
    ],
    assert: (snap, obs) => {
      expect(obs.initialPressed.includes("Semua=true"), "all-pressed").toEqual(true);
      expect(snap.filterPressed.includes("Gagal=true"), "failed-pressed").toEqual(true);
      expect(snap.filterPressed.filter((entry: string) => entry.endsWith("=true")).length, "one-pressed").toEqual(1);
      expect(snap.emptyHeading, "empty-heading").toEqual("Tidak ada dokumen pada filter ini");
    },
  },
  {
    name: "a failed card never claims success, Indonesian labels, reprocess posts",
    viewports: ["desktop"],
    setup: () => {
      docs = [document(1, { status: "FAILED", confidence: 0.9, summary: { merchant: "Tidak boleh tampil", amount: "1000" } }), document(2, { status: "EXTRACTED" })];
    },
    steps: [
      { act: { kind: "goto", url: "/documents" } },
      { act: { kind: "click", sel: ".document-card", nth: 0 } },
      { act: { kind: "wait", sel: '[role="dialog"][aria-label="Detail dokumen"]' } },
      { act: { kind: "click", sel: '[role="dialog"][aria-label="Detail dokumen"] button:has-text("Proses ulang")' } },
      { act: { kind: "count", key: "reprocessCalls", prefix: "/api/v1/documents/doc-1/reprocess" } },
    ],
    assert: (snap, _obs, state) => {
      expect(snap.documentCardTexts[0]?.includes("Dokumen belum berhasil dibaca."), "failed-message").toEqual(true);
      expect(snap.documentCardTexts[0]?.includes("Tidak boleh tampil"), "no-payment-summary").toEqual(false);
      expect(snap.documentCardTexts[0]?.includes("Keyakinan ekstraksi"), "no-score").toEqual(false);
      expect(snap.documentCardTexts[1]?.includes("Terbaca"), "extracted-label").toEqual(true);
      expect(/WEB_IMAGE|EXTRACTED/.test(snap.bodyText), "no-internal-terms").toEqual(false);
      expect(state.flags.reprocessCalls.filter((path: string) => path.endsWith("/reprocess")), "reprocess-posted").toEqual(["/api/v1/documents/doc-1/reprocess"]);
    },
  },
  {
    name: "upload waits for a file and states the limits up front",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/documents" } },
      { act: { kind: "eval", key: "before", expr: "(() => { const node = [...document.querySelectorAll('button')].find(item => item.textContent?.trim() === 'Unggah & kenali'); return { hint: document.body.textContent.includes('JPG atau PNG · maksimal 10 MB total · maksimal 10 gambar'), disabled: node ? node.disabled : null }; })()" } },
      { act: { kind: "upload", sel: 'input[type="file"]', name: "struk.png", mimeType: "image/png", base64: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=" } },
    ],
    assert: (snap, obs) => {
      expect(obs.before.hint, "limits").toEqual(true);
      expect(obs.before.disabled, "disabled-before-file").toEqual(true);
      expect(/1 gambar ·/.test(String(snap.fileInfo)), "file-info").toEqual(true);
      expect(snap.submitDisabled, "enabled-after-file").toEqual(false);
    },
  },
  {
    name: "the document drawer is a labelled modal and extraction text is a named, focusable region",
    viewports: ["desktop", "mobile"],
    setup: () => { docs = [document(1)]; },
    steps: [
      { act: { kind: "goto", url: "/documents" } },
      { act: { kind: "click", sel: ".document-card", nth: 0 } },
      { act: { kind: "wait", sel: '[role="dialog"][aria-label="Detail dokumen"]' } },
      { act: { kind: "click", sel: '[role="dialog"][aria-label="Detail dokumen"] summary:has-text("Detail teknis")' } },
      { act: { kind: "eval", key: "open", expr: "(() => { const node = document.querySelector('[role=\\\"region\\\"][aria-label^=\\\"Hasil ekstraksi\\\"]'); return { modal: document.querySelector('[role=\\\"dialog\\\"][aria-label=\\\"Detail dokumen\\\"]')?.getAttribute('aria-modal') ?? null, region: node ? { label: node.getAttribute('aria-label'), tabindex: node.getAttribute('tabindex') } : null }; })()" } },
      { act: { kind: "press", key: "Escape" } },
      { act: { kind: "advanceTime", ms: 500 } },
      { act: { kind: "waitGone", sel: '[role="dialog"][aria-label="Detail dokumen"]' } },
    ],
    assert: (snap, obs) => {
      expect(obs.open.modal, "modal").toEqual("true");
      expect(obs.open.region, "region").toEqual({ label: "Hasil ekstraksi, geser untuk semua isi", tabindex: "0" });
      expect(snap.drawerOpen, "closed").toEqual(false);
      expect(snap.activeClass.includes("document-card"), "focus-back-to-card").toEqual(true);
    },
  },
  {
    name: "a failed list can be retried and a failed drawer load says so",
    viewports: ["desktop"],
    setup: () => { docs = [document(1)]; },
    steps: [
      { act: { kind: "goto", url: "/documents" } },
      { act: { kind: "eval", key: "listFailed", expr: "Boolean(document.querySelector('[role=\\\"alert\\\"]'))" } },
      { act: { kind: "flag", set: { listHealthy: true } } },
      { act: { kind: "click", sel: 'button:has-text("Coba lagi")' } },
      { act: { kind: "wait", sel: ".document-card" } },
      { act: { kind: "eval", key: "afterRetry", expr: "document.querySelectorAll('.document-card').length" } },
      { act: { kind: "flag", set: { extractionFails: true } } },
      { act: { kind: "click", sel: ".document-card", nth: 0 } },
      { act: { kind: "wait", sel: '[role="dialog"][aria-label="Detail dokumen"] [role="alert"]' } },
    ],
    resolve: (req, s) => {
      if (req.pathname === "/api/v1/documents") return s.flags.listHealthy ? undefined : { status: 500, json: {} };
      if (/\/extraction$/.test(req.pathname)) return s.flags.extractionFails ? { status: 500, json: {} } : undefined;
      return undefined;
    },
    assert: (snap, obs) => {
      expect(obs.listFailed, "list-failure-shown").toEqual(true);
      expect(obs.afterRetry, "retry-loads").toEqual(1);
      expect(snap.drawerAlert, "drawer-alert").toEqual(true);
    },
  },
  {
    name: "a card title names the merchant and amount, counts extra rows, falls back to source and date",
    viewports: ["desktop"],
    setup: () => {
      docs = [
        document(1, { documentType: "EWALLET_SCREENSHOT", summary: { transactions: [{ merchant: "Kopi Kenangan", amount: "45000" }, { merchant: "X", amount: "1" }] } }),
        document(2, { summary: { merchant: "Toko", total: "45000.00" } }),
        document(3, { summary: { merchant: "Toko tanpa jumlah", total: "abc" } }),
        document(4, { status: "FAILED", summary: { transactions: [{ merchant: "Z" }] } }),
      ];
    },
    steps: [{ act: { kind: "goto", url: "/documents" } }],
    assert: (snap) => {
      expect(snap.documentTitles[0], "first").toEqual("Kopi Kenangan · Rp 45.000 · 2 transaksi");
      expect(snap.documentTitles[1], "second").toEqual("Toko · Rp 45.000");
      expect(snap.documentTitles[2], "third").toEqual("Toko tanpa jumlah");
      expect(/^Unggahan web 6 Sep 2026/.test(String(snap.documentTitles[3])), "failed-fallback").toEqual(true);
    },
  },
  {
    name: "the drawer shows a payment-neutral summary line and the shared labels",
    viewports: ["desktop"],
    setup: () => { docs = [document(1, { status: "NEEDS_REVIEW", needsReview: true, summary: { merchant: "Indomaret", total: "34000" } })]; },
    steps: [{ act: { kind: "goto", url: "/documents" } }],
    assert: (snap) => {
      expect(snap.documentCardTexts[0]?.includes("Indomaret · Rp 34.000"), "summary-line").toEqual(true);
      expect(snap.statusBadges[0], "badge").toEqual("Perlu ditinjau");
      expect(snap.needsReviewLabels[0], "no-second-label").toEqual(1);
    },
  },
  {
    name: "a failed section is named and the rest of Beranda stays",
    viewports: ["desktop", "mobile"],
    setup: () => { latestWealth = { status: 500 }; },
    resolve: (req) => (req.pathname === "/api/v1/wealth/snapshots/latest" ? { status: 500, json: {} } : undefined),
    steps: [{ act: { kind: "goto", url: "/" } }],
    assert: (snap) => {
      expect(snap.alertTexts.some((text: string) => text.includes("Belum termuat: kekayaan. Bagian lain tetap ditampilkan.")), "named-failure").toEqual(true);
      expect(Boolean(snap.heroAmount), "figures-render").toEqual(true);
      expect(snap.transactionRows, "ledger").toEqual(2);
    },
  },
  {
    name: "a cycle that repeats a day of month shows the hovered date in the daily tooltip",
    viewports: ["desktop"],
    setup: () => {
      cycleDays = ["2026-10-23", "2026-10-24", "2026-11-22", "2026-11-23"].map((period, index) => ({ period, expense: String(100000 * (index + 1)), refund: "0", grossExpense: String(100000 * (index + 1)), income: "0" }));
    },
    steps: [
      { act: { kind: "goto", url: "/" } },
      { act: { kind: "hover", sel: ".daily-spend .recharts-bar-rectangle", nth: 3 } },
      { act: { kind: "advanceTime", ms: 64 } },
    ],
    assert: (snap) => {
      expect(String(snap.dailyTooltip).includes("23 Nov 2026"), "tooltip-date").toEqual(true);
    },
  },
  {
    name: "the dashboard asks for the current cycle and offers no photo upload of its own",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/" } },
      { act: { kind: "wait", sel: ".home-hero-amount" } },
      { act: { kind: "count", key: "categoryCalls", prefix: "/api/v1/analytics/categories" } },
    ],
    assert: (snap, _obs, state) => {
      expect(state.flags.categoryCalls.some((path: string) => path.includes("period=current_cycle")), "categories-current-cycle").toEqual(true);
      expect(snap.bodyText.includes("Unggah bukti"), "no-photo-upload").toEqual(false);
    },
  },
  {
    name: "the wealth card links to the exact snapshot it summarises, and says so when none exists",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/" } },
      { act: { kind: "wait", sel: "a.overview-wealth" } },
      { act: { kind: "eval", key: "withSnapshot", expr: "(() => { const node = document.querySelector('a.overview-wealth'); return { href: node?.getAttribute('href') ?? null, text: node?.textContent ?? '' }; })()" } },
      { act: { kind: "flag", set: { noWealth: true } } },
      { act: { kind: "reload" } },
      { act: { kind: "wait", sel: "a.overview-wealth" } },
    ],
    resolve: (req, s) => (req.pathname === "/api/v1/wealth/snapshots/latest" && s.flags.noWealth ? null : undefined),
    assert: (snap, obs) => {
      expect(obs.withSnapshot.href, "exact-snapshot").toEqual("/wealth?snapshotId=wealth-9");
      expect(obs.withSnapshot.text.includes("9 Sep 2026"), "indonesian-date").toEqual(true);
      expect(snap.wealthHref, "no-snapshot-href").toEqual("/wealth");
      expect(snap.wealthStrong, "dash-amount").toEqual("—");
    },
  },
  {
    name: "the daily chart is a named image with a value table behind it",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/" } },
      { act: { kind: "wait", sel: ".daily-spend [role='img']" } },
      { act: { kind: "click", sel: ".overview-trend details summary" } },
    ],
    assert: (snap) => {
      expect(/.+/.test(String(snap.dailyChartLabel)), "chart-named").toEqual(true);
      expect(snap.applicationCount, "no-application-role").toEqual(0);
      expect(snap.trendCaption.includes("Pengeluaran bersih harian"), "caption").toEqual(true);
    },
  },
  {
    name: "with no data it welcomes the household, and Foto bukti opens the photo flow",
    viewports: ["desktop", "mobile"],
    setup: () => { ledger = []; overviewOverride = { income: "0", expense: "0", netCashflow: "0", savingsAllocated: "0", unallocatedSurplus: "0" }; },
    steps: [
      { act: { kind: "goto", url: "/" } },
      { act: { kind: "click", sel: 'button:has-text("Foto bukti")' } },
    ],
    assert: (snap) => {
      expect(snap.welcomeHeading, "welcome").toEqual("Mulai catat keuangan keluarga");
      expect(/10 MB/.test(String(snap.quickDialog)), "photo-dialog").toEqual(true);
    },
  },
  {
    name: "saving a transaction elsewhere refreshes the dashboard",
    viewports: ["desktop"],
    steps: [
      { act: { kind: "goto", url: "/" } },
      { act: { kind: "wait", sel: ".home-hero-amount" } },
      { act: { kind: "count", key: "overviewBefore", prefix: "/api/v1/analytics/overview" } },
      { act: { kind: "eval", key: "dispatch", expr: "(() => { window.dispatchEvent(new CustomEvent('richmod:transaction-created', { detail: { id: 'tx-9' } })); return true; })()" } },
      { act: { kind: "count", key: "overviewAfter", prefix: "/api/v1/analytics/overview" } },
    ],
    assert: (_snap, _obs, state) => {
      expect(state.flags.overviewAfter.length > state.flags.overviewBefore.length, "refetched").toEqual(true);
    },
  },
  {
    name: "setup work waiting is offered to the owner with a link to the right tab",
    viewports: ["desktop"],
    setup: () => { integrationActions = [{ id: "a1" }, { id: "a2" }]; },
    steps: [
      { act: { kind: "goto", url: "/" } },
      { act: { kind: "wait", sel: "a.home-notice" } },
    ],
    assert: (snap) => {
      expect(snap.setupNotice?.href, "notice-href").toEqual("/household?tab=sumber#tindakan");
      expect(/2 langkah setup atau pemrosesan butuh perhatian/.test(String(snap.setupNotice?.text)), "notice-text").toEqual(true);
    },
  },
];

export default makeScriptedTest({ id: "web-app-e2e1", hosts: { desktop: webHost, mobile: mobileHost }, cases, resolveBase, reset, maxSteps: 200 });
