import { test, expect, reply } from "../support/fixtures.js";

const document = (index, overrides = {}) => ({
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

const ledgerTabs = page => page.getByRole("navigation", { name: "Bagian Catatan" });

function documentsApi(api, items) {
  api.use(({ path, method }) => {
    if (path === "/api/v1/documents" && method === "GET") return items;
    if (/\/api\/v1\/documents\/[^/]+\/pages$/.test(path)) return [{ index: 0 }];
    if (/\/api\/v1\/transactions\/[^/]+\/evidence$/.test(path)) return [{ id: "ev-1", evidenceType: "WEB_IMAGE", receivedAt: "2026-09-06T09:31:00+07:00", metadata: { document_id: "doc-1" } }];
    if (/\/api\/v1\/transactions\/[^/]+\/audit$/.test(path)) return [];
    if (/^\/api\/v1\/transactions\/[^/]+$/.test(path) && method === "GET") return { id: "tx-1", type: "EXPENSE", status: "CONFIRMED", amount: "185000", merchantName: "Toko 1", categoryId: "cat-1", categoryName: "Belanja rumah", accountId: "account-1", accountName: "Jago utama", memberName: "Rafi", sourceType: "WEB_IMAGE", transactionAt: "2026-09-06T09:20:00+07:00", updatedAt: "2026-09-06T10:00:00Z" };
    if (/\/api\/v1\/documents\/[^/]+\/extraction$/.test(path)) return [{ stage: "RECEIPT", schemaVersion: 1, validated: true, output: { merchant: "Toko 1", amount: "185000" } }];
    return undefined;
  });
}

test("the document drawer is a labelled modal and its extraction text is a named, focusable region with no internal ids", async ({ page, api }) => {
  documentsApi(api, [document(1)]);
  api.on(/\/api\/v1\/documents\/doc-1\/extraction$/, () => [{ id: "extraction-internal-1", documentId: "doc-1", stage: "RECEIPT", schemaVersion: 1, validated: true, output: { id: "output-internal-1", merchant: "Toko 1", amount: "185000" } }]);
  await page.goto("/documents", { waitUntil: "networkidle" });
  await page.locator(".document-card").first().click();
  const drawer = page.getByRole("dialog", { name: "Detail dokumen" });
  await expect(drawer).toHaveAttribute("aria-modal", "true");
  await drawer.getByText("Detail terbaca").click();
  const region = drawer.getByRole("region", { name: "Hasil ekstraksi terbaca, geser untuk semua isi" });
  await expect(region).toHaveAttribute("tabindex", "0");
  await expect(region).toContainText("Tempat transaksi");
  await expect(region).toContainText("Toko 1");
  await expect(region).toContainText("Jumlah");
  await expect(region).toContainText("Rp 185.000");
  await expect(region, "extracted data shows no internal ids").not.toContainText(/extraction-internal-1|output-internal-1|"id"|"documentId"/);
  await expect(drawer, "the drawer shows no internal document id").not.toContainText(/\bdoc-1\b/);
  await region.focus();
  await expect(region, "the named extraction region takes keyboard focus").toBeFocused();
  await page.keyboard.press("Escape");
  await drawer.waitFor({ state: "detached" });
  await expect(page.locator(".document-card").first(), "Escape returns focus to the card").toBeFocused();
});

test("evidence shows each amount once, distinguishes the first transaction and retains the source and date", async ({ page, api }) => {
  documentsApi(api, [
    document(1, { documentType: "EWALLET_SCREENSHOT", summary: { transactions: [{ merchant: "Kopi Kenangan", amount: "45000" }, { merchant: "X", amount: "1" }] } }),
    document(2, { summary: { merchant: "Toko", total: "45000.00", payment_status: "PAID" } }),
    document(3, { summary: { merchant: "Toko tanpa jumlah", total: "abc" } }),
    document(4, { status: "FAILED", summary: { transactions: [{ merchant: "Z" }] } }),
  ]);
  await page.goto("/documents", { waitUntil: "networkidle" });
  const cards = page.locator(".document-card");
  await expect(cards.locator("h2")).toHaveText(["Kopi Kenangan", "Toko", "Toko tanpa jumlah", "Unggahan web"]);
  await expect(cards.first()).toContainText("2 transaksi");
  await expect(cards.first().locator("strong")).toHaveText("Transaksi pertama Rp 45.000");
  expect((await cards.nth(1).innerText()).match(/Rp\s*45\.000/g)).toHaveLength(1);
  await expect(cards.nth(1)).toContainText("Lunas");
  await expect(cards.nth(2).locator("strong")).toHaveCount(0);
  await expect(cards.nth(3)).toContainText("6 Sep 2026");
});

test("Bukti is an ordinary destination from Transaksi by keyboard, and the status tabs separate failures from processing", { tag: "@desktop-only" }, async ({ page, api }) => {
  documentsApi(api, [
    document(1, { status: "FAILED", confidence: 0.9, summary: { merchant: "Tidak boleh tampil", amount: "1000" } }),
    document(2, { status: "PROCESSING", confidence: null, needsReview: false, summary: {} }),
    document(3, { status: "NEEDS_REVIEW", needsReview: true, summary: { merchant: "Indomaret", total: "34000" } }),
    document(4),
  ]);
  await page.goto("/documents", { waitUntil: "networkidle" });
  await expect(page.locator(".document-card")).toHaveCount(4);
  await expect(ledgerTabs(page).getByRole("link", { name: "Bukti" })).toHaveAttribute("aria-current", "page");
  await expect(ledgerTabs(page).getByRole("tab")).toHaveCount(0);
  await expect(page.locator(".proof-counts"), "processing and failed evidence keep a visible count").toHaveText("1 sedang dibaca · 1 belum terbaca");
  await expect(page.locator(".document-card").nth(1), "a processing proof is labelled separately").toContainText("Sedang dibaca");
  await expect(page.getByRole("link", { name: "Ke Periksa" })).toHaveAttribute("href", "/inbox");
  const filters = page.getByRole("group", { name: "Filter status dokumen" });
  await filters.getByRole("button", { name: "Belum terbaca" }).click();
  await expect(page.locator(".document-card")).toHaveCount(1);
  await expect(page.locator(".document-card").first()).toContainText("Dokumen belum berhasil dibaca. Coba foto lagi di tempat yang lebih terang.");
  await expect(page.locator(".document-card").first()).not.toContainText("Sedang diproses");
  await ledgerTabs(page).getByRole("link", { name: "Transaksi" }).focus();
  await page.keyboard.press("Enter");
  await expect(ledgerTabs(page).getByRole("link", { name: "Transaksi" })).toHaveAttribute("aria-current", "page");
});

test("the drawer is reachable from a deep link and Back closes it", async ({ page, api }) => {
  documentsApi(api, [document(1, { linkedTransactionIds: ["tx-1"] })]);
  await page.goto("/documents", { waitUntil: "networkidle" });
  await page.locator(".document-card").first().waitFor();
  await page.goto("/documents?open=doc-1", { waitUntil: "networkidle" });
  const drawer = page.getByRole("dialog", { name: "Detail dokumen" });
  await drawer.waitFor();
  await expect(drawer).toContainText("Ringkasan ekstraksi");
  await page.goBack();
  await drawer.waitFor({ state: "detached" });
  await expect(page.locator(".document-card")).toHaveCount(1);
});

test("the drawer links to its transaction in Catatan and Back returns to the proof", { tag: "@desktop-only" }, async ({ page, api }) => {
  documentsApi(api, [document(1, { linkedTransactionIds: ["tx-1"] })]);
  await page.goto("/documents", { waitUntil: "networkidle" });
  await page.locator(".document-card").first().click();
  const drawer = page.getByRole("dialog", { name: "Detail dokumen" });
  await drawer.waitFor();
  await expect(drawer.getByRole("link", { name: /Lihat transaksi di Catatan/ })).toHaveAttribute("href", "/transactions?open=tx-1");
  await drawer.getByRole("link", { name: /Lihat transaksi di Catatan/ }).click();
  const transactionDrawer = page.getByRole("dialog", { name: "Detail transaksi" });
  await transactionDrawer.waitFor();
  await expect(transactionDrawer).toContainText("Toko 1");
  await expect.poll(() => new URL(page.url()).pathname).toBe("/transactions");
  await expect.poll(() => new URL(page.url()).searchParams.get("open")).toBe("tx-1");
  await page.goBack();
  await transactionDrawer.waitFor({ state: "detached" });
  await drawer.waitFor();
  await expect(drawer).toContainText("Ringkasan ekstraksi");
});

test("a failed proof offers reprocess and a clearer photo instead of a payment summary", { tag: "@desktop-only" }, async ({ page, api }) => {
  documentsApi(api, [document(1, { status: "FAILED", summary: { merchant: "Tidak boleh tampil", amount: "1000" } })]);
  api.on("/api/v1/documents/doc-1/reprocess", () => ({}), { method: "POST" });
  await page.goto("/documents", { waitUntil: "networkidle" });
  await page.locator(".document-card").first().click();
  const drawer = page.getByRole("dialog", { name: "Detail dokumen" });
  await drawer.waitFor();
  await expect(drawer.locator(".proof-recovery")).toContainText("Tulisan pada bukti ini belum terbaca.");
  await expect(drawer.locator(".proof-recovery")).toContainText("Coba foto lagi di tempat yang lebih terang");
  await expect(drawer.locator(".proof-recovery")).toContainText("proses ulang jika foto sudah jelas");
  await expect(drawer).not.toContainText("Tidak boleh tampil");
  await expect(drawer.getByRole("button", { name: "Proses ulang" })).toBeEnabled();
  await expect(drawer.getByText("Unggah foto baru")).toBeVisible();
  await drawer.getByRole("button", { name: "Proses ulang" }).click();
  await expect.poll(() => api.calls("/api/v1/documents/doc-1/reprocess", "POST").length).toBe(1);
});

test("choosing a clearer photo on a failed proof keeps the file for the upload form and submits it only on Unggah & kenali", { tag: "@desktop-only" }, async ({ page, api }) => {
  documentsApi(api, [document(1, { status: "FAILED", summary: { merchant: "Tidak boleh tampil", amount: "1000" } })]);
  api.on("/api/v1/documents", () => ([{ id: "doc-new", status: "PENDING", documentType: "RECEIPT", sourceType: "WEB_IMAGE", createdAt: "2026-09-06T10:00:00+07:00", confidence: null, linkedTransactionIds: [], summary: {}, needsReview: false }]), { method: "POST" });
  await page.goto("/documents", { waitUntil: "networkidle" });
  await page.locator(".document-card").first().click();
  const drawer = page.getByRole("dialog", { name: "Detail dokumen" });
  await drawer.waitFor();
  await expect(drawer.locator(".proof-recovery")).toContainText("Tulisan pada bukti ini belum terbaca.");
  const submit = page.getByRole("button", { name: "Unggah & kenali" });
  await expect(submit, "the upload form stays collapsed until a replacement is chosen").toHaveCount(0);
  await drawer.locator('.proof-reupload input[type="file"]').setInputFiles({ name: "struk-jelas.png", mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64") });
  await expect(drawer, "choosing the replacement closes the failed proof drawer").toHaveCount(0);
  expect(api.calls("/api/v1/documents", "POST"), "choosing a file never submits silently").toHaveLength(0);
  const uploadInput = page.locator('.upload-card input[type="file"]');
  await expect.poll(() => uploadInput.evaluate(input => [...(input.files || [])].map(file => file.name)), "the chosen file is retained in the upload form").toEqual(["struk-jelas.png"]);
  await expect(page.getByText(/1 gambar ·/)).toBeVisible();
  await expect(submit, "the retained file arms the explicit submit").toBeEnabled();
  expect(api.calls("/api/v1/documents", "POST"), "still nothing sent before the explicit submit").toHaveLength(0);
  await submit.click();
  await expect.poll(() => api.calls("/api/v1/documents", "POST").length, "the explicit submit posts the retained file exactly once").toBe(1);
  await expect.poll(() => uploadInput.evaluate(input => input.files?.length || 0), "a successful submit clears the retained file").toBe(0);
  await expect(page.getByText("Belum ada gambar dipilih")).toBeVisible();
  await expect(page.getByText("Dokumen diterima dan masuk tahap klasifikasi.")).toBeVisible();
});
