import { expect } from "bun:test";
import { Suspense, createElement } from "react";
import { renderToString } from "react-dom/server";
import { Link, RouterProvider, usePathname, useSearchParams } from "../app/router/index.js";
import { applyPendingScrollReset, navigate, subscribeToLocation } from "../app/router/location.js";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";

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
      pushState(_state, _title, next) { calls.push(["push", next]); },
      replaceState(_state, _title, next) { calls.push(["replace", next]); },
    },
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() {},
    scrollTo(options) { calls.push(["scroll", options]); },
  };
  return { target, calls };
}

function withBrowser(url, body) {
  const previous = globalThis.window;
  const browser = fakeBrowser(url);
  globalThis.window = browser.target;
  try {
    return body(browser.calls);
  } finally {
    applyPendingScrollReset();
    if (previous === undefined) delete globalThis.window;
    else globalThis.window = previous;
  }
}

propTest("server render never consumes the pending scroll reset", property(gen.constantFrom("/analytics", "/transactions", "/settings"), (target) => {
  withBrowser("https://richmod.test/transactions", calls => {
    navigate(target);
    const html = renderToString(createElement(RouterProvider, { initial: { pathname: target, search: "" } }, createElement("p", null, "x")));
    expect(html).toContain("<p>x</p>");
    expect(calls.some(call => call[0] === "scroll")).toBe(false);
    expect(applyPendingScrollReset()).toBe(target !== "/transactions");
  });
}).example(["/analytics"]));

const pathnameGen = gen.oneOf(gen.constant("/settings"), gen.constant("/analytics"), gen.constant("/transactions"));

propTest("server render reports the route pathname and Link renders a plain anchor", property(pathnameGen, (pathname) => {
  const Probe = () => createElement("p", null, usePathname());
  const html = renderToString(createElement(RouterProvider, { initial: { pathname, search: "" } }, createElement(Probe), createElement(Link, { href: "/inbox", className: "x" }, "Buka")));
  expect(html).toContain(`<p>${pathname}</p>`);
  expect(html).toContain('<a href="/inbox" class="x">Buka</a>');
}).example(["/settings"]));

propTest("useSearchParams renders on the client only", property(gen.string({ minLength: 4, maxLength: 8, charset: "alphanumeric" }), (tab) => {
  const Reader = () => createElement("p", null, useSearchParams().get("tab"));
  const html = renderToString(
    createElement(RouterProvider, { initial: { pathname: "/admin", search: `?tab=${tab}` } }, createElement(Suspense, { fallback: createElement("b", null, "Memuat") }, createElement(Reader))),
    { onError() {} },
  );
  expect(html).toContain("<b>Memuat</b>");
  expect(html).not.toContain(tab);
}).example(["jobs"]));

propTest("a new path records one pending instant scroll reset that the router applies once", property(gen.constantFrom("/analytics", "/settings", "/inbox", "/admin/users"), (target) => {
  withBrowser("https://richmod.test/transactions", calls => {
    expect(applyPendingScrollReset()).toBe(false);
    navigate(target);
    expect(calls).toEqual([["push", target]]);
    expect(applyPendingScrollReset()).toBe(true);
    expect(calls.at(-1)).toEqual(["scroll", { top: 0, left: 0, behavior: "instant" }]);
    expect(applyPendingScrollReset()).toBe(false);
    expect(calls.length).toBe(2);
  });
}).example(["/analytics"]));

propTest("a same-path or hash navigation leaves the scroll position alone", property(gen.constantFrom("/transactions?a=2", "/transactions#recent", "/analytics#where", "/transactions"), (href) => {
  withBrowser("https://richmod.test/transactions", calls => {
    navigate(href);
    expect(applyPendingScrollReset()).toBe(false);
    expect(calls.some(call => call[0] === "scroll")).toBe(false);
  });
}).example(["/transactions?a=2"]));

propTest("same-path and hash navigations pin the original sequence", property(gen.constant(0), () => {
  withBrowser("https://richmod.test/transactions", calls => {
    navigate("/transactions?a=2");
    navigate("/transactions#recent");
    navigate("/analytics#where");
    expect(applyPendingScrollReset()).toBe(false);
    expect(calls.some(call => call[0] === "scroll")).toBe(false);
  });
}));

propTest("subscribeToLocation registers popstate and the navigate event, and unsubscribes", property(gen.constant(0), () => {
  const listeners = {};
  const removed = [];
  globalThis.window = {
    location: { origin: "https://richmod.test", href: "https://richmod.test/", pathname: "/", search: "", hash: "" },
    history: { pushState() {}, replaceState() {} },
    addEventListener(name, fn) { listeners[name] = fn; },
    removeEventListener(name) { removed.push(name); },
    dispatchEvent() {},
    scrollTo() {},
  };
  try {
    let heard = 0;
    const off = subscribeToLocation(() => { heard += 1; });
    expect(typeof listeners.popstate).toBe("function");
    expect(typeof listeners["richmod:navigate"]).toBe("function");
    listeners.popstate();
    expect(heard).toBe(1);
    listeners["richmod:navigate"]();
    expect(heard).toBe(2);
    off();
    expect(removed).toEqual(["popstate", "richmod:navigate"]);
  } finally {
    delete globalThis.window;
  }
}));

propTest("navigate assigns cross-origin targets instead of pushing", property(gen.constantFrom("https://elsewhere.test/x", "https://example.com/inbox?a=1", "http://other.test/"), (href) => {
  withBrowser("https://richmod.test/", calls => {
    navigate(href);
    expect(calls).toEqual([["assign", href]]);
  });
}).example(["https://elsewhere.test/x"]));

propTest("Link leaves modified clicks, new-tab targets and other origins to the browser", property(gen.constant(0), () => {
  withBrowser("https://richmod.test/", calls => {
    const element = createElement(Link, { href: "/inbox", target: "_blank" }, "x");
    const click = (props, event) => {
      const anchor = Link(props);
      const synthetic = { button: 0, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...event };
      anchor.props.onClick(synthetic);
      return synthetic.defaultPrevented;
    };
    expect(click({ href: "/inbox" }, {})).toBe(true);
    expect(click({ href: "/inbox" }, { metaKey: true })).toBe(false);
    expect(click(element.props, {})).toBe(false);
    expect(click({ href: "https://elsewhere.test/" }, {})).toBe(false);
    expect(click({ href: "/inbox", onClick: event => event.preventDefault() }, {})).toBe(true);
    expect(calls).toEqual([["push", "/inbox"]]);
  });
}));

propTest("Link plain-click handling follows the modifier oracle", property(gen.record({
  metaKey: gen.bool(),
  ctrlKey: gen.bool(),
  shiftKey: gen.bool(),
  altKey: gen.bool(),
  button: gen.int({ min: 0, max: 2 }),
}), (event) => {
  withBrowser("https://richmod.test/", calls => {
    const anchor = Link({ href: "/inbox" });
    const synthetic = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...event };
    anchor.props.onClick(synthetic);
    const modified = event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0;
    expect(synthetic.defaultPrevented).toBe(!modified);
    if (!modified) expect(calls).toEqual([["push", "/inbox"]]);
    else expect(calls.some(call => call[0] === "push")).toBe(false);
  });
}));

propTest("Link with a target or cross-origin href never intercepts the click", property(gen.constantFrom(
  { href: "/inbox", target: "_blank" },
  { href: "/inbox", target: "_self" },
  { href: "https://elsewhere.test/", target: undefined },
  { href: "https://richmod.test/inbox", target: undefined },
), (props) => {
  withBrowser("https://richmod.test/", calls => {
    const anchor = Link(props);
    const synthetic = { button: 0, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    anchor.props.onClick(synthetic);
    const sameOrigin = props.href.startsWith("/") || props.href.startsWith("https://richmod.test");
    const expected = props.target !== "_blank" && sameOrigin;
    expect(synthetic.defaultPrevented).toBe(expected);
    if (expected) expect(calls.some(call => call[0] === "push")).toBe(true);
    else expect(calls.some(call => call[0] === "push")).toBe(false);
  });
}));
