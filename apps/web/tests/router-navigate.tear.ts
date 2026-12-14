import { assert, choice, expect, host, test } from "@anomaly/tear/mbt";
import { applyPendingScrollReset, navigate } from "../app/router/location.js";

function fakeBrowser(url) {
  const current = new URL(url);
  const calls = [];
  const target = {
    location: {
      get origin() { return current.origin; },
      get pathname() { return current.pathname; },
      get search() { return current.search; },
      get hash() { return current.hash; },
      get href() { return current.href; },
      assign(value) { calls.push(["assign", value]); },
    },
    history: {
      pushState(_state, _title, next) { current.href = new URL(next, current.href).href; calls.push(["push", next]); },
      replaceState(_state, _title, next) { current.href = new URL(next, current.href).href; calls.push(["replace", next]); },
    },
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() {},
    scrollTo(options) { calls.push(["scroll", options]); },
  };
  return { target, calls };
}

interface NavApp {
  calls: unknown[][];
  depth: number;
}

type Act =
  | { op: "navigate"; href: string }
  | { op: "navigateReplace"; href: string }
  | { op: "navigateHash"; hash: string }
  | { op: "applyScrollReset" }
  | { op: "navigateExternal"; href: string };

const HREFS = ["/analytics", "/transactions?a=1", "/transactions?a=2", "/inbox?view=history", "/settings", "/"];

const navHost = host<NavApp, Act, string, { depth: number; scrolls: number; calls: number }>({
  open: () => {
    const browser = fakeBrowser("https://richmod.test/transactions?a=1");
    globalThis.window = browser.target;
    while (applyPendingScrollReset()) {}
    browser.calls.length = 0;
    return { calls: browser.calls, depth: 0 };
  },
  act(app, action) {
    switch (action.op) {
      case "navigate":
        navigate(action.href);
        app.depth += 1;
        return "navigate";
      case "navigateReplace":
        navigate(action.href, { replace: true });
        return "replace";
      case "navigateHash": {
        const url = new URL(action.hash, globalThis.window.location.href);
        navigate(`${url.pathname}${url.search}${url.hash}`);
        return "hash";
      }
      case "applyScrollReset":
        return applyPendingScrollReset() ? "applied" : "none";
      case "navigateExternal":
        navigate(action.href);
        return "external";
    }
  },
  observe: (app) => ({
    depth: app.depth,
    scrolls: app.calls.filter(call => call[0] === "scroll").length,
    calls: app.calls.length,
  }),
  close: () => {
    delete globalThis.window;
  },
});

interface Ref {
  path: string;
  scrollPending: boolean;
  scrolls: number;
  pushes: number;
  replaces: number;
  assigns: number;
}

export default test<Act, Ref, { nav: typeof navHost }>({
  id: "router-navigate",
  description: "navigate pushes, replaces, assigns in order and records one pending scroll reset per path change",
  maxSteps: 12,
  concurrency: 2,
  hosts: { nav: navHost },
  state: (): Ref => ({ path: "/transactions?a=1", scrollPending: false, scrolls: 0, pushes: 0, replaces: 0, assigns: 0 }),
  choices: () => [
    ...HREFS.map(href => choice<Act>({ op: "navigate", href })),
    ...HREFS.map(href => choice<Act>({ op: "navigateReplace", href })),
    choice<Act>({ op: "navigateHash", hash: "#recent" }),
    choice<Act>({ op: "applyScrollReset" }),
    choice<Act>({ op: "navigateExternal", href: "https://elsewhere.test/x" }),
  ],
  act(w, action) {
    w.hosts.nav.send(action);
  },
  reply(w, sent, reply) {
    const { path } = w.state;
    const base = new URL(path, "https://richmod.test");
    const action = sent.action;
    if (action.op === "navigate" || action.op === "navigateReplace") {
      const target = new URL(action.href, "https://richmod.test/transactions?a=1");
      const targetPath = `${target.pathname}${target.search}${target.hash}`;
      const pathChanged = target.pathname.replace(/\/+$/, "") !== base.pathname.replace(/\/+$/, "") && !target.hash;
      if (action.op === "navigateReplace" || targetPath === path) w.state.replaces += 1;
      else w.state.pushes += 1;
      if (pathChanged) w.state.scrollPending = true;
      w.state.path = targetPath;
      expect(reply, "reply").toEqual(action.op === "navigate" ? "navigate" : "replace");
    } else if (action.op === "navigateHash") {
      w.state.path = `${base.pathname}${base.search}${action.hash}`;
      w.state.pushes += 1;
      expect(reply, "reply").toEqual("hash");
    } else if (action.op === "applyScrollReset") {
      const expected = w.state.scrollPending ? "applied" : "none";
      expect(reply, "reply").toEqual(expected);
      if (w.state.scrollPending) {
        w.state.scrollPending = false;
        w.state.scrolls += 1;
      }
    } else if (action.op === "navigateExternal") {
      w.state.assigns += 1;
      expect(reply, "reply").toEqual("external");
    }
  },
  check(w) {
    const snap = w.snapshots.nav;
    assert(snap.scrolls === w.state.scrolls, "scrolls-agree", `scrolls ${snap.scrolls}, oracle ${w.state.scrolls}`);
    assert(snap.calls === w.state.pushes + w.state.replaces + w.state.assigns + w.state.scrolls, "calls-agree", `calls ${snap.calls}`);
  },
});
