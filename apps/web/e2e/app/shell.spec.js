import { test, expect, reply } from "../support/fixtures.js";
import { owner, superAdmin } from "../support/data.js";
import { layoutApi } from "../support/layoutApi.js";

const isPhone = page => page.viewportSize().width <= 600;
const rupiah = amount => new Intl.NumberFormat("id-ID", { style: "currency", currency: "IDR", maximumFractionDigits: 0 }).format(amount);
const profileButton = page => page.getByRole("button", { name: "Menu profil", exact: true });
const profileDialog = page => page.getByRole("dialog", { name: "Menu profil", exact: true });
async function gotoLanding(page, api) {
  api.on("/api/v1/auth/me", () => reply({}, { status: 401 }));
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator("#landing-title")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Uang belanja sampai gajian" })).toBeVisible();
  return api.requests.length;
}
function expectNoMutations(api, since) {
  expect(api.requests.slice(since).filter(request => request.method !== "GET"), "demo makes no mutations").toEqual([]);
  expect(api.requests.length, "demo interaction stays local").toBe(since);
}
const waiting = n => Array.from({ length: n }, (_, index) => ({ id: `review-${index}`, reason: "AMBIGUOUS_CATEGORY", amount: "10000", merchantName: "Warung", transactionAt: "2026-09-05T15:00:00+07:00", sourceType: "BANK_EMAIL", proposalStatus: "NEEDS_REVIEW", missingFacts: ["category"] }));

test("the navigation is five places, and on a phone four tabs around one add button without an overflow menu", async ({ page }) => {
  await page.goto("/", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  if (isPhone(page)) {
    const bar = page.getByRole("navigation", { name: "Navigasi utama seluler" });
    await expect(bar).toBeVisible();
    const items = await bar.locator("a, button").evaluateAll(nodes => nodes.map(node => node.getAttribute("aria-label")?.startsWith("Perlu dicek") || node.getAttribute("aria-label")?.startsWith("Periksa,") ? node.getAttribute("aria-label").split(",")[0] : node.getAttribute("aria-label") || node.textContent.trim()));
    expect(items, "Hari ini · Catatan · + · Pola · Kekayaan").toEqual(["Hari ini", "Catatan", "Catat transaksi", "Pola", "Kekayaan"]);
    await expect(page.getByText("Lainnya", { exact: true }), "there is no overflow menu").toHaveCount(0);
    expect(await bar.locator("svg").evaluateAll(icons => icons.every(icon => icon.getAttribute("aria-hidden") === "true" || icon.closest('[aria-hidden="true"]'))), "icons are decorative").toBe(true);
    const add = await bar.getByRole("button", { name: "Catat transaksi" }).boundingBox();
    expect(add.width, "the add button is an elevated 52px target").toBeGreaterThanOrEqual(52);
  } else {
    const side = page.getByRole("navigation", { name: "Navigasi utama", exact: true });
    expect(await side.getByRole("link").allTextContents()).toEqual(["Hari ini", "Catatan", "Periksa", "Pola", "Kekayaan"]);
    await expect(page.getByRole("navigation", { name: "Navigasi utama seluler" }), "the phone bar is hidden on a wide screen").toBeHidden();
  }
});

test("Perlu dicek is conditional: the link and the phone review appear only while decisions wait", async ({ page, api }) => {
  await page.goto("/", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  await expect(page.locator(".mobile-review .nav-badge"), "no decisions waiting, no badge").toHaveCount(0);
  if (isPhone(page)) await expect(page.getByRole("link", { name: "Periksa" }), "plain name while nothing waits").toBeVisible();

  api.on("/api/v1/reviews", () => reply(waiting(3), { headers: { "X-Decision-Count": "3" } }));
  await page.reload({ waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  if (isPhone(page)) {
    await expect(page.locator(".mobile-review"), "the phone control carries the count").toBeVisible();
    await expect(page.getByRole("link", { name: "Periksa, 3 menunggu" })).toBeVisible();
    await expect(page.locator(".mobile-review .nav-badge")).toHaveText("3");
    await expect(page.locator(".mobile-review .nav-badge")).toHaveAttribute("aria-hidden", "true");
    await expect(page.locator(".mobile-review")).toHaveAttribute("href", "/inbox");
  } else {
    const link = page.getByRole("link", { name: "Periksa, 3 item menunggu keputusan" });
    await expect(link, "the control carries the accessible name, the badge is decorative").toBeVisible();
    await expect(link.locator(".nav-badge")).toHaveAttribute("aria-hidden", "true");
    await expect(page.locator(".mobile-review"), "the phone control is hidden on a wide screen").toBeHidden();
  }
});

test("Kekayaan highlights Kekayaan and Pengaturan highlights Keluarga in Menu profil", async ({ page }) => {
  const current = async () => page.locator("nav[aria-label^='Navigasi utama'] a[aria-current='page']:visible").first().textContent();
  await page.goto("/wealth", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  expect(await current()).toBe("Kekayaan");
  await page.goto("/analytics?view=wealth", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  expect(await current()).toBe("Kekayaan");
  await page.goto("/settings", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  const navCurrent = await page.locator("nav[aria-label^='Navigasi utama'] a[aria-current='page']:visible").count();
  expect(navCurrent, "Pengaturan has no top-nav tab; Keluarga lives in Menu profil").toBe(0);
  const trigger = profileButton(page);
  await trigger.click();
  const dialog = profileDialog(page);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("link", { name: "Keluarga" })).toHaveAttribute("aria-current", "page");
  await dialog.getByRole("button", { name: "Keluar" }).focus();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(trigger).toBeFocused();
});

test("Menu profil is a dialog with plain links and buttons, and Escape restores focus on mobile", async ({ page, api }) => {
  test.skip(!isPhone(page), "mobile profile placement");
  api.user = superAdmin();
  await page.goto("/", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  const trigger = profileButton(page);
  await trigger.click();
  const dialog = profileDialog(page);
  await expect(dialog).toBeVisible();
  await expect(trigger).toHaveAttribute("aria-expanded", "true");
  await expect(dialog.getByRole("menuitem"), "plain controls, not menuitems").toHaveCount(0);
  await expect(dialog.getByRole("link", { name: "Keluarga" })).toBeVisible();
  await expect(dialog.getByRole("link", { name: "Admin" })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Keluar" })).toBeVisible();
  const hitTarget = await page.evaluate(() => {
    const circle = document.querySelector(".mobile-add-circle");
    const box = circle.getBoundingClientRect();
    const hit = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
    return { backdrop: Boolean(hit?.closest(".profile-backdrop")), nav: Boolean(hit?.closest(".mobile-nav")), hitClass: hit?.className || "" };
  });
  expect(hitTarget.backdrop, "profile backdrop covers the add button").toBe(true);
  expect(hitTarget.nav, "no click-through to mobile nav").toBe(false);
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  await expect(trigger, "focus returns to the trigger").toBeFocused();

  api.user = owner();
  await page.reload({ waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  await profileButton(page).click();
  const memberDialog = profileDialog(page);
  await expect(memberDialog).toBeVisible();
  await expect(memberDialog.getByRole("link", { name: "Keluarga" })).toBeVisible();
  await expect(memberDialog.getByRole("link", { name: "Admin" }), "a member has no Admin link").toHaveCount(0);
  await expect(memberDialog.getByRole("button", { name: "Keluar" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(memberDialog).toBeHidden();
  await expect(profileButton(page)).toBeFocused();
});

test("the header uses the signed-in family's name and keeps the controls on the right at tablet and phone widths", { tag: "@desktop-only" }, async ({ page, api }) => {
  api.user = owner({ householdName: undefined, household: { id: "family-test", role: "OWNER" } });
  api.on("/api/v1/household", () => ({ id: "family-test", name: "Keluarga Putra" }));
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator(".profile-name")).toHaveText("Keluarga Putra");
  for (const width of [820, 390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    await expect.poll(() => page.locator(".app-topbar").evaluate(bar => {
      const left = bar.querySelector(".brand").getBoundingClientRect().left;
      const right = bar.getBoundingClientRect().right - bar.querySelector(".top-actions").getBoundingClientRect().right;
      return Math.abs(left - right);
    })).toBeLessThan(1);
    if (width === 820) await expect(page.locator(".top-nav")).toBeVisible();
    else await expect(page.locator(".mobile-nav")).toBeVisible();
  }
});

test("the inbox count is fetched once for the shell, not once per navigation", async ({ page, api }) => {
  await page.goto("/", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  const before = api.calls("/api/v1/reviews").length;
  const link = isPhone(page) ? page.getByRole("navigation", { name: "Navigasi utama seluler" }) : page.getByRole("navigation", { name: "Navigasi utama", exact: true });
  for (const name of ["Catatan", "Pola", "Kekayaan", "Hari ini"]) {
    await link.getByRole("link", { name }).click();
    await page.locator("#main-content").waitFor();
  }
  expect(api.calls("/api/v1/reviews").length - before, "in-app navigation never re-fetches the review count").toBeLessThanOrEqual(1);
});

test("a screen view is reported as a bounded screen key, never a path or id", { tag: "@desktop-only" }, async ({ page, api }) => {
  await page.goto("/transactions?q=secret", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  await expect.poll(() => api.telemetry.length).toBeGreaterThan(0);
  expect(api.telemetry[0]).toEqual({ screen: "transactions", action: "SCREEN_VIEW" });
});

test("the page extends under the notch", { tag: "@desktop-only" }, async ({ page }) => {
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.locator('meta[name="viewport"]')).toHaveAttribute("content", /viewport-fit=cover/);
});

test("a platform admin sees the Admin link in Menu profil and a member does not", { tag: "@desktop-only" }, async ({ page, api }) => {
  test.skip(isPhone(page), "the wide-screen profile placement");
  layoutApi(api);
  api.user = superAdmin();
  await page.goto("/", { waitUntil: "networkidle" });
  await profileButton(page).click();
  const dialog = profileDialog(page);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("link", { name: "Admin" })).toHaveAttribute("href", "/admin");
  await dialog.getByRole("link", { name: "Admin" }).click();
  await page.locator("#main-content").waitFor();
  await expect(page).toHaveURL(/\/admin/);
  await expect(page.getByRole("heading", { name: "Operasional" })).toBeVisible();
  api.user = owner();
  await page.goto("/", { waitUntil: "networkidle" });
  await page.locator("#main-content").waitFor();
  await profileButton(page).click();
  await expect(profileDialog(page)).toBeVisible();
  await expect(profileDialog(page).getByRole("link", { name: "Admin" }), "a member has no Admin link").toHaveCount(0);
  await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
});

test.describe("the session", () => {
  test("a session that cannot be checked says so and retries, instead of signing the user out", { tag: "@desktop-only" }, async ({ page, api }) => {
    let healthy = false;
    api.on("/api/v1/auth/me", () => (healthy ? undefined : reply({}, { status: 503 })));
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await expect(page.getByRole("alert")).toContainText("Sesi belum dapat diperiksa");
    await expect(page.locator("#landing-title"), "an outage is not a logout").toHaveCount(0);
    healthy = true;
    await page.getByRole("button", { name: "Coba lagi" }).click();
    await page.locator("#main-content").waitFor();
  });

  test("only a 401 shows the landing page", { tag: "@desktop-only" }, async ({ page, api }) => {
    api.on("/api/v1/auth/me", () => reply({}, { status: 401 }));
    await page.goto("/", { waitUntil: "networkidle" });
    await expect(page.locator("#landing-title")).toBeVisible();
    await expect(page.getByRole("heading", { name: "Uang belanja sampai gajian" })).toBeVisible();
  });

  test("signed-out demo: days slider updates daily amount locally", async ({ page, api }) => {
    const since = await gotoLanding(page, api);
    const dayBeat = page.locator(".landing-beat").filter({ hasText: "Belanja per hari" });
    const daysSlider = dayBeat.getByLabel("Jumlah hari sampai gajian");
    await daysSlider.focus();
    await page.keyboard.press("ArrowRight");
    await expect(daysSlider).toHaveValue("13");
    await expect(dayBeat.getByText("Per hari jika dibagi rata selama 13 hari.")).toBeVisible();
    await expect(dayBeat.locator(".landing-num")).toHaveText(rupiah(375385));
    expectNoMutations(api, since);
  });

  test("signed-out demo: extra savings updates available balance and daily note locally", async ({ page, api }) => {
    const since = await gotoLanding(page, api);
    const dayBeat = page.locator(".landing-beat").filter({ hasText: "Belanja per hari" });
    const daysSlider = dayBeat.getByLabel("Jumlah hari sampai gajian");
    await daysSlider.focus();
    await page.keyboard.press("ArrowRight");
    await expect(daysSlider).toHaveValue("13");
    const savingsBeat = page.locator(".landing-beat").filter({ hasText: "Rencana tabungan" });
    await savingsBeat.getByLabel("Tambahan tabungan").selectOption("500000");
    await expect(savingsBeat).toContainText(`Sisa belanja${rupiah(4380000)}`);
    await expect(savingsBeat.locator(".landing-note")).toHaveText(`Sekitar ${rupiah(336923)} per hari selama 13 hari.`);
    expectNoMutations(api, since);
  });

  test("signed-out demo: tour tabs switch copy and frame locally", async ({ page, api }) => {
    const since = await gotoLanding(page, api);
    const tour = page.locator(".landing-tour");
    const modes = tour.getByRole("group", { name: "Tampilan demo Richmod" });
    await page.getByRole("button", { name: "Coba dengan data contoh" }).click();
    const sample = page.getByRole("dialog", { name: "Dasbor contoh keluarga Putra" });
    await expect(sample.getByRole("heading", { name: "Sabtu, 12 Desember 2026" })).toBeVisible();
    await expect(sample.locator(".home-chart-svg text").last()).toHaveText("12 Des");
    await expect(sample.getByText("Sisa uang setelah menabung")).toBeVisible();
    await sample.getByRole("button", { name: "+ Catat" }).click();
    await sample.getByLabel("Nama pengeluaran").fill("Ongkos");
    await sample.getByLabel("Jumlah (Rp)").fill("10000");
    await sample.getByRole("button", { name: "Simpan di contoh" }).click();
    await expect(sample.getByText("Rp4,87 juta")).toBeVisible();
    await sample.getByRole("button", { name: "Semua transaksi" }).click();
    await expect(sample.getByText("Ongkos")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(sample).toBeHidden();
    const check = modes.getByRole("button", { name: "Periksa" });
    await check.hover();
    await expect(check).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
    await expect(check).toHaveCSS("color", "rgb(250, 248, 244)");
    await expect(tour.getByRole("heading", { name: "Jelajahi Richmod" })).toBeVisible();
    await expect(modes.getByRole("button", { name: "Hari ini" })).toHaveAttribute("aria-pressed", "true");
    await expect(tour.locator(".landing-tour-copy")).toHaveText("Sisa uang sampai gajian, catatan terbaru, dan rincian per kategori.");
    for (const [name, copy] of [["Catatan", "Semua catatan keluarga dalam satu daftar. Coba cari “pasar”."], ["Periksa", "Catatan yang belum jelas menunggu keputusanmu di Kotak Tinjauan."], ["Pola", "Bandingkan belanja dua periode untuk melihat perubahan."], ["Kekayaan", "Total aset dikurangi sisa pinjaman menjadi kekayaan bersih."]]) {
      await modes.getByRole("button", { name }).click();
      await expect(modes.getByRole("button", { name })).toHaveAttribute("aria-pressed", "true");
      await expect(tour.locator(".landing-tour-copy")).toHaveText(copy);
      await expect(tour.locator(".landing-demo-frame")).toContainText(name);
    }
    await modes.getByRole("button", { name: "Hari ini" }).click();
    await expect(modes.getByRole("button", { name: "Hari ini" })).toHaveAttribute("aria-pressed", "true");
    await expect(tour.locator(".landing-tour-copy")).toHaveText("Sisa uang sampai gajian, catatan terbaru, dan rincian per kategori.");
    expectNoMutations(api, since);
    const footer = page.getByRole("navigation", { name: "Tautan publik" });
    await expect(footer.getByRole("link")).toHaveText(["Undangan", "Privasi", "Ketentuan"]);
    const demo = await tour.locator(".landing-demo-frame").boundingBox();
    const bottom = await page.locator(".public-footer").boundingBox();
    expect(Math.abs(bottom.x - demo.x) + Math.abs(bottom.width - demo.width)).toBeLessThan(1);
    await expect(page).toHaveURL(/\/$/);
  });

  test("signed-out demo: Periksa Jumlah di struk beda blocks saving, sama allows locally", async ({ page, api }) => {
    const since = await gotoLanding(page, api);
    const tour = page.locator(".landing-tour");
    await tour.getByRole("group", { name: "Tampilan demo Richmod" }).getByRole("button", { name: "Periksa" }).click();
    const checkScreen = tour.locator('[data-tour-screen="check"]');
    const saveButton = checkScreen.getByRole("button", { name: /Simpan sebagai catatan|Sudah tersimpan/ });
    await checkScreen.getByLabel("Jumlah di struk").selectOption("beda");
    await expect(saveButton, "beda blocks saving").toBeDisabled();
    await expect(checkScreen.locator(".landing-tour-status")).toContainText("belum cocok");
    await checkScreen.getByLabel("Jumlah di struk").selectOption("sama");
    await expect(saveButton, "sama allows saving").toBeEnabled();
    await saveButton.click();
    await expect(checkScreen.locator(".landing-tour-status")).toContainText("Tersimpan di contoh");
    expectNoMutations(api, since);
  });

  test("signed-out demo: Kekayaan paying loan reduces Rekening and debt, net unchanged locally", async ({ page, api }) => {
    const since = await gotoLanding(page, api);
    const tour = page.locator(".landing-tour");
    await tour.getByRole("group", { name: "Tampilan demo Richmod" }).getByRole("button", { name: "Kekayaan" }).click();
    const assetsScreen = tour.locator('[data-tour-screen="assets"]');
    const net = assetsScreen.locator(".landing-tour-net strong");
    await expect(net).toHaveText(rupiah(10380000));
    await expect(assetsScreen.locator(".landing-tour-assetlist")).toContainText(`Rekening${rupiah(4880000)}`);
    await expect(assetsScreen.locator(".landing-tour-assetlist")).toContainText(`Sisa pinjaman−${rupiah(750000)}`);
    await assetsScreen.getByLabel("Contoh bayar pinjaman dari Rekening").selectOption("750000");
    await expect(assetsScreen.locator(".landing-tour-assetlist")).toContainText(`Rekening${rupiah(4130000)}`);
    await expect(assetsScreen.locator(".landing-tour-assetlist")).toContainText(`Sisa pinjaman−${rupiah(0)}`);
    await expect(net, "paying the loan from Rekening leaves net unchanged").toHaveText(rupiah(10380000));
    await expect(assetsScreen.locator(".landing-tour-status")).toHaveText(`Ini hanya contoh hitungan, bukan pembayaran sungguhan. Membayar pokok pinjaman dari Rekening mengurangi Rekening dan sisa pinjaman dengan jumlah yang sama, tanpa bunga, jadi kekayaan bersih tetap ${rupiah(10380000)}.`);
    expectNoMutations(api, since);
  });

  test("an account without a household sees the waiting screen, can check again and sign out", { tag: "@desktop-only" }, async ({ page, api }) => {
    api.user = superAdmin();
    api.user = { ...api.user, household: null };
    let activated = false;
    api.on("/api/v1/auth/me", () => (activated ? { ...superAdmin(), email: "rafi@example.test" } : undefined));
    api.on("/api/v1/auth/logout", () => ({ ok: true }), { method: "POST" });
    await page.goto("/", { waitUntil: "networkidle" });
    await expect(page.getByText("RUANG KELUARGA BELUM AKTIF")).toBeVisible();
    await expect(page.getByRole("heading", { name: "Akun kamu sudah terdaftar." })).toBeVisible();
    await expect(page.getByText("Rafi", { exact: true })).toBeVisible();
    await expect(page.getByText("rafi@example.test")).toBeVisible();
    await expect(page.getByRole("link", { name: "Buka Konsol Admin" }), "a platform admin keeps a way into the console").toBeVisible();
    await expect(page.getByRole("button", { name: "Keluar" })).toBeVisible();
    activated = true;
    await page.getByRole("button", { name: "Periksa status" }).click();
    await page.locator("#main-content").waitFor();
  });
});

test("an unknown address shows the Indonesian not-found page with a way back to Beranda", { tag: "@desktop-only" }, async ({ page }) => {
  await page.goto("/tidak-ada-halaman", { waitUntil: "networkidle" });
  await expect(page.getByText("Halaman tidak ditemukan").first()).toBeVisible();
  await expect(page.getByRole("link", { name: /Kembali ke Beranda/ })).toHaveAttribute("href", "/");
  await expect(page).toHaveTitle("Halaman tidak ditemukan · Richmod");
});

test("a household-less account makes no household-scoped requests", { tag: "@desktop-only" }, async ({ page, api }) => {
  api.user = { ...superAdmin(), household: null };
  await page.goto("/", { waitUntil: "networkidle" });
  await expect(page.getByText("RUANG KELUARGA BELUM AKTIF")).toBeVisible();
  expect(api.requests.filter(request => /\/(reviews|analytics|transactions|categories)/.test(request.path)), "no household data is fetched before a household exists").toEqual([]);
});
