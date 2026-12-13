import { browser } from "@anomaly/tear-browser";
import { readdirSync, readFileSync } from "node:fs";
import { makeInitScript } from "./inject.ts";

export const VIEWPORTS = {
  desktop: { width: 1440, height: 1050 },
  tablet: { width: 1024, height: 768 },
  mobile: { width: 390, height: 844 },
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
  routeFilesCache = files;
  return files;
}

export function makeHost(options: {
  viewport?: { width: number; height: number };
  url?: string;
  act?: (page: unknown, action: any, ctx: any) => unknown;
  observe?: (page: unknown, ctx: any, app: unknown) => unknown;
  failOnPageError?: boolean;
  initScript?: unknown;
  start?: (page: unknown, ctx: any) => unknown;
  reducedMotion?: "reduce" | "no-preference";
  locale?: string;
  timezoneId?: string;
  colorScheme?: "light" | "dark";
} = {}) {
  const viewport = options.viewport ?? VIEWPORTS.desktop;
  const url = options.url ?? "/";
  const failOnPageError = options.failOnPageError ?? true;
  const extraInit = options.initScript;
  const userStart = options.start;
  const reducedMotion = options.reducedMotion ?? "reduce";
  const locale = options.locale ?? "id-ID";
  const timezoneId = options.timezoneId ?? "Asia/Jakarta";
  const colorScheme = options.colorScheme ?? "light";

  async function start(page: any, ctx: any) {
    await page.clock.setFixedTime(new Date("2026-09-12T10:00:00+07:00"));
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
    act: options.act,
    observe: options.observe,
    start,
  } as any);
}

export function makeHostForViewport(name: keyof typeof VIEWPORTS, options = {}) {
  const viewport = VIEWPORTS[name] ?? VIEWPORTS.desktop;
  return makeHost({ ...options, viewport, reducedMotion: "reduce" });
}

export async function applyEnvironmentOverrides(
  page: any,
  { locale = "id-ID", timezoneId = "Asia/Jakarta", reducedMotion = "reduce", colorScheme = "light" }: Record<string, string> = {},
) {
  try {
    const cdp = await page.context().newCDPSession(page);
    try {
      await cdp.send("Emulation.setTimezoneOverride", { timezoneId });
    } catch {}
    try {
      await cdp.send("Emulation.setLocaleOverride", { locale });
    } catch {}
    try {
      await cdp.detach().catch(() => {});
    } catch {}
  } catch {}
  try {
    await page.emulateMedia({ reducedMotion, colorScheme });
  } catch {}
}
