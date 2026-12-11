import { browser } from "@anomaly/tear-browser";
import { makeInitScript } from "./inject.ts";

export const VIEWPORTS = {
  desktop: { width: 1440, height: 900 },
  wide: { width: 1920, height: 1080 },
  tablet: { width: 1024, height: 768 },
  mobile: { width: 390, height: 844 },
  "small-mobile": { width: 320, height: 740 },
  motion: { width: 1280, height: 900 },
};

export const OUT_DIR = new URL("../../../out/", import.meta.url);

export function makeHost(options = {}) {
  const viewport = options.viewport ?? VIEWPORTS.desktop;
  const url = options.url ?? "/";
  const act = options.act;
  const observe = options.observe;
  const failOnPageError = options.failOnPageError ?? false;
  const extraInit = options.initScript;
  return browser({
    dir: OUT_DIR,
    spa: true,
    viewport,
    url,
    failOnPageError,
    initScript: makeInitScript(extraInit),
    act,
    observe,
    ...(options.start ? { start: options.start } : {}),
    ...(options.stop ? { stop: options.stop } : {}),
    ...(options.record !== undefined ? { record: options.record } : {}),
    ...(options.maxTrials !== undefined ? { maxTrials: options.maxTrials } : {}),
  });
}

export function makeHostForViewport(name, options = {}) {
  return makeHost({ ...options, viewport: VIEWPORTS[name] ?? VIEWPORTS.desktop });
}

export async function applyReducedMotion(page, mode) {
  if (mode === "reduce") await page.emulateMedia({ reducedMotion: "reduce" });
  else if (mode === "no-preference") await page.emulateMedia({ reducedMotion: "no-preference" });
}

export async function applyColorScheme(page, scheme) {
  await page.emulateMedia({ colorScheme: scheme });
}
