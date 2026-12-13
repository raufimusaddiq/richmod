import { test, expect, reply } from "../support/fixtures.js";

test.describe("signed out", () => {
  test.beforeEach(({ api }) => {
    api.on("/api/v1/auth/me", () => reply({}, { status: 401 }));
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
});
