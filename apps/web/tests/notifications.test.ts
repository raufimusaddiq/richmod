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

propTest("each of the five card states is detected from the three facts", property(baseGen, (facts) => {
  const state = notificationState(facts);
  expect(["unsupported", "denied", "granted", "subscribed", "not-asked"]).toContain(state);
  const platformless = { ...facts, supported: false };
  expect(notificationState(platformless), "unsupported-browser-is-unsupported").toBe("unsupported");
  expect(notificationState({ ...facts, supported: true, ios: true, installed: false }), "ios-outside-the-home-screen-is-unsupported").toBe("unsupported");
  if (!facts.supported || (facts.ios && !facts.installed)) {
    expect(state, "no-push-support-wins-over-every-fact").toBe("unsupported");
    return;
  }
  expect(notificationState({ ...facts, ios: true, installed: true, serverEnabled: "enabled", browserEndpoint: false }) !== "unsupported", "ios-can-ask-once-installed").toBe(true);
  if (facts.serverEnabled === "disabled" && !facts.browserEndpoint && facts.permission !== "denied") expect(state, "a-disabled-server-with-no-endpoint-cannot-ask").toBe("unsupported");
  expect(notificationState({ ...facts, serverEnabled: "disabled", browserEndpoint: false, permission: "granted" }), "the-ended-subscription-copy-wins-over-granted").toBe("unsupported");
  expect(notificationState({ ...facts, permission: "denied" }), "a-denied-browser-is-denied").toBe("denied");
  expect(notificationState({ ...facts, permission: "denied", browserEndpoint: true, serverState: "live" }), "denied-wins-over-a-live-endpoint").toBe("denied");
  expect(notificationState({ ...facts, browserEndpoint: true, serverState: "live", permission: "default", serverEnabled: "enabled" }), "a-live-endpoint-is-subscribed").toBe("subscribed");
  expect(notificationState({ ...facts, browserEndpoint: true, serverState: "absent", permission: "granted", serverEnabled: "enabled" }), "granted-without-a-live-endpoint-can-still-subscribe").toBe("granted");
  expect(notificationState({ ...facts, browserEndpoint: false, serverState: "absent", permission: "default", serverEnabled: "enabled" }), "nothing-known-yet-is-not-asked").toBe("not-asked");
  expect(notificationState(facts), "same-facts-same-state").toBe(state);
})
  .example([{ supported: false, ios: false, installed: false, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "denied", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: true, serverState: "live", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "disabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: true, serverState: "live", serverEnabled: "disabled" }])
  .example([{ supported: true, ios: false, installed: false, permission: "granted", browserEndpoint: false, serverState: "absent", serverEnabled: "unknown" }]));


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

propTest("reconciliation asks for this endpoint instead of a truncated list", property(gen.string({ minLength: 4, maxLength: 16, charset: "alphanumeric" }).map(path => `https://push.example/${path}`), async (endpoint) => {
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
  expect(seen.every(url => !url.endsWith("/subscriptions"))).toBe(true);
  expect(view.serverState).toBe("live");
  expect(view.issue).toBe("");
  expect(view.state).toBe("subscribed");
})
  .example(["https://push.example/device"]));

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

propTest("a 5xx registration POST keeps the endpoint and lets the server list decide", property(gen.int({ min: 500, max: 599 }), async (status) => {
  const counter = { unsubscribed: false };
  const subscription = makeSubscription(counter);
  const registration = { pushManager: { getSubscription: async () => subscription } };
  const serviceWorker = { getRegistration: async () => registration, register: async () => registration };
  const result = await registerSubscription(serviceWorker, "BEl6", async () => ({ ok: false, status }));
  expect(result.status).toBe("unconfirmed");
  expect(counter.unsubscribed).toBe(false);
  const request = async url => url === "/api/v1/push/public-key"
    ? { ok: true, json: async () => ({ enabled: true, publicKey: "BEl6" }) }
    : { ok: true, json: async () => ({ subscriptions: [{ endpoint: subscription.endpoint, active: true }] }) };
  const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "granted", serviceWorker, request });
  expect(view.state).toBe("subscribed");
  expect(view.canDisable).toBe(true);
})
  .example([503]));

propTest("a confirmed registration posts this endpoint and keys without a household", property(
  gen.string({ minLength: 4, maxLength: 16, charset: "alphanumeric" }).map(path => `https://push.example/${path}`),
  gen.record({ p256dh: gen.string({ minLength: 4, maxLength: 24, charset: "alphanumeric" }), auth: gen.string({ minLength: 4, maxLength: 24, charset: "alphanumeric" }) }),
  async (endpoint, keys) => {
    const calls = [];
    const subscription = {
      endpoint,
      toJSON: () => ({ endpoint, keys }),
      unsubscribe: async () => { throw new Error("must not unsubscribe"); },
    };
    const registration = { pushManager: { getSubscription: async () => subscription } };
    const serviceWorker = { getRegistration: async () => registration, register: async () => registration };
    const result = await registerSubscription(serviceWorker, "BEl6", async (url, options) => { calls.push({ url, options }); return { ok: true }; });
    expect(result.status).toBe("registered");
    expect(calls[0].url).toBe("/api/v1/push/subscriptions");
    expect(calls[0].options.method).toBe("POST");
    expect(JSON.parse(calls[0].options.body)).toEqual({ endpoint, keys });
    expect(JSON.parse(calls[0].options.body).householdId).toBeUndefined();
  }
)
  .example(["https://push.example/device", { p256dh: "p", auth: "a" }]));

propTest("an endpoint owned by another account is replaced, not retried", property(
  gen.string({ minLength: 4, maxLength: 12, charset: "alphanumeric" }),
  gen.string({ minLength: 4, maxLength: 12, charset: "alphanumeric" }),
  async (oldPath, newPath) => {
    const oldEndpoint = `https://push.example/old-${oldPath}`;
    const newEndpoint = `https://push.example/new-${newPath}`;
    let unsubscribed = 0;
    let subscribed = 0;
    const oldSubscription = { endpoint: oldEndpoint, toJSON: () => ({ endpoint: oldEndpoint, keys: { p256dh: oldPath, auth: oldPath } }), unsubscribe: async () => { unsubscribed += 1; } };
    const newSubscription = { endpoint: newEndpoint, toJSON: () => ({ endpoint: newEndpoint, keys: { p256dh: newPath, auth: newPath } }) };
    const registration = { pushManager: { getSubscription: async () => oldSubscription, subscribe: async () => { subscribed += 1; return newSubscription; } } };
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
    expect(JSON.parse(calls[1].options.body).keys).toEqual({ p256dh: newPath, auth: newPath });
  }
)
  .example(["a", "b"]));

propTest("an unreachable server does not disable push and keeps the opt-out", property(
  gen.oneOf(gen.constant(new TypeError("offline")), gen.constant(new Error("network down")), gen.constant({ ok: false, status: 503 })),
  async (request) => {
    const subscription = { endpoint: "https://push.example/device" };
    const serviceWorker = { getRegistration: async () => ({ pushManager: { getSubscription: async () => subscription } }) };
    const view = await loadPushView({ supported: true, ios: false, installed: false, permission: "granted", serviceWorker, request });
    expect(view.serverDisabled).toBe(false);
    expect(view.serverUnavailable).toBe(true);
    expect(view.canDisable).toBe(true);
    expect(view.state).toBe("granted");
    const html = render(view);
    expect(html).toMatch(/<button[^>]*>Matikan notifikasi<\/button>/);
    expect(html).not.toMatch(/Server ini belum mengaktifkan notifikasi push/);
    expect(html).toMatch(/Server tidak dapat dihubungi/);
  }
)
  .example([new TypeError("offline")]));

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

propTest("a definitive disabled key wins when there is no browser endpoint", property(gen.int({ min: 0, max: 5 }), async (attempts) => {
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
  expect(attempts).toBeGreaterThanOrEqual(0);
})
  .example([0]));

propTest("a disabled server still shows a live device and its opt-out", property(
  gen.string({ minLength: 4, maxLength: 16, charset: "alphanumeric" }).map(path => `https://push.example/${path}`),
  async (endpoint) => {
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
  }
)
  .example(["https://push.example/device"]));

propTest("iOS outside the home screen is unsupported and asks for an install", property(gen.bool(), (installed) => {
  const base = { supported: true, ios: true, permission: "default", browserEndpoint: false, serverState: "absent", serverEnabled: "enabled" };
  expect(notificationState({ ...base, installed })).toBe(installed ? "not-asked" : "unsupported");
  if (!installed) {
    const html = render({ state: "unsupported", iosNotInstalled: true });
    expect(html).toMatch(/Layar Utama/);
    expect(html).toMatch(/Tambahkan ke Layar Utama/);
    expect(html).not.toMatch(/<button/);
  }
})
  .example([false]));

const renderStateGen = gen.record({
  state: gen.constantFrom("unsupported", "not-asked", "denied", "granted", "subscribed"),
  serverDisabled: gen.bool(),
  canDisable: gen.bool(),
  iosNotInstalled: gen.bool(),
});

propTest("buttons follow canDisable and the enable states the server permits", property(renderStateGen, (facts) => {
  const html = render(facts);
  const showEnable = (facts.state === "not-asked" || facts.state === "granted") && !facts.serverDisabled;
  const showDisable = facts.canDisable;
  expect(/<button/.test(html)).toBe(showEnable || showDisable);
  if (showEnable && facts.state === "not-asked") expect(html).toMatch(/<button[^>]*>Aktifkan notifikasi<\/button>/);
  if (showEnable && facts.state === "granted") expect(html).toMatch(/<button[^>]*>Coba lagi<\/button>/);
  if (showDisable) expect(html).toMatch(/<button[^>]*>Matikan notifikasi<\/button>/);
  if (!showEnable) expect(html).not.toMatch(/Aktifkan notifikasi|Coba lagi/);
  if (!showDisable) expect(html).not.toMatch(/Matikan notifikasi/);
  if (facts.state === "denied") expect(html).toMatch(/Diblokir/);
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


const deleteFailureGen = gen.oneOf(gen.constant("fail"), gen.constant("throw"), gen.constant("missing"));

propTest("a failed delete never unsubscribes locally; a missing subscription never calls the server", property(deleteFailureGen, async (outcome) => {
  let unsubscribed = false;
  let requests = 0;
  const serviceWorker = {
    getRegistration: async () => ({
      pushManager: {
        getSubscription: async () => (outcome === "missing" ? null : { endpoint: "https://push.example/device", unsubscribe: async () => { unsubscribed = true; } }),
      },
    }),
  };
  const request = async () => {
    requests += 1;
    if (outcome === "throw") throw new TypeError("network down");
    return { ok: false };
  };
  const result = await disableNotifications(serviceWorker, request);
  if (outcome === "missing") {
    expect(result).toBe("missing");
    expect(requests).toBe(0);
  } else if (outcome === "fail") {
    expect(result).toBe("unconfirmed");
    expect(unsubscribed).toBe(false);
  } else {
    expect(result).toBe("error");
    expect(unsubscribed).toBe(false);
  }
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

propTest("the icon badge is a no-op where the Badging API does not exist", property(gen.int({ min: 1, max: 9 }), (count) => {
  expect(() => applyBadge({}, count)).not.toThrow();
  expect(() => applyBadge(null, count)).not.toThrow();
  let calls = 0;
  expect(() => applyBadge({ setAppBadge: () => { calls += 1; throw new Error("denied"); } }, count)).not.toThrow();
  expect(calls).toBe(1);
})
  .example([3]));
