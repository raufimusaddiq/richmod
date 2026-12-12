import { test, expect } from "../support/fixtures.js";
import { idr as formatIdr } from "../support/data.js";
import { visualApi, visualUser } from "../support/visualApi.js";

const idr = value => formatIdr(value).replace(/[\u00a0\u202f]/g, " ");

const routes = ["/", "/transactions", "/analytics", "/wealth", "/inbox", "/documents", "/household", "/settings", "/admin"];
const viewports = [
  ["desktop", 1440, 900],
  ["tablet", 1024, 768],
  ["tablet-small", 700, 900],
  ["tablet-portrait", 768, 1024],
  ["mobile", 390, 844],
  ["mobile-360", 360, 800],
  ["mobile-320", 320, 667],
  ["wide", 2560, 1440],
];

const overflows = (page, slack = 1) => page.evaluate(extra => document.documentElement.scrollWidth > document.documentElement.clientWidth + extra, slack);

const moneyHero = page => page.evaluate(() => {
  const title = document.querySelector(".money-cell h2");
  const amount = document.querySelector(".money-cell-amount");
  const nav = document.querySelector(".mobile-nav");
  const titleRect = title?.getBoundingClientRect();
  const amountRect = amount?.getBoundingClientRect();
  const navRect = nav?.getBoundingClientRect();
  const navTop = navRect?.top ?? innerHeight;
  const clean = text => (text || "").replace(/[\u00a0\u202f]/g, " ").trim();
  return {
    titleVisible: Boolean(titleRect && titleRect.y >= 0 && titleRect.bottom <= navTop),
    amountVisible: Boolean(amountRect && amountRect.y >= 0 && amountRect.bottom <= navTop),
    amountText: clean(amount?.querySelector(".visually-hidden")?.textContent || amount?.textContent || ""),
  };
});

function trackConsole(page, ignore = []) {
  const errors = [];
  page.on("console", message => {
    if (message.type() !== "error") return;
    const text = message.text();
    if (text.includes("favicon") || ignore.some(part => text.includes(part))) return;
    errors.push(text);
  });
  return errors;
}

async function unreachableScrollers(page) {
  return page.evaluate(() => [...document.querySelectorAll("main *, aside *, dialog *")].filter(element => {
    const style = getComputedStyle(element);
    if (element.clientWidth === 0 || element.clientHeight === 0) return false;
    const scrollsX = (style.overflowX === "auto" || style.overflowX === "scroll") && element.scrollWidth > element.clientWidth + 1;
    const scrollsY = (style.overflowY === "auto" || style.overflowY === "scroll") && element.scrollHeight > element.clientHeight + 1;
    if (!scrollsX && !scrollsY) return false;
    const focusable = element.tabIndex >= 0 || Boolean(element.querySelector('a[href], button, input, select, textarea, [tabindex="0"]'));
    const named = element.tabIndex < 0 || Boolean(element.getAttribute("aria-label") || element.getAttribute("aria-labelledby"));
    return !(focusable && named);
  }).map(element => `${element.tagName.toLowerCase()}.${String(element.className).split(" ")[0]}`));
}

test.use({ user: visualUser() });

test.beforeEach(({ api }) => visualApi(api));

for (const [name, width, height] of viewports) {
  test.describe(`${name} ${width}x${height}`, () => {
    test.use({ viewport: { width, height } });

    test("every page fits, keeps amounts and headers inside cards, and renders no text below 12px", async ({ page }) => {
      const errors = trackConsole(page);
      for (const path of routes) {
        await page.goto(path, { waitUntil: "networkidle" });
        await page.locator("#main-content").waitFor();
        expect(await overflows(page, 0), `${path} has horizontal overflow`).toBe(false);
        const clippedAmounts = await page.evaluate(() => [...document.querySelectorAll(".transaction-amount")].filter(element => {
          const card = element.closest(".surface");
          return card && element.getBoundingClientRect().right > card.getBoundingClientRect().right + 1;
        }).length);
        expect(clippedAmounts, `${path} clips transaction amounts inside their card`).toBe(0);
        const clippedHeads = await page.evaluate(() => [...document.querySelectorAll(".table-head")].filter(element => {
          const card = element.closest(".surface");
          return element.scrollWidth > element.clientWidth + 1 || (element.lastElementChild && card && element.lastElementChild.getBoundingClientRect().right > card.getBoundingClientRect().right + 1);
        }).length);
        expect(clippedHeads, `${path} clips the transaction table header inside its card`).toBe(0);
        const smallText = await page.evaluate(() => [...document.querySelectorAll("body *")]
          .filter(element => element.children.length === 0 && (element.textContent || "").trim().length > 1)
          .map(element => ({ text: element.textContent.trim().slice(0, 30), size: Number.parseFloat(getComputedStyle(element).fontSize) }))
          .filter(entry => entry.size < 12));
        expect(smallText, `${path} renders text below 12px`).toEqual([]);

      }
      expect(errors, "browser console errors").toEqual([]);
    });

    test("calendar, tooltip and Catat dialog behave", async ({ page }) => {
      const errors = trackConsole(page);
      await page.goto("/analytics", { waitUntil: "networkidle" });
      await page.getByRole("tablist", { name: "Jenis laporan" }).getByRole("tab", { name: "Kalender" }).click();
      await page.getByRole("heading", { name: "Per bulan kalender" }).waitFor();
      await page.locator(".calendar-monthly-table").waitFor();
      await page.locator(".calendar-bar[data-month-bar]").first().waitFor();
      await page.locator(".calendar-bar[data-month-bar]").first().click();
      await page.locator(".calendar-detail-cell").waitFor();
      expect(await overflows(page), "analytics calendar has horizontal overflow").toBe(false);
      await page.getByRole("tablist", { name: "Jenis laporan" }).getByRole("tab", { name: "Periode gaji" }).click();
      await page.locator(".report-more > summary").click();
      await page.getByRole("heading", { name: "Ritme harian" }).waitFor();
      await page.locator(".cycle-spending-chart .recharts-bar-rectangle").first().hover();
      await page.locator(".chart-tooltip").waitFor();

      await page.goto("/transactions", { waitUntil: "networkidle" });
      const trigger = name === "mobile" || name === "mobile-360" || name === "mobile-320" ? page.getByRole("button", { name: "Catat transaksi" }) : page.getByRole("button", { name: "Tambah transaksi", exact: true });
      await trigger.click();
      await page.locator("dialog[open]").waitFor();
      await page.locator("dialog[open]").getByRole("button", { name: "Tutup", exact: true }).click();
      expect(errors, "browser console errors").toEqual([]);
    });

    if (name === "desktop") {
      test("admin metrics, clickable ID drawer and document hover colours", async ({ page }) => {
        await page.goto("/admin", { waitUntil: "networkidle" });
        await page.locator("#main-content").waitFor();
        await expect(page.locator(".admin-lane").first(), "admin lane renders").toBeVisible();
        const adminBg = await page.locator(".admin-metrics:visible").first().evaluate(element => getComputedStyle(element).backgroundColor);
        expect(adminBg, "admin metrics expose an empty separator cell, not a light panel").not.toBe("rgb(221, 220, 213)");
        expect(adminBg, "admin metrics background is transparent on the true-black canvas").toBe("rgba(0, 0, 0, 0)");
        await page.getByRole("tab", { name: "Proses", exact: true }).click();
        await page.locator("button.admin-link").first().waitFor();
        const link = await page.locator("button.admin-link").first().evaluate(element => {
          const style = getComputedStyle(element);
          return { display: style.display, background: style.backgroundColor, minHeight: style.minHeight };
        });
        expect(link.display, "admin ID inherited button flex layout").not.toBe("flex");
        expect(link.background, "admin ID has button background").toBe("rgba(0, 0, 0, 0)");
        expect(link.minHeight, "admin ID has button minimum height").toBe("0px");
        await page.locator("button.admin-link").first().click();
        await page.locator("aside[role='dialog']").waitFor();
        await expect(page.locator("aside[role='dialog']"), "admin job drawer is a modal dialog").toHaveCount(1);
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => !document.querySelector("aside[role='dialog']"));
        await expect(page.locator("aside[role='dialog']"), "admin drawer closes on Escape").toHaveCount(0);

        await page.goto("/transactions", { waitUntil: "networkidle" });
        const row = page.locator(".transaction-row").first();
        const surfaceMuted = await page.evaluate(() => {
          const probe = document.createElement("span");
          probe.style.backgroundColor = "var(--surface-muted)";
          document.body.appendChild(probe);
          const color = getComputedStyle(probe).backgroundColor;
          probe.remove();
          return color;
        });
        await row.hover();
        await expect.poll(() => row.evaluate(element => getComputedStyle(element).backgroundColor)).toBe(surfaceMuted);
        await row.focus();
        expect(await row.evaluate(element => getComputedStyle(element).outlineStyle), "transaction row has a keyboard focus ring").not.toBe("none");

        await page.goto("/documents", { waitUntil: "networkidle" });
        const card = page.locator(".document-card").first();
        const documentTokens = await page.evaluate(() => {
          const resolve = token => {
            const probe = document.createElement("span");
            probe.style.backgroundColor = `var(${token})`;
            document.body.appendChild(probe);
            const color = getComputedStyle(probe).backgroundColor;
            probe.remove();
            return color;
          };
          const mutedProbe = document.createElement("span");
          mutedProbe.style.color = "var(--ink)";
          document.body.appendChild(mutedProbe);
          const ink = getComputedStyle(mutedProbe).color;
          mutedProbe.remove();
          return { surfaceMuted: resolve("--surface-muted"), ink };
        });
        await card.hover();
        await expect(card, "document card uses approved dark primary hover background").toHaveCSS("background-color", documentTokens.surfaceMuted);
        await expect(card, "document card text stays the brand ink on hover").toHaveCSS("color", documentTokens.ink);
      });
    }
  });
}

test.describe("phone cycle review", () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test("the primary money hero is visible without scrolling, controls are 44px and the page never overflows", async ({ page }) => {
    await page.goto("/analytics", { waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    const hero = await moneyHero(page);
    expect(hero.titleVisible, "the primary money title is fully above the mobile nav at 390x844").toBe(true);
    expect(hero.amountVisible, "the primary money amount is fully above the mobile nav at 390x844").toBe(true);
    expect(hero.amountText, "the primary money amount renders the fixture surplus").toBe(idr("2800000"));
    const targets = await page.evaluate(() => [...document.querySelectorAll(".report-switch [role='tab'], .cycle-picker button, .cycle-picker select, .range-control-group button")].map(element => Math.round(element.getBoundingClientRect().height)));
    expect(targets.filter(height => height < 44), "phone controls are at least 44px tall").toEqual([]);
  });

  for (const [label, scenario, expectedAmount] of [["first cycle", { firstCycle: true }, idr("2800000")], ["no wealth", { noWealth: true }, idr("2800000")], ["no spending", { noSpending: true }, idr("0")], ["full cycle", { fullCycle: true }, idr("2800000")]]) {
    test(`${label}: no overflow and the primary money hero is visible`, async ({ page, api }) => {
      visualApi(api, { scenario });
      await page.goto("/analytics", { waitUntil: "networkidle" });
      await page.getByRole("heading", { name: "Sisa uang periode ini" }).waitFor();
      expect(await overflows(page)).toBe(false);
      const hero = await moneyHero(page);
      expect(hero.titleVisible, "the primary money title is fully above the mobile nav without scrolling").toBe(true);
      expect(hero.amountVisible, "the primary money amount is fully above the mobile nav without scrolling").toBe(true);
      expect(hero.amountText, "the primary money amount renders the scenario surplus").toBe(expectedAmount);
      if (label === "first cycle") await expect(page.locator(".kpi-cell[data-lead]"), "a missing comparison is named, never invented").toContainText("Belum ada pembanding");
    });
  }

  test("every keyboard stop on the dashboard is visible, named and shows a focus ring", async ({ page }) => {
    await page.goto("/analytics", { waitUntil: "networkidle" });
    await page.getByRole("heading", { name: "Sisa uang periode ini" }).waitFor();
    const stops = [];
    for (let step = 0; step < 55; step += 1) {
      await page.keyboard.press("Tab");
      if (await page.locator(".report-more:not([open]) > summary:focus").count()) await page.keyboard.press("Enter");
      const stop = await page.evaluate(() => {
        const element = document.activeElement;
        if (!element || element === document.body) return null;
        const rect = element.getBoundingClientRect();
        const tag = element.tagName.toLowerCase();
        const labelledBy = element.getAttribute("aria-labelledby");
        const name = (element.getAttribute("aria-label") || (labelledBy ? labelledBy.split(/\s+/).map(id => document.getElementById(id)?.textContent || "").join(" ") : "") || (tag === "svg" ? "" : element.textContent) || "").trim();
        const signature = () => {
          const style = getComputedStyle(element);
          return [style.outlineStyle, style.outlineWidth, style.boxShadow, style.backgroundColor, style.borderColor].join("|");
        };
        const focused = signature();
        element.blur();
        const unfocused = signature();
        element.focus();
        return { name: name.slice(0, 40), tag, role: element.getAttribute("role") || "", visible: rect.width > 0 && rect.height > 0, ring: focused !== unfocused };
      });
      if (stop) stops.push(stop);
    }
    expect(stops.length, "the dashboard is reachable by keyboard").toBeGreaterThan(5);
    expect(stops.filter(stop => !stop.visible), "no keyboard stop is invisible").toEqual([]);
    expect(stops.filter(stop => !stop.ring), "every keyboard stop shows a focus ring").toEqual([]);
    expect(stops.filter(stop => !stop.name), "every keyboard stop has an accessible name").toEqual([]);
    expect(stops.filter(stop => stop.role === "application"), "no chart is a focusable role=application stop").toEqual([]);
    expect(stops.some(stop => stop.name.includes("Tabel laju")), "the pace chart's data table is reachable by keyboard").toBe(true);
    expect(stops.some(stop => stop.name.includes("Nilai harian")), "the daily chart's table disclosure is reachable by keyboard").toBe(true);
  });

  test("scrolling regions on the dashboard and the document drawer are keyboard reachable and named", async ({ page }) => {
    await page.route("**/api/v1/documents/*/extraction", route => route.fulfill({ json: [{ stage: "RECEIPT", schemaVersion: 1, validated: true, output: { merchant: "Pasar Minggu", amount: "185000", description: `Belanja kebutuhan dapur ${"mingguan ".repeat(30)}` } }] }));
    const unreachable = {};
    for (const path of ["/analytics", "/documents"]) {
      await page.goto(path, { waitUntil: "networkidle" });
      await page.locator("#main-content").waitFor();
      if (path === "/documents") {
        await page.locator(".document-card").first().click();
        await page.locator(".detail-drawer").waitFor();
        await page.locator(".detail-drawer .extraction-detail").first().waitFor({ state: "attached" });
      }
      await page.evaluate(() => document.querySelectorAll("details").forEach(details => { details.open = true; }));
      if (path === "/documents") {
        const region = page.getByRole("region", { name: "Hasil ekstraksi terbaca, geser untuk semua isi" });
        await region.waitFor();
        await expect(region).toContainText("Pasar Minggu");
        await expect(region).toContainText("Rp 185.000");
        await expect(region).toHaveAttribute("tabindex", "0");
        await region.focus();
        await expect(region).toBeFocused();
      }
      unreachable[path] = await unreachableScrollers(page);
    }
    expect(Object.fromEntries(Object.entries(unreachable).filter(([, regions]) => regions.length)), "scrolling regions without keyboard access or a name").toEqual({});
  });
});

test.describe("wide shell", () => {
  test.use({ viewport: { width: 1920, height: 1080 } });

  test("the authenticated shell reaches the viewport edge", async ({ page }) => {
    await page.goto("/", { waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    expect(await page.evaluate(() => Math.abs(document.querySelector(".app-main").getBoundingClientRect().right - window.innerWidth) <= 1)).toBe(true);
  });
});

test.describe("signed out", () => {
  test.beforeEach(({ api }) => visualApi(api, { authenticated: false }));

  test("the login page fits a phone and submits to the existing endpoint", async ({ page, api }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto("/login", { waitUntil: "networkidle" });
    await page.getByRole("button", { name: "Masuk ke Richmod" }).waitFor();
    expect(await overflows(page), "mobile login has horizontal overflow").toBe(false);
    await page.locator("#login-email").fill("rafi@example.test");
    await page.locator("#login-password").fill("password-example");
    await page.getByRole("button", { name: "Masuk ke Richmod" }).click();
    await expect.poll(() => api.calls("/api/v1/auth/login", "POST").length, "login submits to the existing endpoint").toBeGreaterThan(0);
  });

  for (const [label, path, width, height, heading] of [["landing desktop", "/", 1440, 900, "Uang belanja sampai gajian"], ["landing tablet", "/", 1024, 768, "Uang belanja sampai gajian"], ["landing mobile", "/", 390, 844, "Uang belanja sampai gajian"], ["login desktop", "/login", 1440, 900, "Masuk ke Richmod."], ["login mobile", "/login", 390, 844, "Masuk ke Richmod."]]) {
    test(`${label} renders its heading without overflow or console errors`, async ({ page }) => {
      const errors = trackConsole(page, ["401"]);
      await page.setViewportSize({ width, height });
      await page.goto(path, { waitUntil: "networkidle" });
      await page.getByRole("heading", { name: heading }).waitFor();
      expect(await overflows(page)).toBe(false);
      if (label === "landing desktop") {
        await page.getByRole("link", { name: "Privasi" }).first().click();
        await page.getByRole("heading", { name: "Kebijakan Privasi", level: 1 }).waitFor();
      }
      expect(errors, "browser console errors").toEqual([]);
    });
  }

  test("the privacy and terms pages fit a tablet", async ({ page }) => {
    await page.setViewportSize({ width: 1024, height: 768 });
    for (const [path, heading] of [["/privacy", "Kebijakan Privasi"], ["/terms", "Ketentuan Layanan"]]) {
      await page.goto(path, { waitUntil: "networkidle" });
      await page.getByRole("heading", { name: heading, level: 1 }).waitFor();
      expect(await overflows(page), `${path} has horizontal overflow`).toBe(false);
    }
  });
});

test("a signed-in visitor on /login is sent to Beranda", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/login", { waitUntil: "networkidle" });
  await page.waitForURL(url => url.pathname === "/");
  await page.locator("#main-content").waitFor();
});

test.describe("approved dark theme", () => {
  const themeState = page => page.evaluate(() => ({
    theme: document.documentElement.dataset.theme || "",
    stored: (() => { try { return localStorage.getItem("richmod:theme") || ""; } catch { return ""; } })(),
    scheme: getComputedStyle(document.documentElement).colorScheme,
    canvasBg: (() => {
      const probe = document.createElement("span");
      probe.style.cssText = "position:absolute;visibility:hidden;transition:none;background:var(--canvas)";
      document.body.append(probe);
      const value = getComputedStyle(probe).backgroundColor;
      probe.remove();
      return value;
    })(),
    bodyBg: getComputedStyle(document.body).backgroundColor,
    htmlBg: getComputedStyle(document.documentElement).backgroundColor,
    meta: document.querySelector('meta[name="theme-color"]')?.getAttribute("content") || "",
  }));

  test("true-black canvas is the default across routes", async ({ page }) => {
    for (const path of routes) {
      await page.goto(path, { waitUntil: "networkidle" });
      await page.locator("#main-content").waitFor();
      const state = await themeState(page);
      expect(state.theme, `${path} defaults to dark theme`).toBe("dark");
      expect(state.scheme, `${path} defaults to dark color-scheme`).toBe("dark");
      expect(state.bodyBg, `${path} body background is true black`).toBe("rgb(0, 0, 0)");
      expect(state.canvasBg, `${path} canvas token resolves to true black`).toBe("rgb(0, 0, 0)");
      expect(state.htmlBg, `${path} html background is true black`).toBe("rgb(0, 0, 0)");
      expect(state.meta, `${path} theme-color meta is true black`).toBe("#000000");
    }
  });

  test("stored light theme persists across routes and reloads", async ({ page }) => {
    await page.addInitScript(() => { try { localStorage.setItem("richmod:theme", "light"); } catch {} });
    for (const path of ["/", "/transactions", "/analytics"]) {
      await page.goto(path, { waitUntil: "networkidle" });
      await page.locator("#main-content").waitFor();
      const state = await themeState(page);
      expect(state.theme, `${path} restores stored light theme`).toBe("light");
      expect(state.scheme, `${path} light theme uses light color-scheme`).toBe("light");
      expect(state.stored, `${path} keeps stored light theme`).toBe("light");
      expect(state.bodyBg, `${path} light canvas is not true black`).not.toBe("rgb(0, 0, 0)");
    }
    await page.reload({ waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    expect((await themeState(page)).theme, "light theme survives reload").toBe("light");
  });

  const luminance = rgb => {
    const channel = value => {
      const c = value / 255;
      return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    };
    const values = rgb.startsWith("rgb(") && rgb.endsWith(")") ? rgb.slice(4, -1).split(", ").map(Number) : [];
    expect(values, `${rgb} parses as rgb()`).toHaveLength(3);
    return 0.2126 * channel(values[0]) + 0.7152 * channel(values[1]) + 0.0722 * channel(values[2]);
  };
  const ratio = (a, b) => {
    const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x);
    return (high + 0.05) / (low + 0.05);
  };
  const probePairings = page => page.evaluate(() => {
    const read = (background, color) => {
      const probe = document.createElement("div");
      probe.style.cssText = `position:absolute;visibility:hidden;transition:none;background:${background};color:${color}`;
      document.body.append(probe);
      const style = getComputedStyle(probe);
      const result = { background: style.backgroundColor, color: style.color };
      probe.remove();
      return result;
    };
    return {
      accent: read("var(--accent)", "var(--on-accent)"),
      hover: read("var(--accent-hover)", "var(--on-accent)"),
    };
  });
  for (const stored of ["dark", "light"]) {
    test.describe(`accent contrast in ${stored} theme`, () => {
      test("hovering a spending category keeps its name and amount readable", async ({ page }) => {
        await page.addInitScript(theme => localStorage.setItem("richmod:theme", theme), stored);
        await page.goto("/analytics", { waitUntil: "networkidle" });
        await page.locator(".report-more > summary").click();
        const row = page.locator("#where button.cat-row").first();
        await row.hover();
        await expect(row).toHaveCSS("background-color", stored === "dark" ? "rgb(23, 23, 25)" : "rgb(223, 236, 229)");
        const [background, name, amount] = await row.evaluate(node => [
          getComputedStyle(node).backgroundColor,
          getComputedStyle(node.querySelector(".cat-name-text")).color,
          getComputedStyle(node.querySelector(".cat-amount")).color,
        ]);
        expect(ratio(name, background), "category name on hover").toBeGreaterThanOrEqual(4.5);
        expect(ratio(amount, background), "category amount on hover").toBeGreaterThanOrEqual(4.5);
      });

      test(`on-accent clears AA on accent and accent-hover (${stored})`, async ({ page }) => {
        await page.addInitScript(value => { try { localStorage.setItem("richmod:theme", value); } catch {} }, stored);
        await page.goto("/", { waitUntil: "networkidle" });
        await page.locator("#main-content").waitFor();
        const state = await themeState(page);
        expect(state.theme, `${stored} theme is actually applied`).toBe(stored);
        expect(state.scheme, `${stored} color-scheme is actually applied`).toBe(stored);
        const { accent, hover } = await probePairings(page);
        expect(ratio(accent.color, accent.background), `${stored} on-accent on accent: ${accent.color} on ${accent.background}`).toBeGreaterThanOrEqual(4.5);
        expect(ratio(hover.color, hover.background), `${stored} on-accent on accent-hover: ${hover.color} on ${hover.background}`).toBeGreaterThanOrEqual(4.5);
      });
    });
  }

  test("actual primary button label clears AA on accent and accent-hover in both themes", async ({ page }) => {
    const readButton = (page, selector) => page.evaluate(sel => {
      const el = document.querySelector(sel);
      if (!el) return null;
      el.style.transition = "none";
      const style = getComputedStyle(el);
      return { background: style.backgroundColor, color: style.color };
    }, selector);
    await page.goto("/", { waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    await expect(page.locator(".top-cta").first(), "actual primary button exists on Beranda").toBeAttached();
    for (const stored of ["dark", "light"]) {
      await page.evaluate(value => { try { localStorage.setItem("richmod:theme", value); } catch {} }, stored);
      await page.reload({ waitUntil: "networkidle" });
      await page.locator("#main-content").waitFor();
      const state = await themeState(page);
      expect(state.theme, `${stored} theme is actually applied before button read`).toBe(stored);
      expect(state.scheme, `${stored} color-scheme is actually applied before button read`).toBe(stored);
      for (const selector of [".quick-cta", ".top-cta"]) {
        const pair = await readButton(page, selector);
        if (!pair) continue;
        expect(ratio(pair.color, pair.background), `${stored} ${selector}: ${pair.color} on ${pair.background}`).toBeGreaterThanOrEqual(4.5);
        await page.locator(selector).first().hover();
        await page.waitForTimeout(50);
        const hoverPair = await readButton(page, selector);
        expect(ratio(hoverPair.color, hoverPair.background), `${stored} ${selector} hover: ${hoverPair.color} on ${hoverPair.background}`).toBeGreaterThanOrEqual(4.5);
      }
    }
    await expect(page.locator(".quick-cta, .top-cta").first(), "at least one actual primary button exists on Beranda").toBeAttached();
  });

  test("theme toggle persisted choice survives navigation", async ({ page }) => {
    await page.goto("/", { waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    await page.locator(".theme-toggle").first().waitFor({ state: "visible" });
    await expect(page.locator(".theme-toggle").first()).toBeVisible();
    const before = await themeState(page);
    const expected = before.theme === "light" ? "dark" : "light";
    await page.locator(".theme-toggle").first().click();
    await expect.poll(() => themeState(page)).toMatchObject({ theme: expected });
    const after = await themeState(page);
    expect(after.stored, "toggle persists choice to localStorage").toBe(after.theme);
    await page.goto("/analytics", { waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    expect((await themeState(page)).theme, "toggled theme persists across navigation").toBe(after.theme);
    await page.reload({ waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    expect((await themeState(page)).theme, "toggled theme persists across reload").toBe(after.theme);
  });
});

test.describe("phone center Catat button", () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test("circle protrudes above nav, button centred, Catat label below circle", async ({ page }) => {
    await page.goto("/", { waitUntil: "networkidle" });
    await page.locator("#main-content").waitFor();
    const nav = page.locator(".mobile-nav");
    const add = page.locator(".mobile-add");
    const circle = page.locator(".mobile-add .mobile-add-circle").or(page.locator(".mobile-add svg")).first();
    await expect(nav, "phone nav visible").toBeVisible();
    await expect(add, "center Catat button visible").toBeVisible();
    await expect(circle, "center circle or icon visible").toBeVisible();
    const geo = await page.evaluate(() => {
      const rect = el => { const r = el.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom, width: r.width, height: r.height, cx: r.left + r.width / 2 }; };
      const navEl = document.querySelector(".mobile-nav");
      const addEl = document.querySelector(".mobile-nav .mobile-add");
      const circleEl = document.querySelector(".mobile-nav .mobile-add .mobile-add-circle") || addEl;
      const iconEl = addEl.querySelector("svg");
      const spans = [...addEl.querySelectorAll(":scope > span")];
      const labelEl = spans.find(el => el.textContent.trim() === "Catat") || [...addEl.querySelectorAll("span")].find(el => el.textContent.trim() === "Catat");
      const items = [...navEl.children].map(el => rect(el));
      const addIndex = [...navEl.children].indexOf(addEl);
      const leftItem = items[addIndex - 1];
      const rightItem = items[addIndex + 1];
      return {
        viewportWidth: document.documentElement.clientWidth,
        nav: rect(navEl),
        add: rect(addEl),
        circle: circleEl ? rect(circleEl) : null,
        icon: iconEl ? rect(iconEl) : null,
        label: labelEl ? rect(labelEl) : null,
        labelText: labelEl?.textContent.trim() || "",
        addIndex,
        leftItem,
        rightItem,
        navChildren: navEl.children.length,
      };
    });
    const note = JSON.stringify(geo);
    expect(geo.navChildren, `phone nav has five slots: ${note}`).toBe(5);
    expect(geo.add.left >= 0 && geo.add.right <= geo.viewportWidth + 1, `center button inside viewport width: ${note}`).toBe(true);
    expect(Math.abs(geo.add.cx - geo.viewportWidth / 2), `center button horizontally centred: ${note}`).toBeLessThanOrEqual(2);
    if (geo.leftItem && geo.rightItem) expect(Math.abs(geo.add.cx - (geo.leftItem.cx + geo.rightItem.cx) / 2), `center button centred between neighbours: ${note}`).toBeLessThanOrEqual(2);
    expect(geo.circle && geo.circle.top < geo.nav.top - 1, `circle protrudes above nav bar: ${note}`).toBe(true);
    expect(geo.add.top < geo.nav.top - 1, `button top protrudes above nav bar: ${note}`).toBe(true);
    expect(geo.circle.width, `circle is round, not icon-only: ${note}`).toBeGreaterThanOrEqual(44);
    expect(Math.abs(geo.circle.width - geo.circle.height), `circle width equals height: ${note}`).toBeLessThanOrEqual(2);
    expect(Math.abs(geo.circle.cx - geo.add.cx), `circle centred on button: ${note}`).toBeLessThanOrEqual(2);
    if (geo.icon) expect(geo.icon.top >= geo.circle.top - 1 && geo.icon.bottom <= geo.circle.bottom + 1, `icon sits inside circle: ${note}`).toBe(true);
    expect(geo.labelText, `Catat label renders below circle: ${note}`).toBe("Catat");
    expect(geo.label && geo.label.top >= geo.circle.bottom - 1, `Catat label below circle: ${note}`).toBe(true);
    expect(geo.label && geo.label.bottom <= geo.nav.bottom + 1, `Catat label inside nav bar: ${note}`).toBe(true);
    const activeLine = await page.evaluate(() => {
      const navEl = document.querySelector(".mobile-nav");
      const activeEl = navEl.querySelector("a.active");
      const before = getComputedStyle(navEl, "::before");
      const navRect = navEl.getBoundingClientRect();
      const activeRect = activeEl?.getBoundingClientRect();
      return {
        content: before.content,
        height: Number.parseFloat(before.height),
        top: Number.parseFloat(before.top),
        opacity: Number.parseFloat(before.opacity),
        background: before.backgroundColor,
        width: Number.parseFloat(before.width),
        transform: before.transform,
        navTop: navRect.top,
        navHeight: navRect.height,
        activeLeft: activeRect?.left ?? null,
        activeRight: activeRect?.right ?? null,
        activeTop: activeRect?.top ?? null,
        activeHref: activeEl?.getAttribute("href") || "",
      };
    });
    const activeNote = JSON.stringify(activeLine);
    expect(activeLine.activeHref, `active mobile nav item is Beranda on /: ${activeNote}`).toBe("/");
    expect(activeLine.content, `mobile nav active indicator renders ::before: ${activeNote}`).not.toBe("none");
    expect(activeLine.height, `mobile nav active line is 2px tall: ${activeNote}`).toBe(2);
    expect(activeLine.top, `mobile nav active line sits at nav top: ${activeNote}`).toBe(0);
    expect(activeLine.opacity, `mobile nav active line is visible: ${activeNote}`).toBe(1);
    expect(activeLine.width, `mobile nav active line has slide width: ${activeNote}`).toBeGreaterThan(0);
    expect(await overflows(page), "phone nav page has no horizontal overflow").toBe(false);
    await expect(page.locator(".mobile-review"), "phone shows .mobile-review affordance").toBeVisible();
    await expect(page.locator(".mobile-review")).toHaveAttribute("href", "/inbox");
  });
});

test.describe("1101px desktop breakpoint with long household name", () => {
  test.use({ viewport: { width: 1101, height: 900 } });

  test("long household name does not overflow the topbar or page", async ({ page, api }) => {
    api.use(({ path }) => (path === "/api/v1/auth/me" ? { id: "user-long", displayName: "Keluarga Panjang Sekali Untuk Pengujian", email: "panjang@example.test", isSuperAdmin: false, householdName: "Keluarga Besar Putra Wijaya Kusuma Dengan Nama Sangat Panjang Sekali", household: { role: "OWNER" } } : undefined));
    for (const path of ["/", "/transactions", "/analytics", "/household"]) {
      await page.goto(path, { waitUntil: "networkidle" });
      await page.locator("#main-content").waitFor();
      expect(await overflows(page, 0), `${path} at 1101px with long household name has horizontal overflow`).toBe(false);
      await page.locator(".profile-name").waitFor({ state: "visible" });
      await page.locator(".theme-toggle").first().waitFor({ state: "visible" });
      const shell = await page.evaluate(() => {
        const rect = el => { const r = el.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom, width: r.width, height: r.height }; };
        const topbar = document.querySelector(".app-topbar");
        const name = document.querySelector(".profile-name");
        const profileButton = document.querySelector(".profile-button");
        const actions = document.querySelector(".top-actions");
        const theme = document.querySelector(".theme-toggle");
        const menu = document.querySelector(".top-nav");
        const firstLabel = menu.querySelector("a span");
        const nameStyle = getComputedStyle(name);
        return {
          viewport: document.documentElement.clientWidth,
          topbar: rect(topbar),
          menu: rect(menu),
          firstLabelHeight: rect(firstLabel).height,
          lineHeight: parseFloat(getComputedStyle(firstLabel).lineHeight),
          name: rect(name),
          profileButton: rect(profileButton),
          actions: rect(actions),
          theme: rect(theme),
          nameText: name.textContent.trim(),
          nameDisplay: nameStyle.display,
          nameOverflow: nameStyle.overflow,
          nameTextOverflow: nameStyle.textOverflow,
          nameWhiteSpace: nameStyle.whiteSpace,
          nameMaxWidth: nameStyle.maxWidth,
          profileButtonRight: rect(profileButton).right,
        };
      });
      const note = `${path} ${JSON.stringify(shell)}`;
      expect(shell.firstLabelHeight, `Hari ini stays on one line: ${note}`).toBeLessThanOrEqual(shell.lineHeight + 1);
      expect(shell.menu.right, `navigation stays clear of actions: ${note}`).toBeLessThanOrEqual(shell.actions.left);
      expect(shell.nameText, `profile name shows long household name: ${note}`).toContain("Keluarga Besar Putra Wijaya Kusuma");
      expect(shell.topbar.right <= shell.viewport + 1, `topbar fits 1101px: ${note}`).toBe(true);
      expect(shell.actions.right <= shell.viewport + 1, `top actions fit 1101px: ${note}`).toBe(true);
      expect(shell.name.right <= shell.viewport + 1, `profile name box fits 1101px: ${note}`).toBe(true);
      expect(shell.name.left >= shell.topbar.left - 1, `profile name inside topbar: ${note}`).toBe(true);
      expect(shell.nameDisplay, `profile name rendered at desktop width: ${note}`).not.toBe("none");
      expect(shell.nameOverflow, `long household name clips instead of widening: ${note}`).toBe("hidden");
      expect(shell.nameTextOverflow, `long household name ellipsizes: ${note}`).toBe("ellipsis");
      expect(shell.nameWhiteSpace, `long household name stays one line: ${note}`).toBe("nowrap");
      expect(shell.nameMaxWidth, `profile name has bounded max-width: ${note}`).not.toBe("none");
      expect(shell.theme.right <= shell.viewport + 1, `theme toggle fits 1101px: ${note}`).toBe(true);
      expect(shell.theme.width, `theme toggle is a 44px target: ${note}`).toBeGreaterThanOrEqual(44);
      expect(shell.profileButton.right <= shell.viewport + 1, `profile button fits 1101px: ${note}`).toBe(true);
    }
  });
});
