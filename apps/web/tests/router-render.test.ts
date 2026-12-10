import { describe, expect, test } from "bun:test";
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

describe("router render pins", () => {
  test("a new path records one pending instant scroll reset that the router applies once", () => {
    withBrowser("https://richmod.test/transactions", calls => {
      expect(applyPendingScrollReset()).toBe(false);
      navigate("/analytics");
      expect(calls).toEqual([["push", "/analytics"]]);
      expect(applyPendingScrollReset()).toBe(true);
      expect(calls.at(-1)).toEqual(["scroll", { top: 0, left: 0, behavior: "instant" }]);
      expect(applyPendingScrollReset()).toBe(false);
      expect(calls.length).toBe(2);
    });
  });

  test("a same-path or hash navigation leaves the scroll position alone", () => {
    withBrowser("https://richmod.test/transactions", calls => {
      navigate("/transactions?a=2");
      navigate("/transactions#recent");
      navigate("/analytics#where");
      expect(applyPendingScrollReset()).toBe(false);
      expect(calls.some(call => call[0] === "scroll")).toBe(false);
    });
  });

  test("subscribeToLocation registers popstate and the navigate event, and unsubscribes", () => {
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
      off();
      expect(removed).toEqual(["popstate", "richmod:navigate"]);
    } finally {
      delete globalThis.window;
    }
  });

  test("navigate assigns cross-origin targets instead of pushing", () => {
    withBrowser("https://richmod.test/", calls => {
      navigate("https://elsewhere.test/x");
      expect(calls).toEqual([["assign", "https://elsewhere.test/x"]]);
    });
  });

  test("Link leaves modified clicks, new-tab targets and other origins to the browser", () => {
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
  });
});
