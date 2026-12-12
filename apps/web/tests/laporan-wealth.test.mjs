import assert from "node:assert/strict";
import test from "node:test";
import { contrastRatio, globalCss, hueOf, themesOf, tokenIn } from "./source.mjs";
import { readReviewSelection, selectionHref } from "../app/lib/cycleReview.js";

const { light, dark } = themesOf(globalCss());

test("category colours use the approved six tokens with no red or green and clear 3:1 on surface in light and dark", () => {
  const expectedByTheme = {
    light: ["#1f6f68", "#b07d12", "#4a78a8", "#8a4f86", "#b8602a", "#7d68b3"],
    dark: ["#87a8e0", "#e3b576", "#cf8d68", "#b69de9", "#e3a5c4", "#aaaeb9"],
  };
  for (const [theme, tokens] of [["light", light], ["dark", dark]]) {
    const accent = tokenIn(tokens, "accent", theme);
    const seen = new Set();
    for (let index = 1; index <= 6; index++) {
      const value = tokenIn(tokens, `chart-category-${index}`, theme);
      assert.equal(value, expectedByTheme[theme][index - 1], `${theme} chart-category-${index}`);
      assert.ok(!seen.has(value), `${theme} chart-category-${index} must be distinct`);
      seen.add(value);
      assert.notEqual(value, accent, `${theme} chart-category-${index} must not reuse --accent`);
      assert.ok(contrastRatio(value, tokenIn(tokens, "surface", theme)) >= 3, `${theme} chart-category-${index} contrast on surface`);
      assert.ok(contrastRatio(value, tokenIn(tokens, "surface-strong", theme)) >= 3, `${theme} chart-category-${index} contrast on surface-strong`);
      const h = hueOf(value);
      assert.ok(!(h < 15 || h > 345), `${theme} chart-category-${index} is not red (${h.toFixed(0)}°)`);
      assert.ok(!(h >= 75 && h <= 160), `${theme} chart-category-${index} is not green (${h.toFixed(0)}°)`);
    }
    assert.equal(seen.size, 6, `${theme} six distinct category colours exist`);
    assert.notEqual(tokenIn(tokens, "chart-category-other", theme), accent, `${theme} Kategori lain token exists`);
    assert.equal(tokens["chart-category-7"], undefined, `${theme} tokens 7 and 8 are removed`);
    assert.equal(tokens["chart-category-8"], undefined, `${theme} tokens 7 and 8 are removed`);
  }
  assert.equal(tokenIn(light, "chart-category-other", "light"), "#cfc9b6", "light Kategori lain keeps neutral sand");
  assert.equal(tokenIn(dark, "chart-category-other", "dark"), "#757a83", "dark Kategori lain uses darker neutral");
  assert.equal(tokenIn(light, "chart-daily", "light"), "#2f4a6d", "light daily spending bars use single slate navy #2f4a6d");
  assert.equal(tokenIn(dark, "chart-daily", "dark"), "#96b6fc", "dark daily spending bars use single slate token #96b6fc");
});

test("spending direction colours are the approved income and expense tokens in light and dark", () => {
  assert.equal(tokenIn(light, "expense", "light"), "#8b4437");
  assert.equal(tokenIn(light, "income", "light"), "#315b3f");
  assert.equal(tokenIn(dark, "expense", "dark"), "#ff9393");
  assert.equal(tokenIn(dark, "income", "dark"), "#9ebcf2");
  assert.equal(tokenIn(dark, "accent", "dark"), "#f3ac76");
  assert.equal(tokenIn(dark, "chart-expense", "dark"), "#ff9393");
});

test("Laporan selection: Kekayaan is a view, /wealth defaults to it, and the URL stays clean", () => {
  assert.equal(readReviewSelection("view=wealth").view, "wealth");
  assert.equal(readReviewSelection("").view, "cycle");
  assert.equal(readReviewSelection("", "wealth").view, "wealth");
  assert.equal(readReviewSelection("view=calendar", "wealth").view, "calendar");
  assert.equal(selectionHref({ ...readReviewSelection("view=wealth&snapshotId=x&cycle=2026-08-26") }), "/analytics?view=wealth");
});
