import { test, expect, reply } from "../support/fixtures.js";
import { idr } from "../support/data.js";

const accounts = () => [
  { id: "asset-1", name: "Tabungan", institution: "Bank", wealthType: "BANK", usageRole: "SPENDING", active: true },
  { id: "liability-1", name: "Kartu kredit", institution: "Bank", wealthType: "CREDIT_CARD", usageRole: "SPENDING", active: true },
];
const snapshot = (id, value) => ({ id, netWorthIdr: value, assetTotalIdr: value, liabilityTotalIdr: "0", observedAt: "2026-09-03T10:00:00+07:00", items: [{ wealthAccountId: "asset-1", name: "Tabungan", side: "ASSET", valueIdr: value }, { wealthAccountId: "liability-1", name: "Kartu kredit", side: "LIABILITY", valueIdr: "0" }] });

function wealthApi(api, { latest = snapshot("wealth-1", "1000000") } = {}) {
  api.use(({ path, method }) => {
    if (path === "/api/v1/wealth/accounts") return accounts();
    if (path === "/api/v1/wealth/summary") return latest ? { latest } : { latest: null };
    if (path === "/api/v1/wealth/snapshots/latest") return latest;
    if (path === "/api/v1/wealth/history") return latest ? [latest] : [];
    if (path === "/api/v1/wealth/current-cycle-savings") return { periodKind: "CURRENT_CYCLE", savingsAllocated: "0", periodStart: "2026-09-01", periodEnd: "2026-09-30", savingsByDestination: [] };
    if (/^\/api\/v1\/wealth\/snapshots\/wealth-\d+$/.test(path) && method === "GET") return latest;
    return undefined;
  });
}

test("a household with no snapshot is told Kekayaan is not set up and can create the first one", async ({ page, api }) => {
  wealthApi(api, { latest: null });
  await page.goto("/wealth", { waitUntil: "networkidle" });
  await expect(page.getByRole("heading", { name: "Kekayaan belum diatur", exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Kelola akun kekayaan" })).toHaveAttribute("href", "/household?tab=akun#wealth-accounts");
  const snapshot = page.locator("#wealth-snapshot");
  await expect(snapshot).toHaveJSProperty("open", false);
  await snapshot.locator("summary").click();
  await expect(snapshot).toHaveJSProperty("open", true);
  await expect(page.locator("#wealth-snapshot-form")).toBeVisible();
  await snapshot.locator("summary").click();
  await expect(snapshot).toHaveJSProperty("open", false);
});

test("secondary wealth workflows stay behind disclosures after the primary position", async ({ page, api }) => {
  wealthApi(api);
  await page.goto("/wealth", { waitUntil: "networkidle" });
  await expect(page.getByRole("heading", { name: "Kekayaan bersih", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Aset dan utang", exact: true })).toBeVisible();
  const snapshot = page.locator("#wealth-snapshot");
  await expect(snapshot).toHaveJSProperty("open", false);
  await expect(snapshot.locator("form")).toHaveCount(0);
  await snapshot.locator("summary").click();
  await expect(snapshot).toHaveJSProperty("open", true);
  await expect(page.locator("#wealth-snapshot-form")).toBeVisible();
  const records = page.locator(".wealth-records-disclosure");
  await expect(records).toHaveJSProperty("open", false);
  await records.locator("summary").click();
  await expect(page.getByRole("heading", { name: "Catatan posisi tersimpan", exact: true })).toBeVisible();
  await page.locator(".wealth-records-disclosure button.wealth-history-row").first().click();
  await expect(page.getByRole("dialog")).toContainText("Kekayaan bersih");
});

test("a snapshot is saved with exact decimal strings, a manual source and a Jakarta timestamp", async ({ page, api }) => {
  wealthApi(api);
  api.on("/api/v1/wealth/snapshots", () => ({}), { method: "POST" });
  await page.goto("/wealth", { waitUntil: "networkidle" });
  await page.locator("#wealth-snapshot > summary").click();
  await expect(page.locator('input[name="value-asset-1"]'), "the form starts from the previous values").toHaveValue("1000000");
  await expect(page.locator('input[name="value-asset-1"]')).toHaveAttribute("inputmode", "numeric");
  await page.locator('input[name="value-asset-1"]').fill("1500000");
  await page.getByRole("button", { name: "Simpan catatan lengkap", exact: true }).click();
  await expect.poll(() => api.calls("/api/v1/wealth/snapshots", "POST").length).toBe(1);
  const body = api.calls("/api/v1/wealth/snapshots", "POST")[0].body;
  expect(body.observedAt).toMatch(/\+07:00$/);
  expect(body.items[0]).toEqual({ wealthAccountId: "asset-1", valueIdr: "1500000", source: "MANUAL", note: null });
  expect(body.items[1]).toMatchObject({ wealthAccountId: "liability-1", source: "MANUAL" });
});

test("a failed save keeps the form and the old figures", { tag: "@desktop-only" }, async ({ page, api }) => {
  wealthApi(api);
  api.on("/api/v1/wealth/snapshots", () => reply({ error: "x" }, { status: 500 }), { method: "POST" });
  await page.goto("/wealth", { waitUntil: "networkidle" });
  await page.locator("#wealth-snapshot > summary").click();
  await page.locator('input[name="value-asset-1"]').fill("9999999");
  await page.getByRole("button", { name: "Simpan catatan lengkap", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("Catatan posisi belum dapat disimpan.");
  await expect(page.locator('input[name="value-asset-1"]')).toHaveValue("9999999");
  await expect(page.locator(".wealth-position-primary > strong")).toHaveText(/1\.000\.000/);
});

test("a failed reload keeps the loaded position on screen, shows the retry, and retry restores the page", { tag: "@desktop-only" }, async ({ page, api }) => {
  wealthApi(api);
  api.on("/api/v1/wealth/snapshots", () => ({}), { method: "POST" });
  await page.goto("/wealth", { waitUntil: "networkidle" });
  const position = page.locator(".wealth-position-primary > strong");
  await expect(position).toHaveText(/1\.000\.000/);
  let failing = true;
  api.on("/api/v1/wealth/accounts", () => (failing ? reply({ error: "x" }, { status: 500 }) : undefined));
  await page.locator("#wealth-snapshot > summary").click();
  await page.getByRole("button", { name: "Simpan catatan lengkap", exact: true }).click();
  const notice = page.getByRole("alert").filter({ hasText: "Data kekayaan belum dapat dimuat. Coba lagi." });
  await expect(notice).toBeVisible();
  await expect(position, "the loaded position stays").toHaveText(/1\.000\.000/);
  await expect(page.getByRole("heading", { name: "Kekayaan belum diatur", exact: true })).toHaveCount(0);
  failing = false;
  await notice.getByRole("button", { name: "Coba lagi" }).click();
  await expect(notice).toHaveCount(0);
  await expect(position).toHaveText(/1\.000\.000/);
});

test("a snapshot link opens its drawer, and a correction is sent to that snapshot", async ({ page, api }) => {
  wealthApi(api);
  api.on("/api/v1/wealth/snapshots/wealth-1", () => ({}), { method: "PUT" });
  await page.goto("/wealth?snapshotId=wealth-1", { waitUntil: "networkidle" });
  const drawer = page.getByRole("dialog");
  await expect(drawer).toContainText("Kekayaan bersih");
  await drawer.getByRole("button", { name: "Koreksi catatan" }).click();
  await drawer.locator('input[name="value-asset-1"]').fill("1200000");
  await drawer.getByRole("button", { name: "Simpan koreksi" }).click();
  await expect.poll(() => api.calls("/api/v1/wealth/snapshots/wealth-1", "PUT").length).toBe(1);
  expect(api.calls("/api/v1/wealth/snapshots/wealth-1", "PUT")[0].body.items[0]).toMatchObject({ wealthAccountId: "asset-1", valueIdr: "1200000" });
});

test("the snapshot drawer shows an Indonesian source label, not the raw MANUAL value", { tag: "@desktop-only" }, async ({ page, api }) => {
  const latest = { ...snapshot("wealth-1", "1000000"), items: [{ wealthAccountId: "asset-1", name: "Tabungan", side: "ASSET", valueIdr: "1000000", source: "MANUAL" }] };
  wealthApi(api, { latest });
  await page.goto("/wealth?snapshotId=wealth-1", { waitUntil: "networkidle" });
  const drawer = page.getByRole("dialog");
  await expect(drawer).toContainText("Input manual");
  await expect(drawer).not.toContainText("MANUAL");
});

test("each wealth bar resolves its same-day snapshot by pointer and by keyboard, with exact prior differences", { tag: "@desktop-only" }, async ({ page, api }) => {
  const older = { ...snapshot("wealth-0", "800000"), observedAt: "2026-08-03T10:00:00+07:00" };
  const sameDay = (id, value, hour, minute = "00") => ({ ...snapshot(id, value), observedAt: `2026-09-03T${hour}:${minute}:00+07:00` });
  const snaps = [sameDay("wealth-3", "1200000", "14"), sameDay("wealth-2", "1100000", "12"), sameDay("wealth-1", "1000000", "10", "15"), older];
  wealthApi(api, { latest: snaps[0] });
  api.use(({ path }) => (path === "/api/v1/wealth/history" ? snaps : undefined));
  await page.goto("/wealth", { waitUntil: "networkidle" });
  const bars = page.locator(".wealth-bars > button");
  await expect(bars).toHaveCount(4);
  await expect(bars.nth(0)).toHaveAttribute("aria-label", `3 Agu 2026, 10.00 waktu Jakarta, kekayaan bersih ${idr("800000")}`);
  await expect(bars.nth(0)).toHaveAttribute("title", `3 Agu 2026, 10.00 · ${idr("800000")}`);
  await expect(bars.nth(1)).toHaveAttribute("aria-label", `3 Sep 2026, 10.15 waktu Jakarta, kekayaan bersih ${idr("1000000")}`);
  await expect(bars.nth(2)).toHaveAttribute("aria-label", `3 Sep 2026, 12.00 waktu Jakarta, kekayaan bersih ${idr("1100000")}`);
  await expect(bars.nth(3)).toHaveAttribute("aria-label", `3 Sep 2026, 14.00 waktu Jakarta, kekayaan bersih ${idr("1200000")}`);
  await expect(bars.nth(1).locator("small")).toHaveText("10.15");
  await expect(bars.nth(2).locator("small")).toHaveText("12.00");
  await expect(bars.nth(3).locator("small")).toHaveText("14.00");
  const detail = page.locator(".wealth-trend-detail");
  await expect(detail).toContainText("3 Sep 2026, 14.00");
  await expect(detail).toContainText(idr("1200000"));
  await expect(detail).toContainText(`${idr("100000")} dibandingkan dengan 3 Sep 2026, 12.00`);
  await expect(bars.nth(3)).toHaveAttribute("aria-pressed", "true");
  await bars.nth(1).click();
  await expect(bars.nth(1)).toHaveAttribute("aria-pressed", "true");
  await expect(bars.nth(3)).toHaveAttribute("aria-pressed", "false");
  await expect(detail).toHaveText(`3 Sep 2026, 10.15 · ${idr("1000000")} · +${idr("200000")} dibandingkan dengan 3 Agu 2026, 10.00`);
  await bars.nth(2).click();
  await expect(detail).toHaveText(`3 Sep 2026, 12.00 · ${idr("1100000")} · +${idr("100000")} dibandingkan dengan 3 Sep 2026, 10.15`);
  await bars.nth(0).focus();
  await expect(bars.nth(0), "bar is reachable by keyboard focus").toBeFocused();
  await page.keyboard.press("Enter");
  await expect(bars.nth(0)).toHaveAttribute("aria-pressed", "true");
  await expect(detail).toHaveText(`3 Agu 2026, 10.00 · ${idr("800000")}`);
  await bars.nth(3).focus();
  await page.keyboard.press("Space");
  await expect(detail).toHaveText(`3 Sep 2026, 14.00 · ${idr("1200000")} · +${idr("100000")} dibandingkan dengan 3 Sep 2026, 12.00`);
});

test("mixed-sign wealth bars meet at the zero line with proportional magnitudes and unobscured labels", { tag: "@desktop-only" }, async ({ page, api }) => {
  const negative = { ...snapshot("wealth-neg", "-600000"), observedAt: "2026-08-03T10:00:00+07:00" };
  const positiveHalf = { ...snapshot("wealth-pos-half", "600000"), observedAt: "2026-09-01T10:00:00+07:00" };
  const zero = { ...snapshot("wealth-zero", "0"), observedAt: "2026-09-02T10:00:00+07:00" };
  const positiveMax = { ...snapshot("wealth-pos", "1200000"), observedAt: "2026-09-03T10:00:00+07:00" };
  const snaps = [positiveMax, zero, positiveHalf, negative];
  wealthApi(api, { latest: positiveMax });
  api.use(({ path }) => (path === "/api/v1/wealth/history" ? snaps : undefined));
  await page.goto("/wealth", { waitUntil: "networkidle" });
  const chart = page.locator(".wealth-bars");
  await expect(page.locator(".wealth-bars > button")).toHaveCount(4);
  await page.waitForFunction(() => document.getAnimations().every(animation => animation.playState !== "running" || !animation.target?.closest?.(".wealth-bars")));
  await chart.evaluate(element => element.scrollIntoView({ block: "center" }));
  const geometry = await page.evaluate(() => {
    const rect = element => { const box = element.getBoundingClientRect(); return { top: box.top, bottom: box.bottom, left: box.left, right: box.right, height: box.height }; };
    const line = document.querySelector(".wealth-zero-line")?.getBoundingClientRect();
    const bars = [...document.querySelectorAll(".wealth-bars > button")].map(button => ({ bar: rect(button.querySelector("i")), label: rect(button.querySelector("small")), labelText: button.querySelector("small").textContent, labelScrollWidth: button.querySelector("small").scrollWidth, labelClientWidth: button.querySelector("small").clientWidth }));
    return {
      zeroY: line ? line.top + line.height / 2 : null,
      bars,
      coveredLabels: bars.map(({ label }) => bars.some(({ bar }) => Math.min(label.right, bar.right) - Math.max(label.left, bar.left) > 1 && Math.min(label.bottom, bar.bottom) - Math.max(label.top, bar.top) > 1)),
    };
  });
  const [negativeBar, positiveHalfBar, zeroBar, positiveMaxBar] = geometry.bars;
  expect(geometry.zeroY, "the zero line is rendered").not.toBeNull();
  expect(Math.abs(negativeBar.bar.top - geometry.zeroY), "the negative bar starts at the zero line").toBeLessThanOrEqual(1);
  expect(Math.abs(positiveHalfBar.bar.bottom - geometry.zeroY), "the positive bar ends at the zero line").toBeLessThanOrEqual(1);
  expect(Math.abs(positiveMaxBar.bar.bottom - geometry.zeroY), "the largest positive bar ends at the zero line").toBeLessThanOrEqual(1);
  expect(Math.abs((zeroBar.bar.top + zeroBar.bar.bottom) / 2 - geometry.zeroY), "the zero marker sits on the zero line").toBeLessThanOrEqual(1);
  expect(zeroBar.bar.height, "a zero snapshot renders as a marker, not a bar").toBeLessThanOrEqual(4);
  expect(zeroBar.bar.height, "the zero marker is visible").toBeGreaterThan(0);
  expect(Math.abs(positiveMaxBar.bar.height - 2 * negativeBar.bar.height), "the largest positive magnitude renders twice the largest negative").toBeLessThanOrEqual(2);
  expect(Math.abs(positiveHalfBar.bar.height - negativeBar.bar.height), "equal opposite magnitudes render equal heights").toBeLessThanOrEqual(2);
  expect(Math.abs(positiveMaxBar.bar.top - positiveHalfBar.bar.top), "different positive magnitudes start at different tops").toBeGreaterThan(10);
  expect(geometry.bars.map(bar => bar.labelText), "bar labels stay in snapshot order").toEqual(["3 Agu", "1 Sep", "2 Sep", "3 Sep"]);
  expect(geometry.coveredLabels, "no bar covers a date label").toEqual([false, false, false, false]);
  expect(geometry.bars.every(bar => bar.labelScrollWidth <= bar.labelClientWidth + 1), "date labels are not clipped").toBe(true);
  const hits = await page.evaluate(() => [...document.querySelectorAll(".wealth-bars > button")].map(button => {
    const label = button.querySelector("small").getBoundingClientRect();
    const hit = document.elementFromPoint(label.left + label.width / 2, label.top + label.height / 2);
    return hit !== null && button.contains(hit);
  }));
  expect(hits, "each date label centre hit-tests to its own bar").toEqual([true, true, true, true]);
});
