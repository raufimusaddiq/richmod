import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";

const origin = "https://richmod.test";

export const web1SwSource = readFileSync(new URL("../../public/sw.js", import.meta.url), "utf8");

export function web1CreateWorker({ keys = [], windows = [] } = {}) {
  const listeners = {};
  const deleted = [];
  const shown = [];
  const opened = [];
  let claimed = false;
  const sandbox = {
    self: {
      addEventListener: (type, handler) => { listeners[type] = handler; },
      skipWaiting: () => {},
      location: { origin },
      registration: { showNotification: async (title, options) => { shown.push({ title, options }); } },
      clients: {
        claim: async () => { claimed = true; },
        matchAll: async () => windows,
        openWindow: async url => { opened.push(url); return { url }; },
      },
    },
    caches: {
      keys: async () => keys,
      delete: async key => { deleted.push(key); return true; },
    },
    Request,
    Response,
    URL,
  };
  runInNewContext(web1SwSource, sandbox);
  async function dispatch(type, event) {
    event.waitUntil = promise => { event.done = promise; };
    listeners[type](event);
    await event.done;
  }
  return {
    listeners,
    deleted,
    shown,
    opened,
    isClaimed: () => claimed,
    dispatch,
    async activate() {
      const event = { waitUntil(promise) { event.done = promise; } };
      listeners.activate(event);
      await event.done;
    },
  };
}

export function web1Click(url, overrides = {}) {
  return {
    notification: { close() { this.closed = true; }, data: url === undefined ? {} : { url } },
    ...overrides,
  };
}

export function web1SameOriginPath(value) {
  const raw = typeof value === "string" && value ? value : "/inbox";
  try {
    const url = new URL(raw, origin);
    if (url.origin !== origin || url.pathname.startsWith("//")) return "/inbox";
    return `${url.pathname}${url.search}${url.hash}`;
  } catch {
    return "/inbox";
  }
}
