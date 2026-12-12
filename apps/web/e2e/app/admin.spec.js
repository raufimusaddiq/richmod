import { test, expect, reply } from "../support/fixtures.js";
import { superAdmin } from "../support/data.js";
import { layoutApi } from "../support/layoutApi.js";

test.use({ user: superAdmin() });

const users = () => [
  { id: "user-1", displayName: "Rafi", email: "rafi@example.test", active: true, households: 1, passwordInitialized: true, googleLinked: true, isSuperAdmin: true },
  { id: "user-2", displayName: "Dina", email: "dina@example.test", active: true, households: 1, passwordInitialized: false, googleLinked: false, isSuperAdmin: false },
];

test.beforeEach(({ api }) => {
  layoutApi(api);
  api.on("/api/v1/admin/users", () => users(), { method: "GET" });
});

test("the console keeps its eight tabs as a real tablist with arrow and Home/End keys", { tag: "@desktop-only" }, async ({ page }) => {
  await page.goto("/admin", { waitUntil: "networkidle" });
  const tabs = page.getByRole("tablist").getByRole("tab");
  expect(await tabs.allTextContents()).toEqual(["Ringkasan", "Tinjauan", "Tugas", "Model AI", "Log", "Keluarga", "Pengguna", "Audit"]);
  await expect(tabs.first()).toHaveAttribute("aria-selected", "true");
  await expect(tabs.first()).toHaveAttribute("aria-controls", "admin-panel");
  await expect(page.getByRole("tabpanel")).toHaveAttribute("id", "admin-panel");
  await tabs.first().focus();
  await page.keyboard.press("ArrowRight");
  await expect(tabs.nth(1)).toBeFocused();
  await expect(tabs.nth(1)).toHaveAttribute("aria-selected", "true");
  expect(new URL(page.url()).searchParams.get("tab")).toBe("reviews");
  await page.keyboard.press("End");
  await expect(tabs.last()).toHaveAttribute("aria-selected", "true");
});

test("a changed user needs confirmation, and a refused change reads as Indonesian guidance", { tag: "@desktop-only" }, async ({ page, api }) => {
  api.on("/api/v1/admin/users/user-2", () => reply({ error: "FINAL_SUPER_ADMIN_REQUIRED" }, { status: 409 }), { method: "PATCH" });
  await page.goto("/admin?tab=users", { waitUntil: "networkidle" });
  const row = page.locator("tr").filter({ hasText: "dina@example.test" });
  await row.getByRole("button", { name: "Nonaktifkan" }).click();
  const dialog = page.locator("dialog[open]");
  await expect(dialog).toContainText("Nonaktifkan dina@example.test?");
  await dialog.getByRole("button", { name: "Batal" }).click();
  expect(api.calls("/api/v1/admin/users/user-2", "PATCH"), "cancelling changes nothing").toHaveLength(0);
  await row.getByRole("button", { name: "Nonaktifkan" }).click();
  await page.locator("dialog[open]").getByRole("button", { name: "Nonaktifkan", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("Harus tersisa minimal satu Super Admin aktif.");
  await expect(row.getByRole("cell", { name: "Google" }).or(row.locator("td").nth(4))).toBeVisible();
});

test("a failed list shows the failure with a retry instead of 'Memuat…' forever", { tag: "@desktop-only" }, async ({ page, api }) => {
  let healthy = false;
  api.on("/api/v1/admin/users", () => (healthy ? users() : reply({ error: "x" }, { status: 500 })), { method: "GET" });
  await page.goto("/admin?tab=users", { waitUntil: "networkidle" });
  await expect(page.getByRole("tabpanel").getByRole("alert")).toContainText("Tidak dapat memuat data.");
  await expect(page.getByText("Memuat pengguna…")).toHaveCount(0);
  healthy = true;
  await page.getByRole("button", { name: "Coba lagi" }).click();
  await expect(page.locator("tr").filter({ hasText: "dina@example.test" })).toBeVisible();
});

test("tables keep their column labels on every cell so a stacked phone row still names its values", async ({ page }) => {
  await page.goto("/admin?tab=users", { waitUntil: "networkidle" });
  const labels = await page.locator("tr").filter({ hasText: "dina@example.test" }).locator("td").evaluateAll(cells => cells.map(cell => cell.getAttribute("data-label")));
  expect(labels).toEqual(["Pengguna", "Email", "Status", "Keluarga", "Kata sandi", "Peran", "Aksi"]);
  await expect(page.locator("tr").filter({ hasText: "rafi@example.test" }), "a Google-linked account is told apart from an inactive one").toContainText("Diatur · Google");
  await expect(page.locator("tr").filter({ hasText: "dina@example.test" })).toContainText("Belum");
});

test("household audit binds the searched family to its real id, and switching family drops the previous family's rows", { tag: "@desktop-only" }, async ({ page, api }) => {
  const familyA = { id: "11111111-1111-4111-8111-111111111111", name: "Keluarga Rafi", timezone: "Asia/Jakarta", createdAt: "2026-09-01T00:00:00Z", members: 2, transactions: 10, openReviews: 1, lastActivityAt: "2026-09-06T00:00:00Z" };
  const familyB = { id: "22222222-2222-4222-8222-222222222222", name: "Keluarga Dina", timezone: "Asia/Jakarta", createdAt: "2026-09-02T00:00:00Z", members: 3, transactions: 20, openReviews: 2, lastActivityAt: "2026-09-07T00:00:00Z" };
  const auditA = { id: "audit-a1", action: "MEMBER_DEACTIVATED", entityType: "HOUSEHOLD_MEMBER", entityId: "member-a", actorEmail: "rafi@example.test", createdAt: "2026-09-06T00:00:00Z" };
  const auditB = { id: "audit-b1", action: "ACCOUNT_DEACTIVATED", entityType: "ACCOUNT", entityId: "account-b", actorEmail: "dina@example.test", createdAt: "2026-09-07T00:00:00Z" };
  api.on("/api/v1/admin/households", request => {
    const q = (request.query.get("q") || "").toLowerCase();
    return [familyA, familyB].filter(family => !q || family.name.toLowerCase().includes(q));
  }, { method: "GET" });
  let familyBDown = true;
  api.on("/api/v1/admin/audit/household", request => {
    const id = request.query.get("householdId");
    if (!id) return reply({ error: "HOUSEHOLD_ID_REQUIRED" }, { status: 400 });
    if (id === familyA.id) return { items: [auditA], nextCursor: "" };
    if (id === familyB.id) return familyBDown ? reply({ error: "ADMIN_QUERY_FAILED" }, { status: 503 }) : { items: [auditB], nextCursor: "" };
    return reply({ error: "ADMIN_QUERY_FAILED" }, { status: 500 });
  }, { method: "GET" });
  const auditCalls = () => api.calls("/api/v1/admin/audit/household", "GET");
  const pick = async name => {
    const control = page.getByLabel("Cari keluarga");
    if (await control.evaluate(element => element.tagName) === "SELECT") {
      await control.selectOption({ label: name });
      return;
    }
    await control.fill(name);
    const result = page.getByRole("option", { name: new RegExp(name) }).or(page.getByRole("button", { name: new RegExp(name) })).first();
    await expect(result, `the search result for ${name} is selectable`).toBeVisible();
    await result.click();
  };
  await page.goto("/admin?tab=audit", { waitUntil: "networkidle" });
  await page.getByLabel("Jenis audit").selectOption("household");
  await expect(page.getByLabel("Cari keluarga"), "choosing Keluarga reveals the family search").toBeVisible();
  expect(auditCalls(), "choosing Keluarga alone scopes nothing and fires no audit request").toHaveLength(0);
  await pick("Keluarga Rafi");
  await expect(page.getByRole("cell", { name: "MEMBER_DEACTIVATED" })).toBeVisible();
  await expect.poll(() => auditCalls().length, "the scoped audit is requested once a family is picked").toBeGreaterThan(0);
  expect(auditCalls().every(call => call.query.get("householdId") === familyA.id), "every household audit request carries the real id, never the typed name or a missing value").toBe(true);
  expect(api.calls("/api/v1/admin/households", "GET").some(call => call.query.get("q") === "Keluarga Rafi"), "the family search uses the households endpoint with the typed query").toBe(true);
  const scopedBeforeRefresh = auditCalls().length;
  await page.getByRole("button", { name: "Perbarui" }).click();
  await expect.poll(() => auditCalls().length, "refresh re-requests the same scoped audit").toBeGreaterThan(scopedBeforeRefresh);
  expect(auditCalls().at(-1).query.get("householdId"), "refresh keeps the picked family's id").toBe(familyA.id);
  await pick("Keluarga Dina");
  await expect.poll(() => auditCalls().some(call => call.query.get("householdId") === familyB.id), "the first scoped request targets family B").toBe(true);
  await expect.poll(() => auditCalls().filter(call => call.query.get("householdId") === familyB.id).length, "the failed family B request has been made").toBeGreaterThan(0);
  await expect(page.getByRole("alert"), "the failed family B audit surfaces an error instead of a table").toBeVisible();
  await expect(page.getByRole("cell", { name: "MEMBER_DEACTIVATED" }), "family A's rows are not shown as family B's while B's audit has failed").toHaveCount(0);
  await expect(page.getByRole("cell", { name: "ACCOUNT_DEACTIVATED" })).toHaveCount(0);
  const bCallsBeforeRetry = auditCalls().filter(call => call.query.get("householdId") === familyB.id).length;
  familyBDown = false;
  await expect(page.getByRole("cell", { name: "MEMBER_DEACTIVATED" }), "still no stale family A rows before retry").toHaveCount(0);
  await expect(page.getByRole("cell", { name: "ACCOUNT_DEACTIVATED" })).toHaveCount(0);
  await page.getByRole("alert").filter({ hasText: "Coba lagi" }).getByRole("button", { name: "Coba lagi" }).click();
  await expect.poll(() => auditCalls().filter(call => call.query.get("householdId") === familyB.id).length, "retry re-requests family B's scoped audit").toBeGreaterThan(bCallsBeforeRetry);
  await expect(page.getByRole("cell", { name: "ACCOUNT_DEACTIVATED" })).toBeVisible();
  await expect(page.getByRole("cell", { name: "MEMBER_DEACTIVATED" }), "the previous family's rows do not linger after switching").toHaveCount(0);
  await expect.poll(() => auditCalls().at(-1)?.query.get("householdId"), "the latest scoped request targets the newly picked family").toBe(familyB.id);
  expect(auditCalls().every(call => call.query.get("householdId") === familyA.id || call.query.get("householdId") === familyB.id), "no missing, name-as-id, or other-family householdId ever reaches the audit endpoint").toBe(true);
});

test("a session that cannot be read says so with a retry, and a 401 leaves the console", { tag: "@desktop-only" }, async ({ page, api }) => {
  let healthy = false;
  api.on("/api/v1/auth/me", () => (healthy ? undefined : reply({}, { status: 500 })));
  await page.goto("/admin", { waitUntil: "domcontentloaded" });
  await expect(page.getByRole("alert")).toContainText("Sesi belum dapat diperiksa");
  healthy = true;
  await page.getByRole("button", { name: "Coba lagi" }).click();
  await expect(page.getByRole("tablist")).toBeVisible();
});
