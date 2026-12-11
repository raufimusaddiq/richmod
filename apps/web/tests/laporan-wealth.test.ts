import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { globalCss } from "./source.mjs";
import { readReviewSelection, selectionHref } from "../app/lib/cycleReview.js";

const css = globalCss();
const token = (name: string) => css.match(new RegExp(`--${name}: (#[0-9a-f]{6});`))?.[1];
const channel = (hex: string, index: number) => parseInt(hex.slice(1 + index * 2, 3 + index * 2), 16) / 255;
const luminance = (hex: string) => {
  const [r, g, b] = [0, 1, 2].map(index => channel(hex, index)).map(value => value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a: string, b: string) => {
  const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
};
function hue(hex: string) {
  const [r, g, b] = [0, 1, 2].map(index => channel(hex, index));
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const d = max - min;
  if (d === 0) return 0;
  const raw = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return (raw * 60 + 360) % 360;
}

const expectedTokens = ["#1f6f68", "#b07d12", "#4a78a8", "#8a4f86", "#b8602a", "#7d68b3"];

propTest("category colours use the six Retro hidup tokens with no red or green and clear 3:1 on surface", property(gen.constant(0), () => {
  const accent = token("accent");
  const seen = new Set<string>();
  for (let index = 1; index <= 6; index++) {
    const value = token(`chart-category-${index}`);
    expect(value, `chart-category-${index}`).toBe(expectedTokens[index - 1]);
    expect(seen.has(value)).toBe(false);
    seen.add(value);
    expect(value).not.toBe(accent);
    expect(contrast(value, token("surface"))).toBeGreaterThanOrEqual(3);
    const h = hue(value);
    expect(h < 15 || h > 345).toBe(false);
    expect(h >= 75 && h <= 160).toBe(false);
  }
  expect(seen.size).toBe(6);
  expect(css).not.toMatch(/--chart-category-(?:7|8)\b/);
  expect(token("chart-category-other")).toBe("#cfc9b6");
  expect(token("chart-daily")).toBe("#2f4a6d");
  expect(contrast(token("chart-daily"), token("surface"))).toBeGreaterThanOrEqual(4.5);
}));

propTest("each category token is distinct, non-red and non-green in its own right", property(gen.int({ min: 1, max: 6 }), (index) => {
  const value = token(`chart-category-${index}`);
  expect(value).toMatch(/^#[0-9a-f]{6}$/);
  expect(expectedTokens).toContain(value);
  const h = hue(value);
  expect(h < 15 || h > 345).toBe(false);
  expect(h >= 75 && h <= 160).toBe(false);
  expect(contrast(value, token("surface"))).toBeGreaterThanOrEqual(3);
}));

propTest("spending direction colours are the muted income and expense tokens", property(gen.constant(0), () => {
  expect(token("expense")).toBe("#8b4437");
  expect(token("income")).toBe("#315b3f");
}));

const viewGen = gen.constantFrom("wealth", "cycle", "calendar", "other", "");
const defaultGen = gen.constantFrom("wealth", "cycle", "calendar");
const refView = (requested: string, fallback: string) => ["cycle", "calendar", "wealth"].includes(requested) ? requested : fallback;

propTest("Laporan selection: Kekayaan is a view, defaults to it, and the URL stays clean", property(viewGen, defaultGen, (requested, fallback) => {
  const search = requested ? `view=${requested}` : "";
  expect(readReviewSelection(search, fallback).view).toBe(refView(requested, fallback));
  expect(selectionHref({ view: "wealth" })).toBe("/analytics?view=wealth");
}));

propTest("Laporan selection pins the original cases", property(gen.constant(0), () => {
  expect(readReviewSelection("view=wealth").view).toBe("wealth");
  expect(readReviewSelection("").view).toBe("cycle");
  expect(readReviewSelection("", "wealth").view).toBe("wealth");
  expect(readReviewSelection("view=calendar", "wealth").view).toBe("calendar");
  expect(selectionHref({ ...readReviewSelection("view=wealth&snapshotId=x&cycle=2026-08-26") })).toBe("/analytics?view=wealth");
  expect(selectionHref({ ...readReviewSelection("view=cycle&cycle=2026-08-26") })).toBe("/analytics?view=cycle&cycle=2026-08-26");
  expect(selectionHref({ ...readReviewSelection("view=calendar&range=3&from=2026-01-01&to=2026-03-31") })).toBe("/analytics?view=calendar&range=3&from=2026-01-01&to=2026-03-31");
}));
