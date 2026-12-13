import { assert, choice, expect, reply, test, type Choice } from "@anomaly/tear/mbt";
import { makeHostForViewport } from "./support/host.ts";
import { createFakeApiResolver, resolveToPart } from "./support/fakeApi.ts";
import { distinctCalls } from "./support/fakeApi.ts";

type WebSnapshot = {
  pathname: string;
  search: string;
  hash: string;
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
  decorativeIcons: boolean;
  controls: (string | null)[];
  inviteReady: boolean;
  inviteError: string | null;
  inviteDivider: string | null;
  pwMinLengths: Array<string | null>;
  pwFirst: string;
  pwSecond: string;
};

type WebAction =
  | { kind: "goto"; url: string }
  | { kind: "login"; email: string; password: string }
  | { kind: "googleInvite" }
  | { kind: "inviteFill"; first: string; second: string }
  | { kind: "inviteEditFirst"; value: string }
  | { kind: "inviteSubmit" };

type Act =
  | { web: WebAction }
  | { api: { call: string; part: ReturnType<typeof reply.json> | { kind: "cut" } } }
  | { env: { kind: "advance"; by: { ms: number } } };

type State = {
  apiCalls: Array<{ method: string; path: string; body: unknown }>;
  sentLogin: boolean;
  loginCut: boolean;
  inviteVisited: boolean;
  googleClicked: boolean;
  googleMissingToken: boolean;
  filledMismatch: boolean;
  filledMatching: boolean;
  inviteSubmitted: boolean;
  submittedMismatch: boolean;
  inviteCut: boolean;
  editedAfterCut: boolean;
  googleClickedStep: number;
  googleReplied: boolean;
  googleRepliedStep: number;
  inviteSubmittedStep: number;
  inviteCutStep: number;
  editedAfterCutStep: number;
  loginReplied: boolean;
  pwFirstTracked: string;
  pwSecondTracked: string;
};

const CUT_MESSAGE = "Koneksi terputus. Periksa jaringan lalu coba lagi.";
const INVALID_MESSAGE = "Tautan atau kata sandi tidak valid.";
const GOOGLE_START_PATH = "/api/v1/auth/google/start";

const resolveApi = createFakeApiResolver({
  signedOut: true,
  resolve: (req) => {
    if (req.pathname === "/api/v1/auth/login" && req.method === "POST") return { status: 401, json: { error: "invalid" } };
    if (req.pathname === "/api/v1/auth/google/invite" && req.method === "POST") return { status: 200, json: {} };
    return undefined;
  },
});

function partFor(call: { path: string; method: string; body: unknown }) {
  return resolveToPart(resolveApi(call)) as ReturnType<typeof reply.json>;
}

function pathOf(call: { path: string }) {
  return call.path.split("?")[0] ?? call.path;
}

async function clickOnce(locator: any) {
  if (!(await locator.count().catch(() => 0))) return { clicked: false };
  try {
    await locator.click({ timeout: 2000 });
    return { clicked: true };
  } catch {
    return { clicked: false };
  }
}

const webHost = makeHostForViewport("desktop", {
  url: "/login",
  act: async (page: any, a: WebAction, ctx: any) => {
    if (a.kind === "goto") {
      await page.goto(new URL(a.url, ctx.appUrl).href, { waitUntil: "load" });
      return { navigated: a.url };
    }
    if (a.kind === "login") {
      await page.fill("#login-email", a.email);
      await page.fill("#login-password", a.password);
      await page.click('button[type="submit"]');
      return { submitted: true };
    }
    if (a.kind === "googleInvite") {
      const btn = page.locator("button", { hasText: "Aktifkan dengan Google" });
      return clickOnce(btn);
    }
    if (a.kind === "inviteFill") {
      const fields = page.locator('input[type="password"]');
      await fields.nth(0).fill(a.first);
      await fields.nth(1).fill(a.second);
      return { submitted: true };
    }
    if (a.kind === "inviteEditFirst") {
      await page.locator('input[type="password"]').nth(0).fill(a.value);
      return { submitted: true };
    }
    if (a.kind === "inviteSubmit") {
      const btn = page.locator("form button").last();
      return clickOnce(btn);
    }
    return { submitted: true };
  },
  observe: (page: any) =>
    page.evaluate(() => {
      const text = (sel: string) => {
        const el = document.querySelector(sel);
        return el ? (el.textContent ?? "").trim() : null;
      };
      const attr = (sel: string, name: string) => document.querySelector(sel)?.getAttribute(name) ?? null;
      const google = document.querySelector('a[href="/api/v1/auth/google/start"]');
      const icons = Array.from(document.querySelectorAll(".login-shell svg"));
      const pwFields = Array.from(document.querySelectorAll('input[type="password"]'));
      const inviteErrorEl = document.querySelector(".notice.error");
      return {
        pathname: location.pathname,
        search: location.search,
        hash: location.hash,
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
        decorativeIcons: icons.length > 0 && icons.every(node => !!node.closest('[aria-hidden="true"]')),
        controls: [text(".login-back"), text('label[for="login-email"]'), text('label[for="login-password"]')],
        inviteReady: Boolean(document.querySelector("h1")?.textContent?.includes("Aktifkan akun")),
        inviteError: inviteErrorEl ? (inviteErrorEl.textContent ?? "").trim() : null,
        inviteDivider: text(".login-divider span"),
        pwMinLengths: pwFields.map((field) => field.getAttribute("minlength")),
        pwFirst: (pwFields[0] as HTMLInputElement | undefined)?.value ?? "",
        pwSecond: (pwFields[1] as HTMLInputElement | undefined)?.value ?? "",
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
  maxSteps: 40,
  state: (): State => ({
    apiCalls: [],
    sentLogin: false,
    loginCut: false,
    inviteVisited: false,
    googleClicked: false,
    googleMissingToken: false,
    filledMismatch: false,
    filledMatching: false,
    inviteSubmitted: false,
    submittedMismatch: false,
    inviteCut: false,
    editedAfterCut: false,
    googleClickedStep: -1,
    googleReplied: false,
    googleRepliedStep: -1,
    inviteSubmittedStep: -1,
    inviteCutStep: -1,
    editedAfterCutStep: -1,
    loginReplied: false,
    pwFirstTracked: "",
    pwSecondTracked: "",
  }),
  choices(w): Choice<Act>[] {
    const snap = w.snapshots["web"] as WebSnapshot;
    const out: Choice<Act>[] = [];
    for (const call of w.calls) {
      const path = pathOf(call);
      if (path === "/api/v1/auth/dashboard-invites/accept") {
        out.push(choice({ api: { call: call.id, part: reply.cut() } } as Act, 5));
        continue;
      }
      out.push(choice({ api: { call: call.id, part: partFor(call) } } as Act, 5));
      if (path === "/api/v1/auth/login") {
        out.push(choice({ api: { call: call.id, part: reply.cut() } } as Act, 1));
      }
    }
    if (snap.loginReady && !w.state.sentLogin) {
      out.push(choice({ web: { kind: "login", email: "rafi@example.test", password: "salah" } } as Act, 3));
      out.push(choice({ web: { kind: "goto", url: "/login?error=google_email_mismatch" } } as Act, 1));
      out.push(choice({ web: { kind: "goto", url: "/login?error=something_new" } } as Act, 1));
    }
    if (!w.state.inviteVisited && (snap.loginReady || snap.inviteReady)) {
      const inviteWeight = w.state.sentLogin ? 12 : 2;
      out.push(choice({ web: { kind: "goto", url: "/invite#token-abc" } } as Act, inviteWeight));
      out.push(choice({ web: { kind: "goto", url: "/invite" } } as Act, 1));
    }
    if (snap.inviteReady && w.state.inviteCut && !w.state.editedAfterCut) {
      if (w.step < w.state.inviteCutStep + 2 || snap.inviteError !== CUT_MESSAGE) {
        out.push(choice({ env: { kind: "advance", by: { ms: 1 } } } as Act, 20));
        return out;
      }
      out.push(choice({ web: { kind: "inviteEditFirst", value: "kata-sandi-panjang-2" } } as Act, 20));
      return out;
    }
    if (snap.inviteReady && w.state.googleMissingToken && w.state.googleClicked && w.step <= w.state.googleClickedStep + 1) {
      out.push(choice({ env: { kind: "advance", by: { ms: 1 } } } as Act, 20));
      return out;
    }
    if (snap.inviteReady && w.state.googleClicked && !w.state.googleMissingToken) {
      if (!w.state.googleReplied) return out;
      if (snap.pathname !== GOOGLE_START_PATH && w.step < w.state.googleRepliedStep + 3) {
        out.push(choice({ env: { kind: "advance", by: { ms: 1 } } } as Act, 20));
        return out;
      }
    }
    if (snap.inviteReady && w.state.inviteSubmitted && w.state.submittedMismatch) {
      if (w.step < w.state.inviteSubmittedStep + 2 || snap.inviteError !== INVALID_MESSAGE) {
        out.push(choice({ env: { kind: "advance", by: { ms: 1 } } } as Act, 20));
        return out;
      }
    }
    if (snap.inviteReady && w.state.editedAfterCut && w.state.inviteCut && w.step < w.state.editedAfterCutStep + 2) {
      out.push(choice({ env: { kind: "advance", by: { ms: 1 } } } as Act, 20));
      return out;
    }
    if (snap.inviteReady) {
      const mismatchPending = w.state.inviteSubmitted && w.state.submittedMismatch && w.step <= w.state.inviteSubmittedStep + 2;
      const acceptPending = w.calls.some((call: any) => pathOf(call) === "/api/v1/auth/dashboard-invites/accept");
      if (!w.state.googleClicked && !w.state.inviteCut && !mismatchPending && !acceptPending) {
        out.push(choice({ web: { kind: "googleInvite" } } as Act, 2));
      }
      if (!w.state.filledMismatch && !w.state.inviteCut && !mismatchPending) {
        out.push(choice({ web: { kind: "inviteFill", first: "kata-sandi-panjang-1", second: "kata-sandi-lain-123" } } as Act, 2));
      }
      if (!w.state.filledMatching && !w.state.inviteCut && !mismatchPending) {
        out.push(choice({ web: { kind: "inviteFill", first: "kata-sandi-panjang-1", second: "kata-sandi-panjang-1" } } as Act, 2));
      }
      if (w.state.pwFirstTracked && w.state.pwSecondTracked && !w.state.inviteCut && !mismatchPending && !acceptPending) {
        out.push(choice({ web: { kind: "inviteSubmit" } } as Act, 2));
      }
    }
    return out;
  },
  act(w, action) {
    allCalls(w).forEach((call) => {
      const path = pathOf(call);
      if (!w.state.apiCalls.some((c) => c.method === call.method && c.path === path && JSON.stringify(c.body) === JSON.stringify(call.body))) {
        w.state.apiCalls.push({ method: call.method, path, body: call.body });
      }
    });
    if ("web" in action) {
      const a = action.web;
      const snap = w.snapshots["web"] as WebSnapshot;
      if (a.kind === "goto") {
        w.state.inviteVisited = a.url.startsWith("/invite");
        w.state.googleClicked = false;
        w.state.googleMissingToken = false;
        w.state.googleReplied = false;
        w.state.googleRepliedStep = -1;
        w.state.filledMismatch = false;
        w.state.filledMatching = false;
        w.state.inviteSubmitted = false;
        w.state.submittedMismatch = false;
        w.state.inviteCut = false;
        w.state.editedAfterCut = false;
        w.state.googleClickedStep = -1;
        w.state.inviteSubmittedStep = -1;
        w.state.inviteCutStep = -1;
        w.state.editedAfterCutStep = -1;
        w.state.loginReplied = false;
        w.state.pwFirstTracked = "";
        w.state.pwSecondTracked = "";
      }
      if (a.kind === "login") w.state.sentLogin = true;
      if (a.kind === "googleInvite") {
        w.state.googleClicked = true;
        w.state.googleClickedStep = w.step;
        w.state.googleReplied = false;
        w.state.googleMissingToken = !snap.hash;
      }
      if (a.kind === "inviteFill") {
        w.state.filledMismatch = a.first !== a.second;
        w.state.filledMatching = a.first === a.second;
        w.state.pwFirstTracked = a.first;
        w.state.pwSecondTracked = a.second;
        w.state.inviteSubmitted = false;
      }
      if (a.kind === "inviteSubmit") {
        w.state.inviteSubmitted = true;
        w.state.inviteSubmittedStep = w.step;
        w.state.submittedMismatch = w.state.pwFirstTracked !== w.state.pwSecondTracked;
      }
      if (a.kind === "inviteEditFirst") { w.state.editedAfterCut = true; w.state.editedAfterCutStep = w.step; w.state.pwFirstTracked = a.value; }
      w.hosts.web.send(a);
    } else if ("api" in action) {
      const call = w.calls.find((c) => c.id === action.api.call);
      if (call) {
        const path = pathOf(call);
        if (path === "/api/v1/auth/login") {
          if (action.api.part.kind === "cut") w.state.loginCut = true;
          else w.state.loginReplied = true;
        }
        if (path === "/api/v1/auth/google/invite" && action.api.part.kind !== "cut") {
          w.state.googleReplied = true;
          w.state.googleRepliedStep = w.step;
        }
        if (path === "/api/v1/auth/dashboard-invites/accept" && action.api.part.kind === "cut") { w.state.inviteCut = true; w.state.inviteCutStep = w.step; }
      }
      w.services.api.reply(action.api.call, action.api.part as never);
    } else if ("env" in action) {
      w.env.advance(action.env.by.ms);
    }
  },
  reply(w, sent, value) {
    const action = sent.action as WebAction;
    if (action.kind === "goto") expect(value, "navigated").toEqual({ navigated: action.url });
    else if (action.kind === "googleInvite" || action.kind === "inviteSubmit") expect(value, "clicked").toEqual({ clicked: true });
    else expect(value, "submitted").toEqual({ submitted: true });
  },
  check(w) {
    const snap = w.snapshots["web"] as WebSnapshot;
    checkLogin(w, snap);
    checkInvite(w, snap);
  },
});

function allCalls(w: any) {
  return distinctCalls(w.calls.filter((c: any) => c.service === "api"));
}

function pendingPath(w: any, path: string) {
  return w.calls.some((c: any) => pathOf(c) === path);
}

function checkLogin(w: any, snap: WebSnapshot) {
  if (w.state.loginReplied) expect(snap.pathname, "login-stays").toEqual("/login");
  if (snap.pathname !== "/login") return;
  if (snap.loading && !snap.loginReady) return;
  if (!snap.loginReady) {
    assert(false, "login-rendered", "login form did not render");
    return;
  }
  expect(snap.heading, "heading").toEqual("Masuk ke Richmod.");
  expect(snap.googleHref, "google-href").toEqual("/api/v1/auth/google/start");
  expect(snap.divider, "divider").toEqual("atau dengan email");
  expect(snap.emailHint, "email-hint").toEqual("next");
  expect(snap.passwordHint, "password-hint").toEqual("go");
  const loginPending = pendingPath(w, "/api/v1/auth/login");
  if (!loginPending) expect(snap.submit, "submit-label").toEqual("Masuk ke Richmod");
  expect(snap.pathname, "pathname").toEqual("/login");
  expect(snap.decorativeIcons, "decorative-icons-hidden").toEqual(true);
  expect(snap.controls, "accessible-login-controls").toEqual(["Kembali ke beranda", "Email", "Kata sandi"]);
  if (snap.search.includes("error=google_email_mismatch")) {
    expect(snap.googleError, "google-error-mismatch").toEqual("Email Google tidak cocok dengan email pada undangan. Gunakan akun Google yang sesuai.");
  } else if (snap.search.includes("error=")) {
    expect(snap.googleError, "google-error-unknown").toEqual("Tidak dapat masuk saat ini. Coba lagi.");
  } else {
    expect(snap.googleError, "google-error-absent").toEqual(null);
  }
  const loginCalls = w.state.apiCalls.filter((c: any) => c.path === "/api/v1/auth/login");
  if (loginCalls.length > 0 && !loginPending) {
    expect(snap.loginError, "login-error").toEqual(w.state.loginCut ? "Koneksi terputus. Coba lagi." : "Email atau kata sandi tidak cocok.");
    expect(loginCalls[0]?.body, "login-body").toMatch({ email: "rafi@example.test", password: "salah" });
  }
}

function checkInvite(w: any, snap: WebSnapshot) {
  if (w.state.googleClicked && !w.state.googleMissingToken && w.state.googleReplied && w.step >= w.state.googleRepliedStep + 2) {
    expect(snap.pathname, "google-invite-navigated").toEqual(GOOGLE_START_PATH);
  }
  if (snap.pathname === GOOGLE_START_PATH) {
    const inviteCalls = w.state.apiCalls.filter((c: any) => c.path === "/api/v1/auth/google/invite" && c.method === "POST");
    expect(inviteCalls.length > 0, "google-invite-called").toEqual(true);
    expect(inviteCalls[0]?.body, "google-invite-body").toMatch({ token: "token-abc" });
    expect(snap.hash, "google-invite-hash-cleared").toEqual("");
    return;
  }
  if (snap.pathname !== "/invite" || !snap.inviteReady) return;
  expect(snap.heading, "invite-heading").toEqual("Aktifkan akun");
  expect(snap.inviteDivider, "invite-divider").toEqual("atau buat kata sandi");
  snap.pwMinLengths.forEach((len, index) => {
    expect(len, `invite-minlength-${index}`).toEqual("12");
  });
  const googlePending = pendingPath(w, "/api/v1/auth/google/invite");
  const acceptPending = pendingPath(w, "/api/v1/auth/dashboard-invites/accept");
  if (w.state.googleMissingToken && w.step > w.state.googleClickedStep && !googlePending && w.state.googleClicked && !w.state.filledMismatch && !w.state.filledMatching && !w.state.inviteSubmitted && !w.state.inviteCut && !w.state.editedAfterCut) {
    expect(snap.inviteError, "invite-missing-token-error").toEqual(INVALID_MESSAGE);
    expect(w.state.apiCalls.filter((c: any) => c.path === "/api/v1/auth/google/invite").length, "invite-missing-token-no-call").toEqual(0);
  }
  if (w.state.inviteSubmitted && w.state.submittedMismatch && w.step >= w.state.inviteSubmittedStep + 2 && !acceptPending && !googlePending && snap.hash) {
    expect(snap.inviteError, "invite-mismatch-error").toEqual(INVALID_MESSAGE);
    expect(w.state.apiCalls.filter((c: any) => c.path === "/api/v1/auth/dashboard-invites/accept").length, "invite-mismatch-no-call").toEqual(0);
  }
  if (w.state.inviteCut && !w.state.editedAfterCut && w.step >= w.state.inviteCutStep + 2 && !acceptPending) {
    expect(snap.inviteError, "invite-cut-error").toEqual(CUT_MESSAGE);
  }
  if (w.state.editedAfterCut && w.state.inviteCut && w.step >= w.state.editedAfterCutStep + 2 && !acceptPending) {
    expect(snap.inviteError, "invite-cut-cleared").toEqual(null);
  }
}
