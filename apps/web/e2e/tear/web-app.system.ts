import { assert, choice, expect, test, type Choice } from "@anomaly/tear/mbt";
import { makeHostForViewport } from "./support/host.ts";
import { createInitialState, resolveApi, toPart, type ApiState } from "./support/api.ts";

type WebAction =
  | { kind: "goto"; url: string }
  | { kind: "login"; email: string; password: string }
  | { kind: "logout" }
  | { kind: "record"; type: "expense" | "income"; amount: string; description: string }
  | { kind: "confirmReview" }
  | { kind: "serveSpending"; delta: string }
  | { kind: "resize"; label: string; width: number; height: number }
  | { kind: "settle" };

type Act = { web: WebAction };

type Target = { selector: string; text: string; width: number; height: number };
type Row = { label: string; text: string; amountText: string; amountClass: string; amountColor: string };

type Snapshot = {
  pathname: string;
  search: string;
  appFrame: boolean;
  landing: boolean;
  login: boolean;
  loginError: string | null;
  consoleErrors: string[];
  scrollWidth: number;
  clientWidth: number;
  transactionRows: number;
  rows: Row[];
  regions: { topbar: boolean; main: boolean; heading: string; topNav: boolean; mobileNav: boolean };
  targets: Target[];
  colors: { income: string; expense: string };
  compare: { direction: string; color: string } | null;
  reviewCards: number;
  reviewAnswers: number;
  reviewEmpty: boolean;
  dialogOpen: boolean;
  toast: string | null;
  landmarks: Record<string, boolean>;
};

const ICON_TARGETS = new Set([".mobile-review", ".theme-toggle"]);

type State = ApiState;

const OBSERVE = () => {
  const visible = (element: Element | null) => {
    if (!element) return false;
    const style = getComputedStyle(element);
    const rect = element.getBoundingClientRect();
    return style.display !== "none" && style.visibility !== "hidden" && rect.width > 0 && rect.height > 0;
  };
  const text = (selector: string) => (document.querySelector(selector)?.textContent ?? "").replace(/\s+/g, " ").trim();
  const tokenColor = (token: string) => {
    const probe = document.createElement("span");
    probe.style.color = `var(${token})`;
    document.body.appendChild(probe);
    const color = getComputedStyle(probe).color;
    probe.remove();
    return color;
  };
  const compareNode = document.querySelector(".home-compare");
  const colors = { income: tokenColor("--income"), expense: tokenColor("--expense") };
  const compare = compareNode
    ? {
        direction: ["down", "up", "same"].find((name) => compareNode.classList.contains(name)) ?? "",
        color: getComputedStyle(compareNode).color,
      }
    : null;
  const rows = Array.from(document.querySelectorAll(".transaction-row")).map((row) => {
    const amount = row.querySelector(".transaction-amount");
    return {
      label: row.getAttribute("aria-label") ?? "",
      text: (row.textContent ?? "").replace(/\s+/g, " ").trim(),
      amountText: (amount?.textContent ?? "").replace(/[\u00a0\u202f]/g, " ").replace(/\s+/g, " ").trim(),
      amountClass: amount?.className ?? "",
      amountColor: amount ? getComputedStyle(amount).color : "",
    };
  });
  const targets: Target[] = [];
  for (const selector of [".top-nav a", ".mobile-nav a", ".mobile-nav button", ".profile-button", ".top-cta", ".mobile-review", ".theme-toggle"]) {
    for (const element of document.querySelectorAll(selector)) {
      if (!visible(element)) continue;
      const rect = element.getBoundingClientRect();
      targets.push({ selector, text: (element.textContent ?? "").trim().slice(0, 16), width: Math.round(rect.width), height: Math.round(rect.height) });
    }
  }
  return {
    pathname: location.pathname,
    search: location.search,
    appFrame: Boolean(document.querySelector(".app-frame")),
    landing: Boolean(document.querySelector("#landing-title")),
    login: Boolean(document.querySelector("#login-email")),
    loginError: document.querySelector("#login-error")?.textContent?.trim() ?? null,
    consoleErrors: Array.isArray((window as any).__tearConsoleErrors) ? (window as any).__tearConsoleErrors : [],
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
    transactionRows: rows.length,
    rows,
    regions: {
      topbar: visible(document.querySelector(".app-topbar")),
      main: visible(document.querySelector("#main-content")),
      heading: text("#main-content h1"),
      topNav: visible(document.querySelector(".top-nav")),
      mobileNav: visible(document.querySelector(".mobile-nav")),
    },
    targets,
    colors,
    compare,
    reviewCards: document.querySelectorAll(".review-card").length,
    reviewAnswers: document.querySelectorAll(".review-ask .answer-row .answer:not(.more)").length,
    reviewEmpty: Boolean(document.querySelector("#inbox-panel .empty-state")),
    dialogOpen: Boolean(document.querySelector("dialog.quick-record[open]")),
    toast: document.querySelector(".quick-toast")?.textContent?.trim() ?? null,
    landmarks: Object.fromEntries(
      Object.entries({
        "/": ".home-page",
        "/transactions": "#transaction-filters",
        "/inbox": "#inbox-panel",
        "/wealth": "#laporan-panel",
        "/settings": "#settings-panel",
      }).map(([route, selector]) => [route, Boolean(document.querySelector(selector))]),
    ),
  };
};

async function clickAny(page: any, selectors: string[]) {
  for (const selector of selectors) {
    const locator = page.locator(selector).first();
    if (await locator.isVisible().catch(() => false)) {
      await locator.click({ timeout: 5000 });
      return true;
    }
  }
  return false;
}

const webHost = makeHostForViewport("desktop", {
  url: "/",
  act: async (page: any, action: WebAction, ctx: any) => {
    try {
      if (action.kind === "goto") {
        await page.goto(new URL(action.url, ctx.appUrl).href, { waitUntil: "domcontentloaded" });
        return { navigated: action.url };
      }
      if (action.kind === "login") {
        await page.fill("#login-email", action.email);
        await page.fill("#login-password", action.password);
        await page.click('button[type="submit"]');
        return { submitted: true };
      }
      if (action.kind === "logout") {
        await page.click(".profile-button");
        await page.waitForSelector(".profile-menu", { timeout: 5000 });
        await page.locator(".profile-menu button", { hasText: "Keluar" }).click({ timeout: 5000 });
        return { clicked: true };
      }
      if (action.kind === "record") {
        const opened = await clickAny(page, ['button[aria-label="Tambah transaksi"]', ".top-cta", ".mobile-add"]);
        if (!opened) return { error: "no record opener" };
        await page.waitForSelector("dialog.quick-record[open]", { timeout: 5000 });
        const dialog = page.locator("dialog.quick-record[open]");
        await dialog.locator(".segmented button").nth(action.type === "income" ? 1 : 0).click();
        await dialog.locator('input[name="amount"]').fill(action.amount);
        await dialog.locator('input[name="description"]').fill(action.description);
        await dialog.locator('button[type="submit"]').click();
        return { submitted: true };
      }
      if (action.kind === "confirmReview") {
        const answer = page.locator(".review-ask .answer-row .answer:not(.more)").first();
        await answer.click({ timeout: 5000 });
        return { clicked: true };
      }
      if (action.kind === "serveSpending") {
        await page.goto(new URL("/", ctx.appUrl).href, { waitUntil: "domcontentloaded" });
        return { navigated: "/" };
      }
      if (action.kind === "resize") {
        const cdp = await page.context().newCDPSession(page);
        try {
          await cdp.send("Emulation.setDeviceMetricsOverride", { width: action.width, height: action.height, deviceScaleFactor: 1, mobile: action.width <= 760 });
        } finally {
          await cdp.detach().catch(() => {});
        }
        return { resized: action.label };
      }
      if (action.kind === "settle") {
        await page.evaluate(() => document.readyState);
        return { settled: true };
      }
      return { unknown: true };
    } catch (error: any) {
      return { error: String(error?.message ?? error).slice(0, 300) };
    }
  },
  observe: (page: any) => page.evaluate(OBSERVE),
});

function grouped(digits: string) {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ".");
}

export default test<Act, State>({
  id: "web-app",
  hosts: { web: webHost },
  services: ["api"],
  links: { web: ["api"] },
  horizonMs: 0,
  maxSteps: 40,
  state: (): State => createInitialState(),
  choices(w): Choice<Act>[] {
    if (w.calls.length > 0) return [choice<Act>({ web: { kind: "settle" } }, 30)];
    const snap = w.snapshots.web as Snapshot;
    const state = w.state as State;
    const path = snap?.pathname ?? "/";
    const out: Choice<Act>[] = [];
    if (snap?.login) {
      out.push(choice<Act>({ web: { kind: "login", email: "rafi@example.test", password: "benar" } }, 8));
      out.push(choice<Act>({ web: { kind: "login", email: "rafi@example.test", password: "salah" } }, 2));
    }
    for (const route of ["/login", "/", "/transactions", "/inbox", "/wealth", "/settings"]) {
      if (route === path) continue;
      let weight = route === "/transactions" ? 4 : route === "/" ? 2 : 1;
      if (route === "/login" && state.signedIn) weight = 0;
      if (route === "/login" && !state.signedIn) weight = 5;
      if (weight > 0) out.push(choice<Act>({ web: { kind: "goto", url: route } }, weight));
    }
    if (snap?.appFrame) {
      out.push(choice<Act>({ web: { kind: "logout" } }, 3));
      if (path === "/transactions") {
        out.push(choice<Act>({ web: { kind: "record", type: "expense", amount: "12500", description: "Kopi susu" } }, 8));
        out.push(choice<Act>({ web: { kind: "record", type: "income", amount: "2500000", description: "Gaji sampingan" } }, 5));
      }
      if (path === "/inbox" && (snap.reviewAnswers ?? 0) > 0) {
        out.push(choice<Act>({ web: { kind: "confirmReview" } }, 20));
      }
      if (path === "/") {
        out.push(choice<Act>({ web: { kind: "serveSpending", delta: "-900000" } }, 5));
        out.push(choice<Act>({ web: { kind: "serveSpending", delta: "0" } }, 5));
        out.push(choice<Act>({ web: { kind: "serveSpending", delta: "900000" } }, 5));
      }
    }
    out.push(choice<Act>({ web: { kind: "resize", label: "mobile", width: 390, height: 844 } }, 1));
    out.push(choice<Act>({ web: { kind: "resize", label: "tablet", width: 1024, height: 768 } }, 1));
    out.push(choice<Act>({ web: { kind: "resize", label: "desktop", width: 1440, height: 1050 } }, 1));
    return out;
  },
  act(w, action) {
    if (action.web.kind === "settle") {
      const state = w.state as State;
      for (const call of w.calls) {
        w.services.api.reply(call.id, toPart(resolveApi(state, { path: call.path, method: call.method, body: call.body })) as never);
      }
    }
    if (action.web.kind === "logout") (w.state as State).logoutPending = true;
    if (action.web.kind === "goto" && action.web.url === "/login") (w.state as State).failedLogin = false;
    if (action.web.kind === "goto") (w.state as State).expectPath = action.web.url;
    if (action.web.kind === "login" || action.web.kind === "logout") (w.state as State).expectPath = null;
    if (action.web.kind === "serveSpending") {
      (w.state as State).pendingDelta = action.web.delta;
      (w.state as State).expectPath = "/";
    }
    if (action.web.kind === "record") {
      (w.state as State).lastRecord = {
        type: action.web.type === "income" ? "INCOME" : "EXPENSE",
        amount: action.web.amount,
        description: action.web.description,
      };
    }
    if (action.web.kind === "confirmReview") (w.state as State).confirmRequested = true;
    w.hosts.web.send(action.web);
  },
  reply(w, sent, value: any) {
    const action = sent.action as WebAction;
    if (action.kind === "goto") expect(value, "navigation-completed").toEqual({ navigated: action.url });
    if (action.kind === "serveSpending") expect(value, "beranda-opened").toEqual({ navigated: "/" });
    if (action.kind === "login") expect(value, "login-submitted").toEqual({ submitted: true });
    if (action.kind === "logout") expect(value, "logout-clicked").toEqual({ clicked: true });
    if (action.kind === "record") expect(value, "record-submitted").toEqual({ submitted: true });
    if (action.kind === "confirmReview") expect(value, "review-confirmed").toEqual({ clicked: true });
    if (action.kind === "resize") expect(value, "resized").toEqual({ resized: action.label });
    if (action.kind === "settle") expect(value, "settled").toEqual({ settled: true });
  },
  check(w) {
    const snap = w.snapshots.web as Snapshot;
    const state = w.state as State;
    if (!snap) return;

    const hydration = snap.consoleErrors.filter((line) => /hydrat|did not match|Minified React error #(418|423|425)/i.test(line));
    expect(hydration, "no-hydration-error").toEqual([]);
    assert(snap.scrollWidth <= snap.clientWidth, "no-horizontal-overflow", `scrollWidth ${snap.scrollWidth} > clientWidth ${snap.clientWidth} at ${snap.pathname}`);
    if (state.signedIn && state.expectPath && snap.appFrame && w.calls.length === 0) {
      expect(snap.pathname, "navigated").toEqual(state.expectPath);
      assert(snap.landmarks[state.expectPath] === true, "navigated", `${snap.pathname} did not render its own page`);
    }

    if (snap.appFrame) {
      assert(snap.regions.topbar && snap.regions.main && snap.regions.heading.length > 0, "shell-regions-visible", `${snap.pathname} is missing the topbar, main or heading`);
      assert(snap.regions.topNav || snap.regions.mobileNav, "shell-navigation-visible", `${snap.pathname} shows no primary navigation`);
      for (const target of snap.targets) {
        assert(target.height >= 44, "shell-targets-44", `${target.selector} "${target.text}" is ${target.height}px tall`);
        if (ICON_TARGETS.has(target.selector)) assert(target.width >= 44, "shell-targets-44", `${target.selector} icon target is ${target.width}px wide`);
      }
      if (snap.compare) {
        const delta = BigInt(state.expenseDelta || "0");
        if (delta < 0n) {
          expect(snap.compare.direction, "lower-spending-is-down").toEqual("down");
          expect(snap.compare.color, "lower-spending-is-income").toEqual(snap.colors.income);
        } else if (delta > 0n) {
          expect(snap.compare.direction, "higher-spending-is-up").toEqual("up");
          expect(snap.compare.color, "higher-spending-is-expense").toEqual(snap.colors.expense);
        } else {
          expect(snap.compare.direction, "unchanged-spending-is-same").toEqual("same");
        }
      }
      if (state.lastRecord && snap.pathname === "/transactions" && w.calls.length === 0) {
        const record = state.lastRecord;
        const row = snap.rows.find((item) => item.label.includes(record.description));
        assert(Boolean(row), "recorded-entry-visible", `${record.description} is not in the ledger`);
        if (row) {
          const sign = record.type === "INCOME" ? "+" : "−";
          const expectedColor = record.type === "INCOME" ? snap.colors.income : snap.colors.expense;
          expect(row.amountClass.includes(record.type === "INCOME" ? "positive" : "negative"), "recorded-entry-direction").toEqual(true);
          assert(row.amountText.includes(`${sign} Rp ${grouped(record.amount)}`), "recorded-entry-amount", `row shows "${row.amountText}"`);
          expect(row.amountColor, "recorded-entry-colour").toEqual(expectedColor);
        }
      }
      if (state.confirmRequested && snap.pathname === "/inbox" && w.calls.length === 0) {
        expect(snap.reviewCards, "review-cleared").toEqual(0);
        expect(snap.reviewEmpty, "review-empty-state").toEqual(true);
      }
    }
    if (state.signedIn === false && !state.logoutPending) {
      assert(!snap.appFrame, "signed-out-hides-app", `${snap.pathname} shows the app shell while signed out`);
    }

    if ((snap.landing || snap.login) && state.signedIn === false) {
      expect(snap.appFrame, "public-screen-hides-app").toEqual(false);
      expect(snap.transactionRows, "public-screen-hides-data").toEqual(0);
    }
    if (state.failedLogin && snap.login && w.calls.length === 0) {
      expect(snap.loginError, "login-error-named").toEqual("Email atau kata sandi tidak cocok.");
    }
  },
});
