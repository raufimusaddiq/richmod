import { test, expect, reply } from "../support/fixtures.js";

test.describe("signed out", () => {
  test.beforeEach(({ api }) => {
    api.on("/api/v1/auth/me", () => reply({}, { status: 401 }));
  });

  test("login offers Google beside the password form, with keyboard hints on the fields", async ({ page }) => {
    await page.goto("/login", { waitUntil: "networkidle" });
    await expect(page.getByRole("heading", { name: "Masuk ke Richmod." })).toBeVisible();
    await expect(page.getByRole("link", { name: /Masuk dengan Google/ })).toHaveAttribute("href", "/api/v1/auth/google/start");
    await expect(page.getByText("atau dengan email")).toBeVisible();
    await expect(page.locator("#login-email")).toHaveAttribute("enterkeyhint", "next");
    await expect(page.locator("#login-password")).toHaveAttribute("enterkeyhint", "go");
    await expect(page.getByRole("button", { name: "Masuk ke Richmod" })).toBeVisible();
  });

  test("a Google error code from the redirect is shown in Indonesian, and an unknown code gets a generic line", { tag: "@desktop-only" }, async ({ page }) => {
    await page.goto("/login?error=google_email_mismatch", { waitUntil: "networkidle" });
    await expect(page.getByText("Email Google tidak cocok dengan email pada undangan.")).toBeVisible();
    await page.goto("/login?error=something_new", { waitUntil: "networkidle" });
    await expect(page.getByText("Tidak dapat masuk saat ini. Coba lagi.")).toBeVisible();
  });

  test("a wrong password shows one calm message and stays on the page", { tag: "@desktop-only" }, async ({ page, api }) => {
    api.on("/api/v1/auth/login", () => reply({ error: "invalid" }, { status: 401 }), { method: "POST" });
    await page.goto("/login", { waitUntil: "networkidle" });
    await page.locator("#login-email").fill("rafi@example.test");
    await page.locator("#login-password").fill("salah");
    await page.getByRole("button", { name: "Masuk ke Richmod" }).click();
    await expect(page.getByText("Email atau kata sandi tidak cocok.")).toBeVisible();
    expect(new URL(page.url()).pathname).toBe("/login");
  });

  test("decorative login icons are hidden from assistive technology, controls keep accessible names", { tag: "@desktop-only" }, async ({ page }) => {
    await page.goto("/login", { waitUntil: "networkidle" });
    await expect(page.locator(".login-context img"), "treeline image removed").toHaveCount(0);
    const icons = await page.locator(".login-shell svg").evaluateAll(nodes => nodes.map(node => ({ hidden: node.getAttribute("aria-hidden") === "true" || Boolean(node.closest('[aria-hidden="true"]')), label: node.getAttribute("aria-label") })));
    expect(icons.length, "decorative icons present").toBeGreaterThan(0);
    for (const icon of icons) expect(icon.hidden, "every icon decorative").toBe(true);
    await expect(page.getByRole("link", { name: "Kembali ke beranda" })).toBeVisible();
    await expect(page.getByRole("link", { name: /Masuk dengan Google/ })).toBeVisible();
    await expect(page.getByLabel("Email", { exact: true })).toBeVisible();
    await expect(page.getByLabel("Kata sandi", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Masuk ke Richmod" })).toBeVisible();
  });

  test.describe("stored light theme on public pages", () => {
    const themeState = page => page.evaluate(() => ({
      theme: document.documentElement.dataset.theme || "",
      publicTheme: document.documentElement.dataset.publicTheme || "",
      stored: (() => { try { return localStorage.getItem("richmod:theme") || ""; } catch { return ""; } })(),
      meta: document.querySelector('meta[name="theme-color"]')?.getAttribute("content") || "",
      rootScheme: getComputedStyle(document.documentElement).colorScheme,
      rootCanvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
      bodyBg: getComputedStyle(document.body).backgroundColor,
    }));
    const shellState = (page, selector) => page.locator(selector).first().evaluate(node => { const style = getComputedStyle(node); return { scheme: style.colorScheme, canvas: style.getPropertyValue("--canvas").trim(), bg: style.backgroundColor }; });
    const renderedBg = (page, selector) => page.locator(selector).first().evaluate(node => {
      const own = getComputedStyle(node).backgroundColor;
      let current = node;
      while (current) {
        const bg = getComputedStyle(current).backgroundColor;
        if (bg !== "rgba(0, 0, 0, 0)" && bg !== "transparent") return { own, rendered: bg, tag: current.tagName.toLowerCase(), cls: current.className || "" };
        current = current.parentElement;
      }
      return { own, rendered: "", tag: "", cls: "" };
    });
    const expectDarkPublic = (state, where) => {
      expect(state.stored, `${where}: stored preference stays light`).toBe("light");
      expect(state.meta, `${where}: browser theme-color is warm dark`).toBe("#0e0d0b");
      expect(state.rootScheme, `${where}: root scheme dark`).toBe("dark");
    };

    test.beforeEach(async ({ page }) => {
      await page.addInitScript(() => { try { localStorage.setItem("richmod:theme", "light"); } catch {} });
    });

    test("stored light does not alter warm-dark public shells, theme-color, or stored preference", async ({ page }) => {
      await page.goto("/login", { waitUntil: "networkidle" });
      await expect(page.getByRole("heading", { name: "Masuk ke Richmod." })).toBeVisible();
      let state = await themeState(page);
      expectDarkPublic(state, "login");
      expect(state.publicTheme, "login: public theme active").toBe("dark");
      await expect(page.locator(".login-shell")).toHaveCSS("color-scheme", "dark");
      expect(await shellState(page, ".login-shell"), "login stays warm dark despite stored light").toMatchObject({ scheme: "dark", canvas: "#0e0d0b", bg: "rgb(14, 13, 11)" });

      await page.goto("/", { waitUntil: "networkidle" });
      await expect(page.locator("#landing-title")).toBeVisible();
      state = await themeState(page);
      expectDarkPublic(state, "landing");
      expect(await shellState(page, ".landing-shell"), "landing stays warm dark despite stored light").toMatchObject({ scheme: "dark", bg: "rgb(14, 13, 11)" });

      await page.goto("/tidak-ada-halaman", { waitUntil: "networkidle" });
      await expect(page.getByRole("heading", { name: "Halaman tidak ditemukan" })).toBeVisible();
      state = await themeState(page);
      expectDarkPublic(state, "404");
      expect(state.publicTheme, "404: public theme active").toBe("dark");
      await expect(page.locator(".not-found")).toHaveCSS("color-scheme", "dark");
      expect(await shellState(page, ".not-found"), "404 main stays warm dark despite stored light").toMatchObject({ scheme: "dark", canvas: "#0e0d0b", bg: "rgb(14, 13, 11)" });
      const header = page.locator("header.public-nav-wrap").first();
      await expect(header).toBeVisible();
      const headerBg = await renderedBg(page, "header.public-nav-wrap");
      expect(headerBg.rendered, "404 header rendered background (walking parents past transparent) is warm dark").toBe("rgb(14, 13, 11)");
      expect(headerBg.rendered, "404 header is not mint").not.toBe("rgb(235, 244, 238)");
      expect(headerBg.rendered, "404 header is not pure black").not.toBe("rgb(0, 0, 0)");
      expect(state.bodyBg, "404 body background follows warm-dark canvas").toBe("rgb(14, 13, 11)");

      for (const [path, heading] of [["/privacy", "Kebijakan Privasi"], ["/terms", "Ketentuan Layanan"]]) {
        await page.goto(path, { waitUntil: "networkidle" });
        await expect(page.getByRole("heading", { name: heading })).toBeVisible();
        state = await themeState(page);
        expectDarkPublic(state, path);
        expect(state.publicTheme, `${path}: public theme active`).toBe("dark");
        expect(await shellState(page, ".public-legal"), `${path} stays warm dark despite stored light`).toMatchObject({ scheme: "dark", canvas: "#0e0d0b", bg: "rgb(14, 13, 11)" });
      }
    });
  });

  test.describe("invite", () => {
    test("Google activation posts the hash token, clears it, then leaves for the Google start URL", { tag: "@desktop-only" }, async ({ page, api }) => {
      api.on("/api/v1/auth/google/invite", () => ({}), { method: "POST" });
      await page.route("**/api/v1/auth/google/start", route => route.fulfill({ status: 200, contentType: "text/html", body: "<html><body>google</body></html>" }));
      await page.goto("/invite#token-abc", { waitUntil: "networkidle" });
      await expect(page.getByText("atau buat kata sandi", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: /Aktifkan dengan Google/ }).click();
      await page.waitForURL(/\/api\/v1\/auth\/google\/start$/);
      expect(api.calls("/api/v1/auth/google/invite", "POST")[0].body).toEqual({ token: "token-abc" });
    });

    test("a missing or bad token and mismatched passwords are refused with one message", { tag: "@desktop-only" }, async ({ page, api }) => {
      await page.goto("/invite", { waitUntil: "networkidle" });
      await page.getByRole("button", { name: /Aktifkan dengan Google/ }).click();
      await expect(page.getByText("Tautan atau kata sandi tidak valid.")).toBeVisible();
      expect(api.calls("/api/v1/auth/google/invite")).toHaveLength(0);
      await page.goto("/invite#token-abc", { waitUntil: "networkidle" });
      await expect(page.getByLabel("Kata sandi baru", { exact: true })).toBeVisible();
      await expect(page.getByLabel("Ulangi kata sandi", { exact: true })).toBeVisible();
      await expect(page.locator('label[for="invite-password"]')).toHaveText("Kata sandi baru");
      await expect(page.locator('label[for="invite-password"]')).toBeVisible();
      await expect(page.locator('label[for="invite-confirmation"]')).toHaveText("Ulangi kata sandi");
      await expect(page.locator('label[for="invite-confirmation"]')).toBeVisible();
      await expect(page.locator("#invite-password")).toBeVisible();
      await expect(page.locator("#invite-confirmation")).toBeVisible();
      const fields = page.locator('input[type="password"]');
      await expect(fields.first()).toHaveAttribute("minlength", "12");
      await fields.nth(0).fill("kata-sandi-panjang-1");
      await fields.nth(1).fill("kata-sandi-lain-123");
      await page.locator("form").getByRole("button").last().click();
      await expect(page.getByText("Tautan atau kata sandi tidak valid.")).toBeVisible();
      expect(api.calls("/api/v1/auth/dashboard-invites/accept")).toHaveLength(0);
    });

    test("a network failure is reported, then the message clears when the field is edited", { tag: "@desktop-only" }, async ({ page, api }) => {
      await page.route("**/api/v1/auth/dashboard-invites/accept", route => route.abort());
      await page.goto("/invite#token-abc", { waitUntil: "networkidle" });
      const fields = page.locator('input[type="password"]');
      await fields.nth(0).fill("kata-sandi-panjang-1");
      await fields.nth(1).fill("kata-sandi-panjang-1");
      await page.locator("form").getByRole("button").last().click();
      await expect(page.getByText(/Koneksi terputus/)).toBeVisible();
      await fields.nth(0).fill("kata-sandi-panjang-2");
      await expect(page.getByText(/Koneksi terputus/)).toHaveCount(0);
      expect(api.calls("/api/v1/auth/dashboard-invites/accept")).toHaveLength(0);
    });
  });
});
