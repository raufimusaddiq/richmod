export const INJECT_SCRIPT = `(() => {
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
  try {
    if (!navigator.clipboard || typeof navigator.clipboard.readText !== "function") {
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: {
          readText: () => Promise.resolve(""),
          writeText: () => Promise.resolve(),
        },
      });
    }
  } catch {}
  const realFetch = window.fetch;
  window.fetch = (input, init) => {
    if (typeof input === "string" && input.startsWith("/api/v1/")) {
      return realFetch(base + input, init);
    }
    if (input instanceof Request && input.url.startsWith("/api/v1/")) {
      return realFetch(base + input.url, init);
    }
    return realFetch(input, init);
  };
})()`;

export function makeInitScript(extra) {
  return (ctx) => {
    const apiBase = ctx.urls["api"] ?? "";
    let script = `window.__tearApiBase = ${JSON.stringify(apiBase)};\n${INJECT_SCRIPT}`;
    if (extra) script += `\n${typeof extra === "function" ? extra(ctx) : extra}`;
    return script;
  };
}
