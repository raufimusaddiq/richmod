import { createRequire } from "node:module";

const require = createRequire(import.meta.url);

let cachedComparator = null;

export function pixelComparator() {
  if (cachedComparator !== null) return cachedComparator;
  const core = require("playwright-core/lib/coreBundle.js");
  const utils = core.utils ?? core.default?.utils;
  if (typeof utils?.getComparator !== "function") {
    throw new Error("playwright-core utils.getComparator not found; check playwright-core version");
  }
  cachedComparator = utils.getComparator("image/png");
  return cachedComparator;
}

export const MAX_DIFF_PIXEL_RATIO = 0.005;

export function comparePng(actual, expected, { maxDiffPixelRatio = MAX_DIFF_PIXEL_RATIO } = {}) {
  const comparator = pixelComparator();
  const result = comparator(Buffer.from(actual), Buffer.from(expected), "image/png", { maxDiffPixelRatio });
  if (result === null) return { pass: true, errorMessage: null, diffPixels: 0 };
  return { pass: false, errorMessage: result.errorMessage ?? "pixel diff", diff: result.diff ?? null };
}

export async function screenshotFullPage(page) {
  return page.screenshot({ fullPage: true, animations: "disabled", caret: "hide" });
}

export async function screenshotViewport(page) {
  return page.screenshot({ animations: "disabled", caret: "hide" });
}
