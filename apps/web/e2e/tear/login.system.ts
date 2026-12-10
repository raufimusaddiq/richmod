import { browser } from "@anomaly/tear-browser";
import { assert, choice, expect, reply, test, type Choice } from "@anomaly/tear/mbt";

type WebSnapshot = {
  pathname: string;
  heading: string | null;
  googleHref: string | null;
  divider: string | null;
  emailHint: string | null;
  passwordHint: string | null;
  submit: string | null;
  googleError: string | null;
  loginError: string | null;
  loading: boolean;
  loginReady: boolean;
};

type WebAction =
  | { kind: "goto"; url: string }
  | { kind: "login"; email: string; password: string };

type Act =
  | { web: WebAction }
  | { api: { call: string; part: ReturnType<typeof reply.json> | { kind: "cut" } } }
  | { env: { kind: "advance"; by: { ms: number } } };

type State = {
  apiCalls: Array<{ method: string; path: string; body: unknown }>;
  sentLogin: boolean;
  loginCut: boolean;
};

const CONFIG = `
(() => {
  const base = (window.__tearApiBase || "").replace(/\\/$/, "");
  try {
    Object.defineProperty(navigator, "serviceWorker", {
      configurable: true,
      value: {
        register: () => Promise.reject(new Error("service workers blocked in tear")),
        getRegistration: () => Promise.resolve(undefined),
        ready: new Promise(() => {}),
        controller: null,
        addEventListener: () => {},
        removeEventListener: () => {},
      },
    });
  } catch {}
  const realFetch = window.fetch;
  window.fetch = (input, init) => {
    if (typeof input === "string" && input.startsWith("/api/v1/")) {
      return realFetch(base + input, init);
    }
    return realFetch(input, init);
  };
})()
`;

function statusFor(path: string) {
  if (path === "/api/v1/auth/me") return reply.json(401, {});
  if (path === "/api/v1/auth/login") return reply.json(401, { error: "invalid" });
  return reply.json(200, []);
}

const webHost = browser<void, WebAction, WebSnapshot>({
  dir: new URL("../../out/", import.meta.url),
  spa: true,
  viewport: { width: 1440, height: 900 },
  url: "/login",
  failOnPageError: false,
  initScript: (ctx) => {
    const apiBase = ctx.urls["api"] ?? "";
    return `window.__tearApiBase = ${JSON.stringify(apiBase)};\n${CONFIG}`;
  },
  act: async (page, a, ctx) => {
    if (a.kind === "goto") {
      await page.goto(new URL(a.url, ctx.appUrl).href, { waitUntil: "load" });
      return { navigated: a.url };
    }
    await page.fill("#login-email", a.email);
    await page.fill("#login-password", a.password);
    await page.click('button[type="submit"]');
    return { submitted: true };
  },
  observe: (page) =>
    page.evaluate(() => {
      const text = (sel: string) => {
        const el = document.querySelector(sel);
        return el ? (el.textContent ?? "").trim() : null;
      };
      const attr = (sel: string, name: string) => document.querySelector(sel)?.getAttribute(name) ?? null;
      const google = document.querySelector('a[href="/api/v1/auth/google/start"]');
      return {
        pathname: location.pathname,
        heading: text("h1"),
        googleHref: google?.getAttribute("href") ?? null,
        divider: text(".login-divider span"),
        emailHint: attr("#login-email", "enterkeyhint"),
        passwordHint: attr("#login-password", "enterkeyhint"),
        submit: text('button[type="submit"]'),
        googleError: text("#google-error"),
        loginError: document.querySelector("#login-error")?.textContent?.trim() ?? null,
        loading: Boolean(document.querySelector('[aria-busy="true"]')),
        loginReady: Boolean(document.querySelector("#login-email")),
      };
    }),
});

export default test<Act, State>({
  id: "web-login",
  hosts: { web: webHost },
  services: ["api"],
  links: { web: ["api"] },
  horizonMs: 0,
  bug: "login-wrong-error",
  maxSteps: 12,
  state: (): State => ({ apiCalls: [], sentLogin: false, loginCut: false }),
  choices(w): Choice<Act>[] {
    const snap = w.snapshots["web"] as WebSnapshot;
    const out: Choice<Act>[] = [];
    for (const call of w.calls) {
      const path = call.path.split("?")[0] ?? call.path;
      out.push(choice({ api: { call: call.id, part: statusFor(path) } } as Act, 5));
      if (path === "/api/v1/auth/login") {
        out.push(choice({ api: { call: call.id, part: reply.cut() } } as Act, 1));
      }
    }
    if (snap.loginReady && !w.state.sentLogin) {
      out.push(choice({ web: { kind: "login", email: "rafi@example.test", password: "salah" } } as Act, 3));
      out.push(choice({ web: { kind: "goto", url: "/login?error=google_email_mismatch" } } as Act, 1));
      out.push(choice({ web: { kind: "goto", url: "/login?error=something_new" } } as Act, 1));
    }
    return out;
  },
  act(w, action) {
    for (const call of w.calls.filter((c) => c.service === "api")) {
      const path = call.path.split("?")[0] ?? call.path;
      if (!w.state.apiCalls.some((c) => c.method === call.method && c.path === path && JSON.stringify(c.body) === JSON.stringify(call.body))) {
        w.state.apiCalls.push({ method: call.method, path, body: call.body });
      }
    }
    if ("web" in action) {
      if (action.web.kind === "login") w.state.sentLogin = true;
      w.hosts.web.send(action.web);
    } else if ("api" in action) {
      const call = w.calls.find((c) => c.id === action.api.call);
      if (call && (call.path.split("?")[0] ?? call.path) === "/api/v1/auth/login" && action.api.part.kind === "cut") {
        w.state.loginCut = true;
      }
      w.services.api.reply(action.api.call, action.api.part as never);
    } else if ("env" in action) {
      w.env.advance(action.env.by.ms);
    }
  },
  reply(w, sent, value) {
    const action = sent.action as WebAction;
    if (action.kind === "login") expect(value, "login-submitted").toEqual({ submitted: true });
    if (action.kind === "goto") expect(value, "navigated").toEqual({ navigated: action.url });
  },
  check(w) {
    const snap = w.snapshots["web"] as WebSnapshot;
    if (snap.loading) return;
    if (!snap.loginReady) {
      assert(false, "login-rendered", "login form did not render");
    }
    expect(snap.heading, "heading").toEqual("Masuk ke Richmod.");
    expect(snap.googleHref, "google-href").toEqual("/api/v1/auth/google/start");
    expect(snap.divider, "divider").toEqual("atau dengan email");
    expect(snap.emailHint, "email-hint").toEqual("next");
    expect(snap.passwordHint, "password-hint").toEqual("go");
    const loginPending = w.calls.some((c) => (c.path.split("?")[0] ?? c.path) === "/api/v1/auth/login");
    if (!loginPending) expect(snap.submit, "submit-label").toEqual("Masuk ke Richmod");
    expect(snap.pathname, "pathname").toEqual("/login");
    const loginCalls = w.state.apiCalls.filter((c) => c.path === "/api/v1/auth/login");
    if (loginCalls.length > 0 && !loginPending) {
      expect(snap.loginError, "login-error").toEqual(w.state.loginCut ? "Koneksi terputus. Coba lagi." : "Email atau kata sandi tidak cocok.");
      expect(loginCalls[0]?.body, "login-body").toMatch({ email: "rafi@example.test", password: "salah" });
    }
  },
});
