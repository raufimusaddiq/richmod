import { test, expect, reply } from "../support/fixtures.js";
import { idr, transaction } from "../support/data.js";

const dailyRow = (period, income = "0", grossExpense = "0", refund = "0") => ({ period, income, grossExpense, refund, expense: String(BigInt(grossExpense) - BigInt(refund)), netCashflow: String(BigInt(income) - BigInt(grossExpense) + BigInt(refund)) });
const boundedCycle = { kind: "CURRENT_CYCLE", start: "2026-08-25", end: "2026-09-25", open: false, configured: true };
const openCycle = { kind: "CURRENT_CYCLE", start: "2026-08-25", open: true, configured: true };
const calendarCycle = { kind: "CALENDAR_MONTH", start: "2026-09-01", end: "2026-10-01", open: false, configured: false };
const overview = (overrides = {}) => ({ periodKind: "CURRENT_CYCLE", periodStart: "2026-08-25", periodEnd: "2026-09-25", income: "13500000", expense: "3700000", netCashflow: "9800000", savingsAllocated: "1000000", unallocatedSurplus: "8800000", confirmedCount: 14, reviewCount: 0, ...overrides });
const boundedDays = [
  dailyRow("2026-08-25", "12000000", "500000"),
  dailyRow("2026-08-26", "0", "300000", "50000"),
  dailyRow("2026-08-27", "0", "200000"),
  dailyRow("2026-08-28", "0", "150000"),
  dailyRow("2026-08-29", "0", "100000"),
  dailyRow("2026-08-30", "0", "400000"),
  dailyRow("2026-08-31", "0", "250000"),
  dailyRow("2026-09-01", "0", "350000"),
  dailyRow("2026-09-02", "0", "200000"),
  dailyRow("2026-09-03", "0", "300000"),
  dailyRow("2026-09-04", "0", "150000"),
  dailyRow("2026-09-05", "1500000", "500000"),
  dailyRow("2026-09-06", "0", "250000"),
  dailyRow("2026-09-07", "0", "100000"),
];
const snapshot = { id: "wealth-9", netWorthIdr: "48250000", assetTotalIdr: "50000000", liabilityTotalIdr: "1750000", observedAt: "2026-09-09T15:00:00+07:00", items: [{ wealthAccountId: "wa-1", name: "Tabungan", side: "ASSET", valueIdr: "50000000" }, { wealthAccountId: "wa-3", name: "Kartu", side: "LIABILITY", valueIdr: "1750000" }] };

function homeApi(api, { latest = snapshot, ledger = [transaction("tx-1"), transaction("tx-2", "Grab")], days = boundedDays, cycle = boundedCycle, overviewOverrides = {} } = {}) {
  api.use(({ path }) => {
    if (path === "/api/v1/analytics/overview") return overview(overviewOverrides);
    if (path === "/api/v1/analytics/cycle/daily") return { daily: days, daysElapsed: days.length };
    if (path === "/api/v1/analytics/categories") return [{ id: "c1", name: "Belanja rumah", amount: "2100000" }];
    if (path === "/api/v1/analytics/cycle") return cycle;
    if (path === "/api/v1/transactions") return ledger;
    if (path === "/api/v1/wealth/snapshots/latest") return latest;
    return undefined;
  });
}

test("a failed section is named and the rest of Beranda stays", async ({ page, api }) => {
  homeApi(api);
  api.on("/api/v1/wealth/snapshots/latest", () => reply({}, { status: 500 }));
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.getByRole("alert").filter({ hasText: "Belum termuat: kekayaan. Bagian lain tetap ditampilkan." })).toBeVisible();
  await expect(page.locator(".home-hero-amount"), "the figures still render").toBeVisible();
  await expect(page.locator(".transaction-row")).toHaveCount(2);
});

test("a failed daily section is named and the figure stays", async ({ page, api }) => {
  homeApi(api);
  api.on("/api/v1/analytics/cycle/daily", () => reply({}, { status: 500 }));
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.getByRole("alert").filter({ hasText: "pengeluaran harian" })).toBeVisible();
  await expect(page.getByText(/Pengeluaran harian belum termuat/)).toBeVisible();
  await expect(page.locator(".home-hero-amount")).toHaveText(idr("8800000"));
});

test("bounded cycle: hero is the unallocated surplus, the estimate and breakdown explain it, and the chart runs net cashflow including later income", async ({ page, api }) => {
  const previousCycleCashflow = boundedDays.map((_, i) => String(10000000 - i * 100000));
  homeApi(api, { overviewOverrides: { previousCycleCashflow } });
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator(".home-hero-amount"), "hero is income minus savings minus expense").toHaveText(idr("8800000"));
  const chip = page.getByRole("link", { name: /Periode 25 Agustus 2026 sampai 24 September 2026/ });
  await expect(chip).toHaveAttribute("href", "/analytics?view=cycle&cycle=2026-08-25");
  await expect(chip).toContainText("25 Agustus 2026 sampai 24 September 2026");
  await expect(page.locator(".home-estimate")).toHaveText(`Sekitar ${idr("488888")} per hari`);
  await expect(page.getByText(/18 hari tersisa/)).toBeVisible();
  await page.locator(".home-balance-details summary").click();
  const breakdown = page.locator(".home-open-breakdown");
  await expect(breakdown).toContainText("Masuk");
  await expect(breakdown).toContainText(idr("13500000"));
  await expect(breakdown).toContainText("Keluar");
  await expect(breakdown).toContainText(idr("3700000"));
  await expect(breakdown).toContainText("Sudah ditabung");
  await expect(breakdown).toContainText(idr("1000000"));
  await expect(breakdown).toContainText("Belum dialokasikan");
  await expect(breakdown).toContainText(idr("8800000"));
  await expect(page.getByRole("button", { name: "Sisa sebelum tabungan" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("button", { name: "Pengeluaran harian" })).toHaveAttribute("aria-pressed", "false");
  const chart = page.locator(".home-chart-focus");
  await expect(chart).toHaveAttribute("aria-label", new RegExp(`7 Sep 2026.*${idr("9800000")}`));
  await chart.focus();
  await page.keyboard.press("ArrowLeft");
  await expect(chart).toHaveAttribute("aria-label", new RegExp(`6 Sep 2026.*${idr("9900000")}`));
  await expect(page.locator(".home-chart-tooltip")).toContainText("6 Sep 2026");
  await expect(page.locator(".home-chart-tooltip")).toContainText(`Siklus lalu: ${idr("8800000")}`);
  await page.keyboard.press("ArrowRight");
  await expect(page.locator(".home-chart-tooltip")).toContainText("7 Sep 2026");
  await page.keyboard.press("Escape");
  await expect(page.locator(".home-chart-tooltip")).toHaveCount(0);
  await page.locator(".home-daily-table summary").click();
  const beforeIncome = page.locator(".home-daily-table tbody tr", { hasText: "4 Sep 2026" });
  const afterIncome = page.locator(".home-daily-table tbody tr", { hasText: "5 Sep 2026" });
  await expect(beforeIncome).toContainText(idr("9150000"));
  await expect(afterIncome).toContainText(idr("10150000"), "the later income raises the running sisa despite that day's expense");
});

test("the expense toggle shows daily bars as a named image with the value table behind it", { tag: "@desktop-only" }, async ({ page, api }) => {
  homeApi(api);
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator(".daily-spend")).toHaveCount(0);
  await page.getByRole("button", { name: "Pengeluaran harian" }).click();
  await expect(page.getByRole("button", { name: "Pengeluaran harian" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("button", { name: "Sisa sebelum tabungan" })).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator(".daily-spend .recharts-bar-rectangle").first()).toBeVisible();
  const chart = page.locator(".daily-spend [role='img']").first();
  await expect(chart).toHaveAttribute("aria-label", /pengeluaran harian/i);
  expect(await page.locator("[role='application']").count(), "no chart switches screen readers out of browse mode").toBe(0);
  await page.locator(".daily-spend .recharts-bar-rectangle").last().hover();
  const tooltip = page.locator(".daily-spend .chart-tooltip");
  await expect(tooltip).toContainText("7 Sep 2026");
  await expect(tooltip).toContainText(idr("100000"));
  await page.locator(".home-daily-table summary").click();
  await expect(page.locator(".home-daily-table")).toContainText("Pengeluaran bersih harian");
  await expect(page.locator(".home-daily-table")).toContainText("Sisa sebelum tabungan");
  await page.getByRole("button", { name: "Sisa sebelum tabungan" }).click();
  await expect(page.locator(".home-chart-focus")).toBeVisible();
});

test("a cycle that repeats a day of month shows the full date in both chart tooltips", { tag: "@desktop-only" }, async ({ page, api }) => {
  const days = [dailyRow("2026-10-23", "12000000", "100000"), dailyRow("2026-10-24", "0", "200000"), dailyRow("2026-11-22", "0", "300000"), dailyRow("2026-11-23", "0", "400000")];
  homeApi(api, { days, cycle: { kind: "CURRENT_CYCLE", start: "2026-10-23", end: "2026-11-24", open: false, configured: true }, overviewOverrides: { income: "12000000", expense: "1000000", netCashflow: "11000000", savingsAllocated: "1000000", unallocatedSurplus: "10000000", periodStart: "2026-10-23", periodEnd: "2026-11-24", confirmedCount: 4 } });
  await page.goto("/", { waitUntil: "networkidle" });
  const chart = page.locator(".home-chart-focus");
  await chart.focus();
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await expect(page.locator(".home-chart-tooltip")).toContainText("23 Okt 2026");
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  await expect(page.locator(".home-chart-tooltip")).toContainText("23 Nov 2026");
  await page.getByRole("button", { name: "Pengeluaran harian" }).click();
  await page.locator(".daily-spend .recharts-bar-rectangle").last().hover();
  await expect(page.locator(".daily-spend .chart-tooltip")).toContainText("23 Nov 2026");
});

test("the per-day estimate disappears when the overview period does not match the cycle", async ({ page, api }) => {
  homeApi(api);
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator(".home-estimate")).toBeVisible();
  api.on("/api/v1/analytics/overview", () => overview({ periodStart: "2026-08-01" }));
  await page.reload({ waitUntil: "networkidle" });
  await expect(page.locator(".home-estimate"), "a mismatched periodStart suppresses the estimate").toHaveCount(0);
  api.on("/api/v1/analytics/overview", () => { const data = overview(); delete data.periodStart; delete data.period; return data; });
  await page.reload({ waitUntil: "networkidle" });
  await expect(page.locator(".home-estimate"), "a missing periodStart suppresses the estimate").toHaveCount(0);
  api.on("/api/v1/analytics/overview", () => overview({ periodEnd: "2026-09-26" }));
  await page.reload({ waitUntil: "networkidle" });
  await expect(page.locator(".home-estimate"), "a mismatched periodEnd suppresses the estimate").toHaveCount(0);
  api.on("/api/v1/analytics/overview", () => overview());
  await page.reload({ waitUntil: "networkidle" });
  await expect(page.locator(".home-estimate"), "matching periods show the estimate again").toBeVisible();
});

test("an open cycle shows no per-day estimate and its chip opens the cycle in Pola", async ({ page, api }) => {
  homeApi(api, { cycle: openCycle, overviewOverrides: { periodEnd: "2026-09-08" } });
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator(".home-hero-amount")).toHaveText(idr("8800000"));
  await expect(page.locator(".home-estimate")).toHaveCount(0);
  const chip = page.getByRole("link", { name: /Periode Sejak 25 Agustus 2026/ });
  await expect(chip).toHaveAttribute("href", "/analytics?view=cycle&cycle=2026-08-25");
  await expect(chip).toContainText("Sejak 25 Agustus 2026");
  await expect(page.locator(".home-chart-focus")).toBeVisible();
});

test("a calendar month chip opens the calendar view in Pola", async ({ page, api }) => {
  homeApi(api, { cycle: calendarCycle, overviewOverrides: { periodKind: "CALENDAR_MONTH", periodStart: "2026-09-01", periodEnd: "2026-10-01" } });
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator(".home-estimate")).toHaveCount(0);
  const chip = page.getByRole("link", { name: /Periode 1 September 2026 sampai 30 September 2026/ });
  await expect(chip).toHaveAttribute("href", "/analytics?view=calendar&from=2026-09&to=2026-09");
  await expect(chip).toContainText("1 September 2026 sampai 30 September 2026");
});

test("the checks card shows the overview review total beside its one-row preview", async ({ page, api }) => {
  homeApi(api, { ledger: [transaction("tx-pending", "Toko pending", { status: "NEEDS_REVIEW" }), transaction("tx-1")], overviewOverrides: { reviewCount: 7 } });
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.getByRole("heading", { name: "Perlu diperiksa" })).toBeVisible();
  const inbox = page.getByRole("link", { name: /7 catatan/ });
  await expect(inbox, "the header count is the overview total, not the preview length").toHaveAttribute("href", "/inbox?view=transactions");
  await expect(page.locator(".transaction-row")).toHaveCount(2);
  await expect(page.locator(".home-review-open")).toHaveCount(1);
  await expect(page.locator(".home-review-open")).toContainText("Toko pending");
  await expect(page.locator(".home-review-open")).toHaveAttribute("href", "/inbox?view=transactions");
});

test("the dashboard asks for the current cycle and offers no photo upload of its own", { tag: "@desktop-only" }, async ({ page, api }) => {
  homeApi(api);
  await page.goto("/", { waitUntil: "networkidle" });
  await page.locator(".home-hero-amount").waitFor();
  expect(api.calls("/api/v1/analytics/categories").some(request => request.query.get("period") === "current_cycle")).toBe(true);
  await expect(page.getByText("Unggah bukti"), "+ Catat owns photo upload").toHaveCount(0);
});

test("the wealth card links to the exact snapshot it summarises, and says so when none exists", { tag: "@desktop-only" }, async ({ page, api }) => {
  homeApi(api);
  await page.goto("/", { waitUntil: "networkidle" });
  test.skip(page.viewportSize().width <= 680, "the phone layout hides the wealth card");
  await expect(page.locator("a.overview-wealth")).toHaveAttribute("href", "/wealth?snapshotId=wealth-9");
  await expect(page.locator("a.overview-wealth"), "the date uses the shared Indonesian formatter").toContainText("9 Sep 2026");
  homeApi(api, { latest: null });
  await page.reload({ waitUntil: "networkidle" });
  await expect(page.locator("a.overview-wealth")).toHaveAttribute("href", "/wealth");
  await expect(page.locator("a.overview-wealth strong")).toHaveText("—");
});

test("with no data it welcomes the household, and 'Foto bukti' opens the photo flow", async ({ page, api }) => {
  homeApi(api, { ledger: [], overviewOverrides: { income: "0", expense: "0", netCashflow: "0", savingsAllocated: "0", unallocatedSurplus: "0", confirmedCount: 0 } });
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.getByRole("heading", { name: "Mulai catat keuangan keluarga" })).toBeVisible();
  await page.getByRole("button", { name: /Foto bukti/ }).click();
  await expect(page.locator("dialog.quick-record[open]")).toContainText(/10 MB/);
});

test("saving a transaction elsewhere refreshes the dashboard, and a failed overview never keeps the stale figure", { tag: "@desktop-only" }, async ({ page, api }) => {
  homeApi(api, { overviewOverrides: { expenseDelta: "-700000", previousExpense: "4400000", previousDays: 31, elapsedDays: 14 } });
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator(".home-hero-amount")).toHaveText(idr("8800000"));
  await expect(page.locator(".home-estimate")).toBeVisible();
  await expect(page.locator(".home-open-compare")).toContainText("lebih rendah dari siklus lalu");
  const before = api.calls("/api/v1/analytics/overview").length;
  await page.evaluate(() => window.dispatchEvent(new CustomEvent("richmod:transaction-created", { detail: { id: "tx-9" } })));
  await expect.poll(() => api.calls("/api/v1/analytics/overview").length).toBeGreaterThan(before);
  api.on("/api/v1/analytics/overview", () => reply({}, { status: 503 }));
  await page.evaluate(() => window.dispatchEvent(new CustomEvent("richmod:transaction-created", { detail: { id: "tx-10" } })));
  await expect(page.getByRole("alert").filter({ hasText: "ringkasan" })).toBeVisible();
  await expect(page.locator(".home-hero-amount"), "no stale hero amount after a failed refresh").toHaveText("—");
  await expect(page.locator(".home-estimate"), "no stale estimate after a failed refresh").toHaveCount(0);
  await expect(page.locator(".home-open-compare"), "no stale comparison after a failed refresh").toHaveCount(0);
  await expect(page.locator(".transaction-row"), "sections that still loaded stay").toHaveCount(2);
  await expect(page.locator(".home-chart-focus"), "the daily chart from the successful section stays").toBeVisible();
  await expect(page.locator("a.overview-wealth")).toHaveAttribute("href", "/wealth?snapshotId=wealth-9");
  api.on("/api/v1/analytics/overview", () => overview({ unallocatedSurplus: "8650000", income: "13500000", expense: "3850000", expenseDelta: "-550000", previousExpense: "4400000", previousDays: 31, elapsedDays: 14 }));
  await page.getByRole("button", { name: "Coba lagi" }).click();
  await expect(page.locator(".home-hero-amount"), "retry shows the fresh amount").toHaveText(idr("8650000"));
  await expect(page.locator(".home-estimate")).toHaveText(`Sekitar ${idr("480555")} per hari`);
  await expect(page.locator(".home-open-compare")).toContainText(idr("550000"));
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("setup work waiting is offered to the owner with a link to the right tab", { tag: "@desktop-only" }, async ({ page, api }) => {
  homeApi(api);
  api.on("/api/v1/integration-actions", () => [{ id: "a1" }, { id: "a2" }]);
  await page.goto("/", { waitUntil: "networkidle" });
  const notice = page.getByRole("link", { name: /2 hal di bagian Pengaturan butuh perhatian/ });
  await expect(notice).toHaveAttribute("href", "/household?tab=sumber#tindakan");
});

test.describe("phone chart", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  test("tapping the sisa chart keeps its tooltip inside the phone viewport", async ({ page, api }) => {
    homeApi(api);
    await page.goto("/", { waitUntil: "networkidle" });
    const chart = page.locator(".home-chart-focus");
    await chart.scrollIntoViewIfNeeded();
    const box = await chart.boundingBox();
    const viewport = page.viewportSize();
    const tip = page.locator(".home-chart-tooltip");
    await page.touchscreen.tap(box.x + box.width - 8, box.y + box.height / 2);
    await expect(tip).toBeVisible();
    await expect(tip).toContainText("7 Sep 2026");
    let tipBox = await tip.boundingBox();
    expect(tipBox.x, "right-edge tooltip stays inside").toBeGreaterThanOrEqual(0);
    expect(tipBox.x + tipBox.width, "right-edge tooltip stays inside").toBeLessThanOrEqual(viewport.width);
    await page.touchscreen.tap(box.x + 8, box.y + box.height / 2);
    await expect(tip).toContainText("25 Agu 2026");
    tipBox = await tip.boundingBox();
    expect(tipBox.x, "left-edge tooltip stays inside").toBeGreaterThanOrEqual(0);
    expect(tipBox.x + tipBox.width, "left-edge tooltip stays inside").toBeLessThanOrEqual(viewport.width);
  });
});
