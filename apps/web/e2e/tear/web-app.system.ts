import { assert, choice, expect, generated, g, test, type Choice } from "@anomaly/tear/mbt";
import { makeHostForViewport } from "./support/host.ts";
import { apiRouteExists, createInitialState, PUBLIC_FIXTURE_TEXT, resolveApi, servedLedger, servedReviews, toPart, type ApiState, type SessionKind } from "./support/api.ts";

type WebAction =
  | { kind: "goto"; url: string }
  | { kind: "login"; email: string; password: string; session: SessionKind }
  | { kind: "logout" }
  | { kind: "record"; type: "expense" | "income"; amount: string; description: string }
  | { kind: "confirmReview"; index: number; answer: number; currentCategory?: string; replacement: string }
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
  compare: { direction: string; color: string; glyph: string } | null;
  reviewCards: number;
  reviewMerchants: string[];
  reviewAnswers: number;
  reviewBadge: boolean;
  reviewEmpty: boolean;
  noHousehold: boolean;
  dialogOpen: boolean;
  toast: string | null;
  publicText: string;
  landmarks: Record<string, boolean>;
};

const ICON_TARGETS = new Set([".mobile-review", ".theme-toggle"]);
const RECORD_AMOUNTS = ["1", "999", "1000", "12500", "2500000", "9007199254740993"];
const SESSION_KINDS: SessionKind[] = ["owner", "member", "no-household", "admin", "5xx-once"];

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
        glyph: (compareNode.textContent ?? "").trim().charAt(0),
      }
    : null;
  const publicScreen = Boolean(document.querySelector("#landing-title") || document.querySelector("#login-email"));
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
  for (const selector of [".top-nav a", ".mobile-nav a", ".mobile-nav button", ".profile-button", ".top-cta", ".mobile-review", ".theme-toggle", ".review-ask .answer-row .answer:not(.more)"]) {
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
    reviewMerchants: Array.from(document.querySelectorAll(".review-card h2")).map((node) => (node.textContent ?? "").replace(/\s+/g, " ").trim()),
    reviewAnswers: document.querySelectorAll(".review-ask .answer-row .answer:not(.more)").length,
    reviewBadge: Boolean(document.querySelector(".mobile-review .nav-badge")),
    reviewEmpty: Boolean(document.querySelector("#inbox-panel .empty-state")),
    noHousehold: Boolean(document.querySelector(".no-household-shell")),
    dialogOpen: Boolean(document.querySelector("dialog.quick-record[open]")),
    toast: document.querySelector(".quick-toast")?.textContent?.trim() ?? null,
    publicText: publicScreen ? document.body.innerText.replace(/[\u00a0\u202f]/g, " ").replace(/\s+/g, " ").slice(0, 3000) : "",
    landmarks: Object.fromEntries(
      Object.entries({
        "/": ".home-page",
        "/transactions": "#transaction-filters",
        "/inbox": "#inbox-panel",
        "/wealth": ".wealth-page",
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
        const profile = page.locator(".profile-button").first();
        try {
          await profile.click({ timeout: 5000 });
          await page.waitForSelector(".profile-menu", { timeout: 5000 });
          const adminLink = Boolean(await page.locator(".admin-link").count());
          await page.locator(".profile-menu button", { hasText: "Keluar" }).click({ timeout: 5000 });
          return { clicked: true, adminLink };
        } catch {
          await page.locator(".no-household-shell button", { hasText: "Keluar" }).click({ timeout: 5000 });
          return { clicked: true, adminLink: false };
        }
      }
      if (action.kind === "record") {
        const opened = await clickAny(page, ['button[aria-label="Tambah transaksi"]', ".top-cta", ".mobile-add"]);
        if (!opened) return { error: "no record opener" };
        await page.waitForSelector("dialog.quick-record[open]", { timeout: 5000 });
        const dialog = page.locator("dialog.quick-record[open]");
        await dialog.locator(".segmented button").nth(action.type === "income" ? 1 : 0).click();
        await dialog.locator('input[name="amount"]').fill(action.amount);
        await dialog.locator('input[name="description"]').fill(action.description);
        const targets = await dialog.evaluate((node: Element) => {
          const measured: { tag: string; text: string; width: number; height: number; fontSize: number }[] = [];
          for (const element of node.querySelectorAll("button, input")) {
            const style = getComputedStyle(element);
            const rect = element.getBoundingClientRect();
            if (style.display === "none" || style.visibility === "hidden" || rect.width === 0 || rect.height === 0) continue;
            measured.push({ tag: element.tagName, text: ((element.textContent ?? "") + (element.getAttribute("aria-label") ?? "")).trim().slice(0, 16), width: Math.round(rect.width), height: Math.round(rect.height), fontSize: parseFloat(getComputedStyle(element).fontSize) || 0 });
          }
          return measured;
        });
        const viewportWidth = await page.evaluate(() => window.innerWidth);
        await dialog.locator('button[type="submit"]').click();
        return { submitted: true, targets, viewportWidth };
      }
      if (action.kind === "confirmReview") {
        const card = page.locator(".review-card").nth(action.index);
        const merchant = ((await card.locator("h2").first().textContent()) ?? "").trim();
        if (action.currentCategory) {
          await card.getByRole("button", { name: "Ubah detail" }).click();
          const category = card.getByRole("combobox", { name: "Kategori" });
          if (await category.inputValue({ timeout: 1500 }) !== action.currentCategory) return { clicked: false, error: "Wrong initial category" };
          await category.selectOption(action.replacement);
          await card.getByRole("button", { name: "Simpan", exact: true }).click();
        } else await card.locator(".review-ask .answer-row .answer:not(.more)").nth(action.answer).click({ timeout: 5000 });
        return { clicked: true, merchant };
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

function drain(w: any) {
  const state = w.state as State;
  const observedPath = (w.snapshots?.web as Snapshot | undefined)?.pathname;
  for (const call of w.calls) {
    const pathname = call.path.split("?")[0];
    assert(apiRouteExists(call.method, call.path), "api-route-exists", `${call.method} ${call.path} is not registered in the API`);
    if (!state.signedIn && observedPath !== "/settings") {
      assert(pathname.startsWith("/api/v1/auth/") || pathname === "/api/v1/telemetry/events", "signed-out-no-household-requests", `${call.method} ${pathname} reached while signed out on ${observedPath}`);
    }
    if (state.signedIn && state.sessionKind === "no-household" && state.path === "/") {
      assert(pathname.startsWith("/api/v1/auth/") || pathname === "/api/v1/telemetry/events", "no-household-no-scoped-requests", `${call.method} ${pathname} reached while the account has no household`);
    }
    if (pathname === "/api/v1/transactions" && call.method === "POST") state.recordPosts += 1;
    if (/^\/api\/v1\/reviews\/[^/]+\/confirm$/.test(pathname) && call.method === "POST") {
      const merchant = state.pendingConfirm?.merchant;
      const review = servedReviews(state).find((item) => item.merchantName === merchant);
      state.confirmPosts.push({
        postedId: pathname.split("/").at(-2) ?? "",
        categoryId: String((call.body as any)?.categoryId ?? ""),
        servedId: review?.id ?? null,
        expectedCategory: state.pendingConfirm?.categoryId ?? null,
        merchant: merchant ?? "",
      });
      state.pendingConfirm = null;
    }
    const spec = resolveApi(state, { path: call.path, method: call.method, body: call.body });
    w.services.api.reply(call.id, toPart(spec) as never);
    if (call.path.startsWith("/api/v1/auth/login") && call.method === "POST") state.path = spec.status === 200 ? "/" : "/login";
    if (call.path.startsWith("/api/v1/auth/logout") && call.method === "POST") state.path = "/";
  }
}

export default test<Act, State>({
  id: "web-app",
  hosts: { web: webHost },
  services: ["api"],
  links: { web: ["api"] },
  horizonMs: 0,
  maxSteps: 90,
  state: (): State => createInitialState(),
  choices(w): Choice<Act>[] {
    const state = w.state as State;
    if (state.settleLeft > 0) return [choice<Act>({ web: { kind: "settle" } }, 1)];
    const out: Choice<Act>[] = [];
    if (state.path === "/login" && !state.signedIn) {
      const loginActs: Act[] = SESSION_KINDS.map((session) => ({ web: { kind: "login", email: "rafi@example.test", password: "benar", session } }));
      loginActs.push({ web: { kind: "login", email: "rafi@example.test", password: "salah", session: "owner" } });
      out.push(generated<Act>("login", g.element(loginActs), 10));
    }
    for (const route of ["/login", "/", "/transactions", "/inbox", "/wealth", "/settings"]) {
      if (route === state.path) continue;
      let weight = route === "/transactions" ? 4 : route === "/inbox" ? 3 : route === "/" ? 2 : 1;
      if (route === "/login" && state.signedIn) weight = 0;
      if (route === "/login" && !state.signedIn) weight = 5;
      if (weight > 0) out.push(choice<Act>({ web: { kind: "goto", url: route } }, weight));
    }
    if (state.signedIn) {
      if (!state.sessionErrorSeen) out.push(choice<Act>({ web: { kind: "logout" } }, 3));
      if (state.path === "/transactions" && state.sessionKind !== "no-household" && !state.sessionErrorSeen) {
        const recordNumber = state.recordCount + 1;
        const recordActs: Act[] = [];
        for (const type of ["expense", "income"] as const) {
          for (const amount of RECORD_AMOUNTS) {
            recordActs.push({ web: { kind: "record", type, amount, description: type === "income" ? `Gaji sampingan #${recordNumber}` : `Kopi susu #${recordNumber}` } });
          }
        }
        out.push(generated<Act>("record", g.element(recordActs), 13));
      }
      if (state.path === "/inbox" && !state.sessionErrorSeen) {
        const available = servedReviews(state);
        for (let index = 0; index < available.length; index += 1) {
          const review = available[index];
          for (let answer = 0; answer < review.suggestedCategories.length; answer += 1) {
            out.push(choice<Act>({ web: { kind: "confirmReview", index, answer, currentCategory: review.categoryId, replacement: review.suggestedCategories[answer].id } }, 8));
          }
        }
      }
      if (state.path === "/") {
        out.push(choice<Act>({ web: { kind: "serveSpending", delta: "-900000" } }, 5));
        out.push(choice<Act>({ web: { kind: "serveSpending", delta: "0" } }, 5));
        out.push(choice<Act>({ web: { kind: "serveSpending", delta: "900000" } }, 5));
      }
    }
    out.push(choice<Act>({ web: { kind: "resize", label: "mobile", width: 390, height: 844 } }, 1));
    out.push(choice<Act>({ web: { kind: "resize", label: "tablet", width: 1024, height: 768 } }, 1));
    out.push(choice<Act>({ web: { kind: "resize", label: "desktop", width: 1440, height: 1050 } }, 1));
    out.push(choice<Act>({ web: { kind: "settle" } }, 3));
    return out;
  },
  act(w, action) {
    drain(w);
    const state = w.state as State;
    const web = action.web;
    state.settleLeft = web.kind === "settle" ? Math.max(0, state.settleLeft - 1) : web.kind === "login" ? 5 : 3;
    if (web.kind === "goto") {
      if (web.url === "/login") state.failedLogin = false;
      state.expectPath = web.url;
      state.path = web.url;
    }
    if (web.kind === "login" || web.kind === "logout") state.expectPath = null;
    if (web.kind === "serveSpending") {
      state.pendingDelta = web.delta;
      state.expectPath = "/";
      state.path = "/";
    }
    if (web.kind === "login") {
      state.sessionKind = web.session;
      state.session5xxUsed = false;
      state.sessionErrorSeen = false;
    }
    if (web.kind === "record") {
      state.recordCount += 1;
      state.lastRecord = {
        type: web.type === "income" ? "INCOME" : "EXPENSE",
        amount: web.amount,
        description: web.description,
      };
    }
    w.hosts.web.send(web);
  },
  reply(w, sent, value: any) {
    const action = sent.action as WebAction;
    const state = w.state as State;
    if (action.kind === "goto") expect(value, "navigation-completed").toEqual({ navigated: action.url });
    if (action.kind === "serveSpending") expect(value, "beranda-opened").toEqual({ navigated: "/" });
    if (action.kind === "login") expect(value, "login-submitted").toEqual({ submitted: true });
    if (action.kind === "logout") {
      assert(value.clicked === true, "logout-clicked", String(value.error ?? "the menu did not open"));
      expect(Boolean(value.adminLink), "admin-link-only-for-admin").toEqual(state.sessionKind === "admin");
    }
    if (action.kind === "record") {
      assert(value.submitted === true, "record-submitted", String(value.error ?? "the dialog did not submit"));
      for (const target of value.targets ?? []) {
        assert(target.height >= 44, "record-targets-44", `${target.tag} "${target.text}" is ${target.height}px tall`);
        if (target.tag === "INPUT" && value.viewportWidth <= 760) assert(target.fontSize >= 16, "record-targets-44", `${target.text} input font is ${target.fontSize}px`);
      }
    }
    if (action.kind === "confirmReview") {
      assert(value.clicked === true, "review-confirmed", String(value.error ?? "the answer was not clicked"));
      state.pendingConfirm = { merchant: value.merchant, categoryId: action.replacement };
    }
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
    if (state.signedIn && state.expectPath && snap.appFrame && state.settleLeft === 0) {
      expect(snap.pathname, "navigated").toEqual(state.expectPath);
      assert(snap.landmarks[state.expectPath] === true, "navigated", `${snap.pathname} did not render its own page`);
    }

    if ((snap.landing || snap.login) && state.signedIn === false) {
      expect(snap.appFrame, "public-screen-hides-app").toEqual(false);
      const leaks = PUBLIC_FIXTURE_TEXT.filter((word) => snap.publicText.includes(word));
      assert(leaks.length === 0, "public-screen-hides-data", `public screen shows ${leaks.join(", ")}`);
    }

    if (snap.appFrame) {
      assert(snap.regions.topbar && snap.regions.main && snap.regions.heading.length > 0, "shell-regions-visible", `${snap.pathname} is missing the topbar, main or heading`);
      assert(snap.regions.topNav || snap.regions.mobileNav, "shell-navigation-visible", `${snap.pathname} shows no primary navigation`);
      for (const target of snap.targets) {
        assert(target.height >= 44, "shell-targets-44", `${target.selector} "${target.text}" is ${target.height}px tall`);
        if (ICON_TARGETS.has(target.selector)) assert(target.width >= 44, "shell-targets-44", `${target.selector} icon target is ${target.width}px wide`);
      }
      if (snap.pathname === "/" && state.signedIn && state.settleLeft === 0 && snap.landmarks["/"]) {
        assert(snap.compare !== null, "spending-compare-shown", `home shows no comparison line at ${snap.pathname}`);
      }
      if (snap.compare && state.settleLeft === 0) {
        const delta = BigInt(state.expenseDelta || "0");
        if (delta < 0n) {
          expect(snap.compare.direction, "lower-spending-is-down").toEqual("down");
          expect(snap.compare.glyph, "lower-spending-is-down").toEqual("▼");
          expect(snap.compare.color, "lower-spending-is-income").toEqual(snap.colors.income);
        } else if (delta > 0n) {
          expect(snap.compare.direction, "higher-spending-is-up").toEqual("up");
          expect(snap.compare.glyph, "higher-spending-is-up").toEqual("▲");
          expect(snap.compare.color, "higher-spending-is-expense").toEqual(snap.colors.expense);
        } else {
          expect(snap.compare.direction, "unchanged-spending-is-same").toEqual("same");
          expect(snap.compare.glyph, "unchanged-spending-is-same").toEqual("•");
          assert(snap.compare.color !== snap.colors.income && snap.compare.color !== snap.colors.expense, "unchanged-spending-is-same", `unchanged spending is coloured ${snap.compare.color}`);
        }
      }
      if (state.settleLeft === 0) {
        expect(state.recordPosts, "posts-equal-records").toEqual(state.recordCount);
      }
      if (snap.pathname === "/transactions" && state.settleLeft === 0) {
        expect(snap.transactionRows, "ledger-rows-equal-served").toEqual(servedLedger(state).length);
      }
      if (state.lastRecord && snap.pathname === "/transactions" && state.settleLeft === 0) {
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
      if (snap.appFrame && state.signedIn && state.settleLeft === 0) {
        expect(snap.reviewBadge, "review-link-only-while-waiting").toEqual(servedReviews(state).length > 0);
      }
      if (snap.pathname === "/inbox" && state.signedIn && state.settleLeft === 0 && state.confirmPosts.length > 0) {
        const servedMerchants = servedReviews(state).map((review) => review.merchantName);
        for (const post of state.confirmPosts) {
          assert(post.servedId !== null && post.postedId === post.servedId, "review-target-bound", `confirmed ${post.postedId || "nothing"}; the ${post.merchant} card is ${post.servedId}`);
          expect(post.categoryId, "review-category-bound").toEqual(post.expectedCategory);
          assert(!snap.reviewMerchants.includes(post.merchant), "review-cleared", `${post.merchant} is still rendered after its confirm`);
        }
        expect(snap.reviewMerchants, "review-other-stays").toEqual(servedMerchants);
        expect(snap.reviewEmpty, "review-empty-state").toEqual(servedMerchants.length === 0);
      }
    }
    if (state.signedIn && state.sessionKind === "no-household" && state.settleLeft === 0) {
      assert(snap.noHousehold && !snap.appFrame, "no-household-waiting-screen", `${snap.pathname} shows ${snap.noHousehold ? "the app frame" : "no waiting screen"} for a household-less account`);
    }
    if (state.sessionErrorSeen && state.settleLeft === 0) {
      expect(snap.landing, "session-error-does-not-sign-out").toEqual(false);
    }
    if (state.signedIn === false && state.settleLeft === 0) {
      assert(!snap.appFrame, "signed-out-hides-app", `${snap.pathname} shows the app shell while signed out`);
    }
    if (state.failedLogin && snap.login && state.settleLeft === 0) {
      expect(snap.loginError, "login-error-named").toEqual("Email atau kata sandi tidak cocok.");
    }
  },
});
