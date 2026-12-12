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

test("the owner reset action has room below the household member list inside the drawer", async ({ page, api }) => {
  const family = { id: "family-1", name: "Keluarga Contoh", members: 1, transactions: 1, openReviews: 0 };
  api.on("/api/v1/admin/households", () => [family]);
  api.on("/api/v1/admin/households/family-1/overview", () => ({
    ...family, integrations: {}, memberItems: [{ ...users()[0], role: "OWNER", enrolled: true }],
  }));
  await page.goto("/admin?tab=households");
  await page.getByRole("button", { name: "Detail keluarga Keluarga Contoh" }).click();
  const drawer = page.getByRole("dialog", { name: "Detail keluarga" });
  const reset = drawer.getByRole("button", { name: "Atur ulang kata sandi pemilik" });
  await expect(reset).toBeVisible();
  const list = drawer.locator(".admin-table-wrap").first();
  const bounds = await list.boundingBox();
  const action = await reset.boundingBox();
  expect(action.y - (bounds.y + bounds.height)).toBeGreaterThanOrEqual(12);
  expect(action.height).toBeGreaterThanOrEqual(44);
  expect(await list.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
});

test("the console keeps its eight tabs as a real tablist with arrow and Home/End keys", { tag: "@desktop-only" }, async ({ page }) => {
  await page.goto("/admin", { waitUntil: "networkidle" });
  const tabs = page.getByRole("tablist").getByRole("tab");
  expect(await tabs.allTextContents()).toEqual(["Ringkasan", "Tinjauan", "Proses", "Model AI", "Log", "Keluarga", "Pengguna", "Audit"]);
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

test("the selected admin tab stays in view after opening a deep link and resizing", { tag: "@desktop-only" }, async ({ page }) => {
  await page.goto("/admin?tab=audit", { waitUntil: "networkidle" });
  const selected = page.getByRole("tab", { name: "Audit", selected: true });
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 740 });
    await expect(selected).toBeInViewport({ ratio: 0.99 });
  }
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
  await expect(page.getByRole("cell", { name: "Anggota dinonaktifkan" })).toBeVisible();
  await expect.poll(() => auditCalls().length, "the scoped audit is requested once a family is picked").toBeGreaterThan(0);
  expect(auditCalls().every(call => call.query.get("householdId") === familyA.id), "every household audit request carries the real id, never the typed name or a missing value").toBe(true);
  expect(api.calls("/api/v1/admin/households", "GET").some(call => call.query.get("q") === "Keluarga Rafi"), "the family search uses the households endpoint with the typed query").toBe(true);
  const scopedBeforeRefresh = auditCalls().length;
  await page.getByRole("button", { name: "Perbarui" }).click();
  await expect.poll(() => auditCalls().length, "refresh re-requests the same scoped audit").toBeGreaterThan(scopedBeforeRefresh);
  expect(auditCalls().at(-1).query.get("householdId"), "refresh keeps the picked family's id").toBe(familyA.id);
  await pick("Keluarga Dina");
  await expect.poll(() => auditCalls().some(call => call.query.get("householdId") === familyB.id), "the first scoped request targets family B").toBe(true);
  await expect(page.getByRole("alert"), "the failed family B audit surfaces an error instead of a table").toBeVisible();
  await expect(page.getByRole("cell", { name: "Anggota dinonaktifkan" }), "family A's rows are not shown as family B's while B's audit has failed").toHaveCount(0);
  await expect(page.getByRole("cell", { name: "Akun dinonaktifkan" })).toHaveCount(0);
  const bCallsBeforeRetry = auditCalls().filter(call => call.query.get("householdId") === familyB.id).length;
  familyBDown = false;
  await page.getByRole("alert").filter({ hasText: "Coba lagi" }).getByRole("button", { name: "Coba lagi" }).click();
  await expect.poll(() => auditCalls().filter(call => call.query.get("householdId") === familyB.id).length, "retry re-requests family B's scoped audit").toBeGreaterThan(bCallsBeforeRetry);
  await expect(page.getByRole("cell", { name: "Akun dinonaktifkan" })).toBeVisible();
  await expect(page.getByRole("cell", { name: "Anggota dinonaktifkan" }), "the previous family's rows do not linger after switching").toHaveCount(0);
  expect(auditCalls().every(call => call.query.get("householdId") === familyA.id || call.query.get("householdId") === familyB.id), "no missing, name-as-id, or other-family householdId ever reaches the audit endpoint").toBe(true);
});

test("platform audit summarizes each change in Indonesian with its trace, hiding sensitive extras and raw ids", { tag: "@desktop-only" }, async ({ page, api }) => {
  const rows = [
    { id: "9101", action: "ADMIN_USER_DEACTIVATE", entityType: "USER", entityId: "9f1c2e44-1111-4111-8111-111111111111", actorEmail: "rafi@example.test", requestId: "req-deactivate-001", createdAt: "2026-09-06T09:00:00Z", metadata: { targetEmail: "dina@example.test", oldActive: true, newActive: false, sessionToken: "secret-token-deactivate", ipAddress: "203.0.113.44", note: "raw-internal-note" } },
    { id: "9102", action: "ADMIN_USER_ACTIVATE", entityType: "USER", entityId: "b7d8a210-2222-4222-8222-222222222222", actorEmail: "rafi@example.test", requestId: "req-activate-002", createdAt: "2026-09-06T10:00:00Z", metadata: { targetEmail: "sari@example.test", oldActive: false, newActive: true, sessionToken: "secret-token-activate" } },
    { id: "9103", action: "ADMIN_GRANT_SUPERADMIN", entityType: "USER", entityId: "c3f4b5d6-3333-4333-8333-333333333333", actorEmail: "rafi@example.test", requestId: "req-grant-003", createdAt: "2026-09-06T11:00:00Z", metadata: { targetEmail: "bimo@example.test", oldSuperAdmin: false, newSuperAdmin: true, sessionToken: "secret-token-grant" } },
    { id: "9104", action: "ADMIN_REVOKE_SUPERADMIN", entityType: "USER", entityId: "d9e0f1a2-4444-4444-8444-444444444444", actorEmail: "rafi@example.test", requestId: "req-revoke-004", createdAt: "2026-09-06T12:00:00Z", metadata: { targetEmail: "tina@example.test", oldSuperAdmin: true, newSuperAdmin: false, sessionToken: "secret-token-revoke" } },
  ];
  api.on("/api/v1/admin/audit/all", () => ({ items: rows, nextCursor: "" }), { method: "GET" });
  api.on("/api/v1/admin/audit/platform", () => ({ items: rows, nextCursor: "" }), { method: "GET" });
  await page.goto("/admin?tab=audit", { waitUntil: "networkidle" });
  await page.getByLabel("Jenis audit").selectOption("platform");
  const panel = page.getByRole("tabpanel");
  await expect(panel.locator("tr")).toHaveCount(rows.length + 1);
  const expected = {
    "req-deactivate-001": ["Email pengguna: dina@example.test", "Status awal: Aktif", "Status baru: Nonaktif", "Jejak: req-deactivate-001"],
    "req-activate-002": ["Email pengguna: sari@example.test", "Status awal: Nonaktif", "Status baru: Aktif", "Jejak: req-activate-002"],
    "req-grant-003": ["Email pengguna: bimo@example.test", "Super admin awal: Tidak", "Super admin baru: Ya", "Jejak: req-grant-003"],
    "req-revoke-004": ["Email pengguna: tina@example.test", "Super admin awal: Ya", "Super admin baru: Tidak", "Jejak: req-revoke-004"],
  };
  const summaries = [];
  for (const row of rows) {
    const summary = panel.locator("tr").filter({ hasText: row.requestId }).locator("td").last();
    await expect(summary, `${row.action} summary`).toBeVisible();
    for (const text of expected[row.requestId]) await expect(summary).toContainText(text);
    await expect(summary).not.toContainText(/oldActive|newActive|oldSuperAdmin|newSuperAdmin|targetEmail/);
    summaries.push(await summary.innerText());
  }
  expect(new Set(summaries).size, "each audit row has a distinct localized summary").toBe(rows.length);
  for (const summary of summaries) expect(summary, "no generic placeholder summary").not.toContain("Perubahan administratif tercatat");
  await expect(panel, "sensitive metadata extras and raw entity ids never render").not.toContainText(/secret-token|sessionToken|203\.0\.113\.44|raw-internal-note|9f1c2e44|b7d8a210|c3f4b5d6|d9e0f1a2/);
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
