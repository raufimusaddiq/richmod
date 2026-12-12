import assert from "node:assert/strict";
import test from "node:test";
import { globalCss } from "./source.mjs";
import { readReviewSelection, selectionHref } from "../app/lib/cycleReview.js";

const css = globalCss();
function blockOf(selector) {
  const start = css.indexOf(selector);
  assert.ok(start >= 0, `${selector} block exists`);
  const open = css.indexOf("{", start);
  let depth = 0;
  for (let i = open; i < css.length; i += 1) {
    if (css[i] === "{") depth += 1;
    else if (css[i] === "}" && (depth -= 1) === 0) return css.slice(open + 1, i);
  }
  assert.fail(`${selector} block never closes`);
}
function tokensOf(block) {
  const tokens = {};
  for (const declaration of block.split(";")) {
    const separator = declaration.indexOf(":");
    if (separator < 0) continue;
    const name = declaration.slice(0, separator).trim();
    const value = declaration.slice(separator + 1).trim();
    if (!name.startsWith("--") || value.length !== 7 || !value.startsWith("#")) continue;
    tokens[name.slice(2)] = value;
  }
  return tokens;
}
const lightTokens = tokensOf(blockOf(":root {"));
const darkTokens = { ...lightTokens, ...tokensOf(blockOf(':root:not([data-theme="light"]) {')) };
const tokenIn = (tokens, name) => {
  assert.ok(tokens[name], `theme defines --${name}`);
  return tokens[name];
};
const channel = (hex, index) => parseInt(hex.slice(1 + index * 2, 3 + index * 2), 16) / 255;
const luminance = hex => {
  const [r, g, b] = [0, 1, 2].map(index => channel(hex, index)).map(value => value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a, b) => { const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
function hue(hex) {
  const [r, g, b] = [0, 1, 2].map(index => channel(hex, index));
  const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
  if (d === 0) return 0;
  const raw = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return (raw * 60 + 360) % 360;
}

test("category colours use the six Retro hidup tokens with no red or green and clear 3:1 on surface in light and dark", () => {
  const expectedByTheme = {
    light: ["#1f6f68", "#b07d12", "#4a78a8", "#8a4f86", "#b8602a", "#7d68b3"],
    dark: ["#87a8e0", "#e3b576", "#cf8d68", "#b69de9", "#e3a5c4", "#aaaeb9"],
  };
  for (const [theme, tokens] of [["light", lightTokens], ["dark", darkTokens]]) {
    const accent = tokenIn(tokens, "accent");
    const seen = new Set();
    for (let index = 1; index <= 6; index++) {
      const value = tokenIn(tokens, `chart-category-${index}`);
      assert.equal(value, expectedByTheme[theme][index - 1], `${theme} chart-category-${index} matches Retro hidup`);
      assert.ok(!seen.has(value), `${theme} chart-category-${index} must be distinct`);
      seen.add(value);
      assert.notEqual(value, accent, `${theme} chart-category-${index} must not reuse --accent`);
      assert.ok(contrast(value, tokenIn(tokens, "surface")) >= 3, `${theme} chart-category-${index} contrast on surface`);
      assert.ok(contrast(value, tokenIn(tokens, "surface-strong")) >= 3, `${theme} chart-category-${index} contrast on surface-strong`);
      const h = hue(value);
      assert.ok(!(h < 15 || h > 345), `${theme} chart-category-${index} is not red (${h.toFixed(0)}°)`);
      assert.ok(!(h >= 75 && h <= 160), `${theme} chart-category-${index} is not green (${h.toFixed(0)}°)`);
    }
    assert.equal(seen.size, 6, `${theme} six distinct category colours exist`);
    assert.notEqual(tokenIn(tokens, "chart-category-other"), tokenIn(tokens, "accent"), `${theme} Kategori lain token exists`);
  }
  assert.equal(lightTokens["chart-category-7"], undefined, "tokens 7 and 8 are removed");
  assert.equal(lightTokens["chart-category-8"], undefined, "tokens 7 and 8 are removed");
  assert.equal(lightTokens["chart-category-other"], "#cfc9b6", "light Kategori lain keeps neutral sand");
  assert.equal(tokenIn(darkTokens, "chart-category-other"), "#757a83", "dark Kategori lain uses darker neutral");
  assert.equal(tokenIn(lightTokens, "chart-daily"), "#2f4a6d", "light daily spending bars use single slate navy #2f4a6d");
  assert.equal(tokenIn(darkTokens, "chart-daily"), "#96b6fc", "dark daily spending bars use single slate token #96b6fc");
  for (const [theme, tokens] of [["light", lightTokens], ["dark", darkTokens]]) {
    assert.ok(contrast(tokenIn(tokens, "chart-daily"), tokenIn(tokens, "surface")) >= 4.5, `${theme} chart-daily clears 4.5:1 on surface`);
    assert.ok(contrast(tokenIn(tokens, "chart-daily"), tokenIn(tokens, "surface-strong")) >= 4.5, `${theme} chart-daily clears 4.5:1 on surface-strong`);
    assert.notEqual(tokenIn(tokens, "chart-daily"), tokenIn(tokens, "accent"), `${theme} chart-daily does not reuse accent`);
  }
});

test("spending direction colours are the muted income and expense tokens in light and dark", () => {
  assert.equal(tokenIn(lightTokens, "expense"), "#8b4437");
  assert.equal(tokenIn(lightTokens, "income"), "#315b3f");
  assert.equal(tokenIn(darkTokens, "expense"), "#ff9393");
  assert.equal(tokenIn(darkTokens, "income"), "#9ebcf2");
  assert.equal(tokenIn(darkTokens, "accent"), "#f3ac76");
  assert.equal(tokenIn(darkTokens, "chart-expense"), "#ff9393");
  assert.equal(tokenIn(darkTokens, "delta-bad"), "#ff9393");
});

test("Laporan selection: Kekayaan is a view, /wealth defaults to it, and the URL stays clean", () => {
  assert.equal(readReviewSelection("view=wealth").view, "wealth");
  assert.equal(readReviewSelection("").view, "cycle");
  assert.equal(readReviewSelection("", "wealth").view, "wealth");
  assert.equal(readReviewSelection("view=calendar", "wealth").view, "calendar");
  assert.equal(selectionHref({ ...readReviewSelection("view=wealth&snapshotId=x&cycle=2026-08-26") }), "/analytics?view=wealth");
});
