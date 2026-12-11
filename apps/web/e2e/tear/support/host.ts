import { browser } from "@anomaly/tear-browser";
import { readdirSync, readFileSync } from "node:fs";
import { makeInitScript } from "./inject.ts";
import { IMAGE_ROUTE_PATTERNS, PIXEL_PNG_BASE64 } from "./fakeApi.ts";

export const VIEWPORTS = {
  desktop: { width: 1440, height: 1050 },
  visual: { width: 1440, height: 900 },
  wide: { width: 1920, height: 1080 },
  tablet: { width: 1024, height: 768 },
  mobile: { width: 390, height: 844 },
  "small-mobile": { width: 320, height: 740 },
  motion: { width: 1280, height: 900 },
};

export const OUT_DIR = new URL("../../../out/", import.meta.url);

let routeFilesCache = null;

export function routeFiles() {
  if (routeFilesCache !== null) return routeFilesCache;
  const files = {};
  let names = [];
  try {
    names = readdirSync(OUT_DIR).filter((name) => name.endsWith(".html"));
  } catch {
    names = [];
  }
  for (const name of names) {
    const route = name === "index.html" ? "" : name.slice(0, -".html".length);
    const key = route === "" ? "index.html" : `${route}/index.html`;
    files[key] = readFileSync(new URL(name, OUT_DIR));
  }
  try {
    const notFound = readFileSync(new URL("404.html", OUT_DIR));
    files["api/v1/auth/google/start/index.html"] = notFound;
  } catch {}
  routeFilesCache = files;
  return files;
}

export function makeHost(options = {}) {
  const viewport = options.viewport ?? VIEWPORTS.desktop;
  const url = options.url ?? "/";
  const act = options.act;
  const observe = options.observe;
  const failOnPageError = options.failOnPageError ?? true;
  const extraInit = options.initScript;
  const userStart = options.start;
  const reducedMotion = options.reducedMotion ?? "reduce";
  const locale = options.locale ?? "id-ID";
  const timezoneId = options.timezoneId ?? "Asia/Jakarta";
  const colorScheme = options.colorScheme ?? "light";

  async function start(page, ctx) {
    await attachImageRoute(page);
    await applyEnvironmentOverrides(page, { locale, timezoneId, reducedMotion, colorScheme });
    if (userStart) return userStart(page, ctx);
    return undefined;
  }

  return browser({
    dir: OUT_DIR,
    files: routeFiles(),
    spa: true,
    viewport,
    url,
    failOnPageError,
    initScript: makeInitScript(extraInit),
    act,
    observe,
    start,
    ...(options.stop ? { stop: options.stop } : {}),
    ...(options.record !== undefined ? { record: options.record } : {}),
    ...(options.maxTrials !== undefined ? { maxTrials: options.maxTrials } : {}),
  });
}

export function makeHostForViewport(name, options = {}) {
  const viewport = VIEWPORTS[name] ?? VIEWPORTS.desktop;
  const reducedMotion = options.reducedMotion ?? (name === "motion" ? "no-preference" : "reduce");
  return makeHost({ ...options, viewport, reducedMotion });
}

export async function attachImageRoute(page) {
  const context = page.context();
  for (const pattern of IMAGE_ROUTE_PATTERNS) {
    await context.route(pattern, (route) =>
      route.fulfill({ status: 200, contentType: "image/png", body: Buffer.from(PIXEL_PNG_BASE64, "base64") }).catch(() => {}),
    );
  }
}

export async function applyEnvironmentOverrides(page, { locale = "id-ID", timezoneId = "Asia/Jakarta", reducedMotion = "reduce", colorScheme = "light" } = {}) {
  const result = { localeApplied: false, timezoneApplied: false, reducedMotionApplied: false, colorSchemeApplied: false };
  try {
    const cdp = await page.context().newCDPSession(page);
    try {
      await cdp.send("Emulation.setTimezoneOverride", { timezoneId });
      result.timezoneApplied = true;
    } catch {}
    try {
      await cdp.send("Emulation.setLocaleOverride", { locale });
      result.localeApplied = true;
    } catch {}
    try {
      await cdp.detach().catch(() => {});
    } catch {}
  } catch {}
  try {
    await page.emulateMedia({ reducedMotion, colorScheme });
    result.reducedMotionApplied = true;
    result.colorSchemeApplied = true;
  } catch {}
  return result;
}

export async function applyReducedMotion(page, mode) {
  if (mode === "reduce") await page.emulateMedia({ reducedMotion: "reduce" });
  else if (mode === "no-preference") await page.emulateMedia({ reducedMotion: "no-preference" });
}

export async function applyColorScheme(page, scheme) {
  await page.emulateMedia({ colorScheme: scheme });
}
