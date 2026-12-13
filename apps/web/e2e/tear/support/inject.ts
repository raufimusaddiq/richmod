export const INJECT_SCRIPT = `(() => {
  const base = (window.__tearApiBase || "").replace(/\\/$/, "");
  window.__tearConsoleErrors = [];
  const record = (...args) => {
    try {
      window.__tearConsoleErrors.push(args.map(value => {
        if (typeof value === "string") return value;
        if (value && typeof value.message === "string") return value.message;
        try { return JSON.stringify(value); } catch { return String(value); }
      }).join(" "));
    } catch {}
  };
  const originalError = console.error.bind(console);
  console.error = (...args) => { record(...args); return originalError(...args); };
  window.addEventListener("error", event => record(event.message || "page error"));
  window.addEventListener("unhandledrejection", event => record(String(event.reason?.message || event.reason)));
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
  try {
    if (!navigator.clipboard || typeof navigator.clipboard.readText !== "function") {
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: { readText: () => Promise.resolve(""), writeText: () => Promise.resolve() },
      });
    }
  } catch {}
  const realFetch = window.fetch;
  const rewriteRequest = (req) => {
    const prefix = location.origin + "/api/v1/";
    if (!req.url.startsWith(prefix)) return null;
    const path = req.url.slice(location.origin.length);
    return new Request(base + path, req);
  };
  window.fetch = (input, init) => {
    if (typeof input === "string" && input.startsWith("/api/v1/")) {
      return realFetch(base + input, init);
    }
    if (typeof Request !== "undefined" && input instanceof Request) {
      const rewritten = rewriteRequest(input);
      if (rewritten) return realFetch(rewritten, init);
    }
    return realFetch(input, init);
  };
})()`;

export function makeInitScript(extra?: unknown) {
  return (ctx: any) => {
    const apiBase = ctx.urls["api"] ?? "";
    let script = `window.__tearApiBase = ${JSON.stringify(apiBase)};\n${INJECT_SCRIPT}`;
    if (extra) script += `\n${typeof extra === "function" ? extra(ctx) : extra}`;
    return script;
  };
}
