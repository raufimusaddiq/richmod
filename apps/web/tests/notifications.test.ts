import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { component } from "./support/component.mjs";
import { renderToStaticMarkup } from "react-dom/server";
import React from "react";

const settings = component("app/components/SettingsPanels.js");
const { notificationState, reconcileSubscription, loadPushView, NotificationsView, registerSubscription, disableNotifications } = settings;
const { applyBadge } = component("app/components/InboxCountProvider.js");
const render = props => renderToStaticMarkup(React.createElement(NotificationsView, props));

const baseGen = gen.record({
  supported: gen.bool(),
  ios: gen.bool(),
  installed: gen.bool(),
  permission: gen.constantFrom("default", "granted", "denied"),
  browserEndpoint: gen.bool(),
  serverState: gen.constantFrom("absent", "live", "retired", "unknown"),
  serverEnabled: gen.constantFrom("enabled", "disabled", "unknown"),
});

function notificationOracle(facts) {
  if (!facts.supported || (facts.ios && !facts.installed)) return "unsupported";
  if (facts.permission === "denied") return "denied";
  if (facts.browserEndpoint && facts.serverState === "live") return "subscribed";
  if (facts.serverEnabled === "disabled" && !facts.browserEndpoint) return "unsupported";
  if (facts.permission === "granted") return "granted";
  return "not-asked";
}

propTest("each of the five card states is detected from the three facts", property(baseGen, (facts) => {
  expect(notificationState(facts)).toBe(notificationOracle(facts));
  expect(["unsupported", "denied", "granted", "subscribed", "not-asked"].includes(notificationState(facts))).toBe(true);
})
  .example([{ supported: false, ios: false, installed: false, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "denied", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: true, serverState: "live", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "disabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: true, serverState: "live", serverEnabled: "disabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: false, serverState: "absent", serverEnabled: "unknown" }]));

propTest("each of the five card states is detected from the three facts pins", property(gen.constant(0), () => {
  const base = { supported: true, ios: false, installed: false, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" };
  expect(notificationState({ ...base, supported: false })).toBe("unsupported");
  expect(notificationState({ ...base, permission: "denied" })).toBe("denied");
  expect(notificationState({ ...base, permission: "granted" })).toBe("granted");
  expect(notificationState({ ...base, permission: "granted", browserEndpoint: true, serverState: "live" })).toBe("subscribed");
  expect(notificationState(base)).toBe("not-asked");
  expect(notificationState({ ...base, serverEnabled: "disabled" })).toBe("unsupported");
  expect(notificationState({ ...base, serverEnabled: "disabled", permission: "granted", browserEndpoint: true, serverState: "live" })).toBe("subscribed");
  expect(notificationState({ ...base, serverEnabled: "unknown", permission: "granted" })).toBe("granted");
}));

const endpointGen = gen.constantFrom("https://push.example/device", "https://push.example/other", null);
const serverRowsGen = gen.array(gen.record({ endpoint: gen.constantFrom("https://push.example/device", "https://push.example/other"), active: gen.bool() }), { maxLength: 3 });

propTest("a browser endpoint only counts as active when the server lists it live for this session", property(endpointGen, gen.oneOf(gen.constant(null), serverRowsGen), (endpoint, rows) => {
  const result = reconcileSubscription({ browserEndpoint: endpoint, serverSubscriptions: rows });
  const listed = Array.isArray(rows) ? rows.find(item => item.endpoint === endpoint) : undefined;
  if (!endpoint) expect(result).toEqual({ serverState: "absent", canDisable: false, issue: "" });
  else if (!Array.isArray(rows)) expect(result).toEqual({ serverState: "unknown", canDisable: true, issue: "unknown" });
  else if (!listed) expect(result).toEqual({ serverState: "absent", canDisable: true, issue: "unregistered" });
  else if (listed.active) expect(result).toEqual({ serverState: "live", canDisable: true, issue: "" });
  else expect(result).toEqual({ serverState: "retired", canDisable: true, issue: "retired" });
})
  .example(["https://push.example/device", [{ endpoint: "https://push.example/device", active: true }]])
  .example(["https://push.example/device", [{ endpoint: "https://push.example/device", active: false }]])
  .example(["https://push.example/device", [{ endpoint: "https://push.example/other", active: true }]])
  .example(["https://push.example/device", null])
  .example([null, [{ endpoint: "https://push.example/device", active: true }]]));

propTest("reconciliation asks for this endpoint instead of a truncated list", property(gen.constant(0), async () => {
  const endpoint = "https://push.example/device";
  const serviceWorker = { getRegistration: async () => ({ pushManager: { getSubscription: async () => ({ endpoint }) } }) };
  const seen = [];
  const request = async url => {
    seen.push(url);
    if (url === "/api/v1/push/public-key") return { ok: true, json: async () => ({ enabled: true, publicKey: "BEl6" }) };
    if (url === `/api/v1/push/subscriptions?endpoint=${encodeURIComponent(endpoint)}`) return { ok: true, json: async () => ({ subscriptions: [{ endpoint, active: true }] }) };
    return { ok: true, json: async () => ({ subscriptions: [] }) };
  };
  const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "granted", serviceWorker, request });
  expect(seen.includes(`/api/v1/push/subscriptions?endpoint=${encodeURIComponent(endpoint)}`)).toBe(true);
  expect(view.serverState).toBe("live");
  expect(view.issue).toBe("");
  expect(view.state).toBe("subscribed");
}));

const issueGen = gen.constantFrom("unregistered", "retired", "unknown");

propTest("an unregistered or retired endpoint is never painted active", property(issueGen, (issue) => {
  const state = notificationState({ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: true, serverState: issue === "unregistered" ? "absent" : issue === "retired" ? "retired" : "unknown", serverEnabled: "enabled" });
  expect(state).toBe("granted");
  const html = render({ state, issue, canDisable: true });
  expect(html).toMatch(/<button[^>]*>Coba lagi<\/button>/);
  expect(html).not.toMatch(/>Aktif</);
})
  .example(["unregistered"])
  .example(["retired"])
  .example(["unknown"]));

propTest("unregistered retired unknown issue copy pins", property(gen.constant(0), () => {
  expect(render({ state: "granted", issue: "unregistered" })).toMatch(/akun yang sedang masuk/);
  expect(render({ state: "granted", issue: "retired" })).toMatch(/Server menonaktifkan/);
  expect(render({ state: "granted", issue: "unknown" })).toMatch(/Server tidak dapat dihubungi/);
}));

const statusGen = gen.oneOf(gen.constant(503), gen.constant(401), gen.constant(409));
const preexistingGen = gen.bool();

function makeSubscription(counter) {
  return {
    endpoint: "https://push.example/device",
    toJSON: () => ({ endpoint: "https://push.example/device", keys: { p256dh: "p", auth: "a" } }),
    unsubscribe: async () => { counter.unsubscribed = true; },
  };
}

propTest("registration POST outcomes keep or discard the endpoint by class", property(statusGen, preexistingGen, async (status, preexisting) => {
  const counter = { unsubscribed: false };
  const subscription = makeSubscription(counter);
  const registration = { pushManager: { getSubscription: async () => preexisting ? subscription : null, subscribe: async () => subscription } };
  const serviceWorker = { getRegistration: async () => registration, register: async () => registration };
  const result = await registerSubscription(serviceWorker, "BEl6", async () => ({ ok: false, status }));
  const definitive = !preexisting && status >= 400 && status < 500;
  if (definitive) {
    expect(result.status).toBe("rejected");
    expect(counter.unsubscribed).toBe(true);
  } else {
    expect(result.status).toBe("unconfirmed");
    expect(counter.unsubscribed).toBe(false);
  }
})
  .example([503, true])
  .example([401, true])
  .example([409, false]));

propTest("a 5xx registration POST keeps the endpoint and lets the server list decide", property(gen.constant(0), async () => {
  const counter = { unsubscribed: false };
  const subscription = makeSubscription(counter);
  const registration = { pushManager: { getSubscription: async () => subscription } };
  const serviceWorker = { getRegistration: async () => registration, register: async () => registration };
  const result = await registerSubscription(serviceWorker, "BEl6", async () => ({ ok: false, status: 503 }));
  expect(result.status).toBe("unconfirmed");
  expect(counter.unsubscribed).toBe(false);
  const request = async url => url === "/api/v1/push/public-key"
    ? { ok: true, json: async () => ({ enabled: true, publicKey: "BEl6" }) }
    : { ok: true, json: async () => ({ subscriptions: [{ endpoint: subscription.endpoint, active: true }] }) };
  const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "granted", serviceWorker, request });
  expect(view.state).toBe("subscribed");
  expect(view.canDisable).toBe(true);
}));

propTest("a thrown registration POST keeps the endpoint and reports unconfirmed", property(gen.constant(0), async () => {
  const counter = { unsubscribed: false };
  const subscription = makeSubscription(counter);
  const registration = { pushManager: { getSubscription: async () => subscription } };
  const serviceWorker = { getRegistration: async () => registration, register: async () => registration };
  const result = await registerSubscription(serviceWorker, "BEl6", async () => { throw new TypeError("network down"); });
  expect(result.status).toBe("unconfirmed");
  expect(counter.unsubscribed).toBe(false);
}));

propTest("a confirmed registration posts this endpoint and keys without a household", property(gen.constant(0), async () => {
  const calls = [];
  const subscription = {
    endpoint: "https://push.example/device",
    toJSON: () => ({ endpoint: "https://push.example/device", keys: { p256dh: "p", auth: "a" } }),
    unsubscribe: async () => { throw new Error("must not unsubscribe"); },
  };
  const registration = { pushManager: { getSubscription: async () => subscription } };
  const serviceWorker = { getRegistration: async () => registration, register: async () => registration };
  const result = await registerSubscription(serviceWorker, "BEl6", async (url, options) => { calls.push({ url, options }); return { ok: true }; });
  expect(result.status).toBe("registered");
  expect(calls[0].url).toBe("/api/v1/push/subscriptions");
  expect(calls[0].options.method).toBe("POST");
  expect(JSON.parse(calls[0].options.body)).toEqual({ endpoint: "https://push.example/device", keys: { p256dh: "p", auth: "a" } });
}));

propTest("an endpoint owned by another account is replaced, not retried", property(gen.constant(0), async () => {
  const oldEndpoint = "https://push.example/old-device";
  const newEndpoint = "https://push.example/new-device";
  let unsubscribed = 0;
  let subscribed = 0;
  const oldSubscription = {
    endpoint: oldEndpoint,
    toJSON: () => ({ endpoint: oldEndpoint, keys: { p256dh: "old", auth: "old" } }),
    unsubscribe: async () => { unsubscribed += 1; },
  };
  const newSubscription = {
    endpoint: newEndpoint,
    toJSON: () => ({ endpoint: newEndpoint, keys: { p256dh: "new", auth: "new" } }),
  };
  const registration = {
    pushManager: {
      getSubscription: async () => oldSubscription,
      subscribe: async () => { subscribed += 1; return newSubscription; },
    },
  };
  const serviceWorker = { getRegistration: async () => registration, register: async () => registration };
  const calls = [];
  const request = async (url, options) => {
    calls.push({ url, options });
    if (calls.length === 1) return { ok: false, status: 409, json: async () => ({ code: "ENDPOINT_OWNED_BY_ANOTHER_USER" }) };
    return { ok: true, json: async () => ({}) };
  };
  const result = await registerSubscription(serviceWorker, "BEl6", request);
  expect(result.status).toBe("registered");
  expect(result.replacedEndpoint).toBe(oldEndpoint);
  expect(unsubscribed).toBe(1);
  expect(subscribed).toBe(1);
  expect(calls.length).toBe(2);
  expect(JSON.parse(calls[1].options.body).endpoint).toBe(newEndpoint);
  expect(JSON.parse(calls[1].options.body).keys).toEqual({ p256dh: "new", auth: "new" });
}));

propTest("an unreachable server does not disable push and keeps the opt-out", property(gen.constant(0), async () => {
  const subscription = { endpoint: "https://push.example/device" };
  const serviceWorker = { getRegistration: async () => ({ pushManager: { getSubscription: async () => subscription } }) };
  const request = async () => { throw new TypeError("offline"); };
  const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "granted", serviceWorker, request });
  expect(view.serverDisabled).toBe(false);
  expect(view.serverUnavailable).toBe(true);
  expect(view.canDisable).toBe(true);
  expect(view.state).toBe("granted");
  const html = render(view);
  expect(html).toMatch(/<button[^>]*>Matikan notifikasi<\/button>/);
  expect(html).not.toMatch(/Server ini belum mengaktifkan notifikasi push/);
  expect(html).toMatch(/Server tidak dapat dihubungi/);
}));

const keyOutcomeGen = gen.oneOf(gen.constant("disabled"), gen.constant("unavailable"), gen.constant("enabled"));

propTest("only a definitive key answer asserts push is disabled", property(keyOutcomeGen, async (outcome) => {
  const serviceWorker = { getRegistration: async () => undefined };
  const request = async url => {
    if (url === "/api/v1/push/public-key") {
      if (outcome === "disabled") return { ok: false, status: 404 };
      if (outcome === "unavailable") return { ok: false, status: 503 };
      return { ok: true, json: async () => ({ enabled: false }) };
    }
    return { ok: true, json: async () => ({ subscriptions: [] }) };
  };
  const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "default", serviceWorker, request });
  if (outcome === "unavailable") {
    expect(view.serverDisabled).toBe(false);
    expect(view.serverUnavailable).toBe(true);
    expect(view.state).not.toBe("unsupported");
  } else {
    expect(view.serverDisabled).toBe(true);
    expect(view.serverUnavailable).toBe(false);
    expect(view.state).toBe("unsupported");
  }
})
  .example(["disabled"])
  .example(["unavailable"])
  .example(["enabled"]));

propTest("a definitive disabled key wins when there is no browser endpoint", property(gen.constant(0), async () => {
  const serviceWorker = { getRegistration: async () => undefined };
  const seen = [];
  const request = async url => {
    seen.push(url);
    if (url === "/api/v1/push/public-key") return { ok: true, json: async () => ({ enabled: false }) };
    throw new TypeError("offline");
  };
  const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "default", serviceWorker, request });
  expect(view.serverDisabled).toBe(true);
  expect(view.serverUnavailable).toBe(false);
  expect(view.state).toBe("unsupported");
  expect(seen.some(url => url.startsWith("/api/v1/push/subscriptions"))).toBe(false);
}));

propTest("a disabled server still shows a live device and its opt-out", property(gen.constant(0), async () => {
  const endpoint = "https://push.example/device";
  const serviceWorker = { getRegistration: async () => ({ pushManager: { getSubscription: async () => ({ endpoint }) } }) };
  const request = async url => url === "/api/v1/push/public-key"
    ? { ok: true, json: async () => ({ enabled: false }) }
    : { ok: true, json: async () => ({ subscriptions: [{ endpoint, active: true }] }) };
  const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "granted", serviceWorker, request });
  expect(view.serverDisabled).toBe(true);
  expect(view.state).toBe("subscribed");
  expect(view.canDisable).toBe(true);
  const html = render(view);
  expect(html).toMatch(/<button[^>]*>Matikan notifikasi<\/button>/);
  expect(html).toMatch(/tetap dapat dimatikan/);
  expect(html).not.toMatch(/belum terdaftar|tidak aktif/i);
}));

propTest("iOS outside the home screen is unsupported and asks for an install", property(gen.constant(0), () => {
  const base = { supported: true, ios: true, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" };
  expect(notificationState({ ...base, installed: false })).toBe("unsupported");
  expect(notificationState({ ...base, installed: true })).toBe("not-asked");
  const html = render({ state: "unsupported", iosNotInstalled: true });
  expect(html).toMatch(/Layar Utama/);
  expect(html).toMatch(/Tambahkan ke Layar Utama/);
  expect(html).not.toMatch(/<button/);
}));

propTest("unsupported for an unconfigured server says so and offers no button", property(gen.constant(0), () => {
  const html = render({ state: "unsupported", serverDisabled: true });
  expect(html).toMatch(/Server ini belum mengaktifkan notifikasi push/);
  expect(html).not.toMatch(/<button/);
}));

propTest("denied explains browser settings and never offers a request button", property(gen.constant(0), () => {
  const html = render({ state: "denied" });
  expect(html).toMatch(/Diblokir/);
  expect(html).toMatch(/pengaturan situs di peramban/);
  expect(html).not.toMatch(/<button/);
}));

const viewStateGen = gen.constantFrom("unsupported", "not-asked", "denied", "granted", "subscribed");

propTest("card states render their title and action affordance", property(viewStateGen, (state) => {
  const html = render({ state, canDisable: state === "subscribed", serverDisabled: state === "unsupported" });
  expect(html).toMatch(/role="status" aria-live="polite"/);
  if (state === "not-asked") {
    expect(html).toMatch(/Belum diaktifkan/);
    expect(html).toMatch(/<button[^>]*>Aktifkan notifikasi<\/button>/);
  }
  if (state === "granted") {
    expect(html).toMatch(/Belum terdaftar/);
    expect(html).toMatch(/<button[^>]*>Coba lagi<\/button>/);
  }
  if (state === "subscribed") {
    expect(html).toMatch(/Aktif/);
    expect(html).toMatch(/<button[^>]*>Matikan notifikasi<\/button>/);
  }
  if (state === "denied") {
    expect(html).toMatch(/Diblokir/);
    expect(html).not.toMatch(/<button/);
  }
})
  .example(["unsupported"])
  .example(["not-asked"])
  .example(["denied"])
  .example(["granted"])
  .example(["subscribed"]));

propTest("not asked offers the only permission request", property(gen.constant(0), () => {
  const html = render({ state: "not-asked" });
  expect(html).toMatch(/Belum diaktifkan/);
  expect(html).toMatch(/<button[^>]*>Aktifkan notifikasi<\/button>/);
}));

propTest("granted but not subscribed offers a retry", property(gen.constant(0), () => {
  const html = render({ state: "granted" });
  expect(html).toMatch(/Belum terdaftar/);
  expect(html).toMatch(/<button[^>]*>Coba lagi<\/button>/);
}));

propTest("subscribed offers turning off", property(gen.constant(0), () => {
  const html = render({ state: "subscribed", canDisable: true });
  expect(html).toMatch(/Aktif/);
  expect(html).toMatch(/<button[^>]*>Matikan notifikasi<\/button>/);
}));

propTest("the state announces itself in a live region", property(viewStateGen, (state) => {
  const html = render({ state, status: "Notifikasi aktif di perangkat ini." });
  expect(html).toMatch(/role="status" aria-live="polite"/);
  expect(html).toMatch(/Notifikasi aktif di perangkat ini\./);
  expect(html).not.toMatch(/class="health-dot/);
})
  .example(["unsupported"])
  .example(["not-asked"])
  .example(["denied"])
  .example(["granted"])
  .example(["subscribed"]));

const deleteOutcomeGen = gen.oneOf(gen.constant("ok"), gen.constant("fail"), gen.constant("throw"), gen.constant("missing"));

propTest("turning off deletes the server row and unsubscribes locally", property(deleteOutcomeGen, async (outcome) => {
  const calls = [];
  let unsubscribed = false;
  const subscription = outcome === "missing" ? null : { endpoint: "https://push.example/device", unsubscribe: async () => { unsubscribed = true; } };
  const serviceWorker = { getRegistration: async () => ({ pushManager: { getSubscription: async () => subscription } }) };
  const request = async (url, options) => {
    calls.push({ url, options });
    if (outcome === "fail") return { ok: false };
    if (outcome === "throw") throw new TypeError("network down");
    return { ok: true };
  };
  const result = await disableNotifications(serviceWorker, request);
  if (outcome === "missing") {
    expect(result).toBe("missing");
    expect(calls.length).toBe(0);
  } else if (outcome === "ok") {
    expect(result).toBe("off");
    expect(calls.length).toBe(1);
    expect(calls[0].url).toBe("/api/v1/push/subscriptions");
    expect(calls[0].options.method).toBe("DELETE");
    expect(JSON.parse(calls[0].options.body)).toEqual({ endpoint: "https://push.example/device" });
    expect(unsubscribed).toBe(true);
  } else if (outcome === "fail") {
    expect(result).toBe("unconfirmed");
    expect(unsubscribed).toBe(false);
  } else {
    expect(result).toBe("error");
    expect(unsubscribed).toBe(false);
  }
})
  .example(["ok"])
  .example(["fail"])
  .example(["throw"])
  .example(["missing"]));

propTest("turning off both deletes the server row and unsubscribes locally pins", property(gen.constant(0), async () => {
  const calls = [];
  let unsubscribed = false;
  const serviceWorker = {
    getRegistration: async () => ({ pushManager: { getSubscription: async () => ({ endpoint: "https://push.example/device", unsubscribe: async () => { unsubscribed = true; } }) } }),
  };
  const result = await disableNotifications(serviceWorker, async (url, options) => {
    calls.push({ url, options });
    return { ok: true };
  });
  expect(result).toBe("off");
  expect(calls.length).toBe(1);
  expect(calls[0].url).toBe("/api/v1/push/subscriptions");
  expect(calls[0].options.method).toBe("DELETE");
  expect(JSON.parse(calls[0].options.body)).toEqual({ endpoint: "https://push.example/device" });
  expect(unsubscribed).toBe(true);
}));

propTest("a failed delete keeps the endpoint so it can be retried", property(gen.constant(0), async () => {
  let unsubscribed = false;
  const serviceWorker = {
    getRegistration: async () => ({ pushManager: { getSubscription: async () => ({ endpoint: "https://push.example/device", unsubscribe: async () => { unsubscribed = true; } }) } }),
  };
  expect(await disableNotifications(serviceWorker, async () => ({ ok: false }))).toBe("unconfirmed");
  expect(unsubscribed).toBe(false);
}));

propTest("a thrown delete keeps the endpoint and reports an error", property(gen.constant(0), async () => {
  let unsubscribed = false;
  const serviceWorker = {
    getRegistration: async () => ({ pushManager: { getSubscription: async () => ({ endpoint: "https://push.example/device", unsubscribe: async () => { unsubscribed = true; } }) } }),
  };
  expect(await disableNotifications(serviceWorker, async () => { throw new TypeError("network down"); })).toBe("error");
  expect(unsubscribed).toBe(false);
}));

propTest("turning off does not call the server when this device holds no subscription", property(gen.constant(0), async () => {
  let requests = 0;
  const serviceWorker = { getRegistration: async () => ({ pushManager: { getSubscription: async () => null } }) };
  expect(await disableNotifications(serviceWorker, async () => { requests += 1; return { ok: true }; })).toBe("missing");
  expect(requests).toBe(0);
}));

propTest("the icon badge mirrors the count and clears at zero", property(gen.int({ min: 1, max: 99 }), async (count) => {
  const calls = [];
  applyBadge({ setAppBadge: async value => calls.push(["set", value]), clearAppBadge: async () => calls.push(["clear"]) }, count);
  applyBadge({ setAppBadge: async value => calls.push(["set", value]), clearAppBadge: async () => calls.push(["clear"]) }, 0);
  return Promise.resolve().then(() => {
    expect(calls).toEqual([["set", count], ["clear"]]);
  });
})
  .example([4]));

propTest("the icon badge is a no-op where the Badging API does not exist", property(gen.constant(0), () => {
  expect(() => applyBadge({}, 3)).not.toThrow();
  expect(() => applyBadge(null, 3)).not.toThrow();
  let calls = 0;
  expect(() => applyBadge({ setAppBadge: () => { calls += 1; throw new Error("denied"); } }, 1)).not.toThrow();
  expect(calls).toBe(1);
}));
