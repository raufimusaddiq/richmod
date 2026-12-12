import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";
import { contrastRatio, globalCss, hueOf, themesOf, tokenIn } from "./source.mjs";
import { documentTypeLabels } from "../app/lib/labels.js";

const text = path => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");
const themes = themesOf(globalCss());

test("every text colour clears WCAG AA 4.5:1 on every surface in light, dark, public, and login themes", () => {
  const surfaces = ["surface", "surface-strong", "canvas", "surface-muted", "income-soft", "expense-soft", "warning-soft", "danger-soft", "info-soft", "accent-soft", "pastel-peach", "pastel-mint"];
  const dailyByTheme = { light: "#2f4a6d", dark: "#96b6fc", login: "#96b6fc", publicTheme: "#96b6fc" };
  for (const [theme, tokens] of Object.entries(themes)) {
    const token = name => tokenIn(tokens, name, theme);
    for (const name of ["ink", "ink-soft", "muted", "faint", "income", "expense", "warning", "danger", "info", "accent"]) {
      for (const surface of surfaces) {
        const value = contrastRatio(token(name), token(surface));
        assert.ok(value >= 4.5, `${theme} --${name} on --${surface} is ${value.toFixed(2)}:1`);
      }
    }
    assert.ok(contrastRatio(token("on-accent"), token("accent")) >= 4.5, `${theme} primary button label remains readable`);
    assert.ok(contrastRatio(token("on-accent"), token("accent-hover")) >= 4.5, `${theme} primary button hover label remains readable`);
    assert.ok(contrastRatio(token("line-strong"), token("surface-strong")) >= 3, `${theme} input outlines remain visible`);
    assert.ok(contrastRatio(token("accent"), token("canvas")) >= 3, `${theme} keyboard focus remains visible`);
    const dailyHex = token("chart-daily");
    assert.equal(dailyHex, dailyByTheme[theme], `${theme} daily spending bars use its single slate token`);
    assert.ok(contrastRatio(dailyHex, token("surface")) >= 4.5, `${theme} chart-daily clears 4.5:1 on surface (${contrastRatio(dailyHex, token("surface")).toFixed(2)}:1)`);
    assert.ok(contrastRatio(dailyHex, token("surface-strong")) >= 4.5, `${theme} chart-daily clears 4.5:1 on surface-strong`);
    const dailyHue = hueOf(dailyHex);
    assert.ok(!(dailyHue < 15 || dailyHue > 345), `${theme} chart-daily is not red (${dailyHue.toFixed(0)}°)`);
    assert.ok(!(dailyHue >= 75 && dailyHue <= 175), `${theme} chart-daily is not green or teal (${dailyHue.toFixed(0)}°)`);
    assert.notEqual(dailyHex, token("accent"), `${theme} chart-daily does not reuse accent`);
  }
});

test("globals.css imports every stylesheet on disk exactly once", () => {
  const entry = text("app/globals.css");
  const imported = entry.split("\n").map(line => line.trim()).filter(line => line.startsWith("@import ")).map(line => line.split("/").pop().replaceAll('"', "").replaceAll(";", ""));
  const onDisk = readdirSync(new URL("../app/styles/", import.meta.url)).filter(name => name.endsWith(".css")).sort();
  assert.deepEqual(imported.sort(), onDisk, "every piece on disk is imported and every import exists");
  assert.equal(new Set(imported).size, imported.length, "no piece is imported twice");
});

test("no text renders below 12px", () => {
  const sizes = globalCss().split("font-size:").slice(1).map(part => Number(part.split("px")[0])).filter(value => !Number.isNaN(value));
  assert.ok(sizes.length > 0);
  assert.equal(Math.min(...sizes), 12, "micro type below 12px is not allowed");
});

test("brand fonts are bundled self-hosted subsets with licences", () => {
  const source = globalCss();
  const fonts = {
    geist: { file: "geist-latin-wght-normal.woff2", licence: "geist-LICENSE.txt", author: "The Geist Project Authors" },
    archivo: { file: "archivo-latin-wght-normal.woff2", licence: "archivo-LICENSE.txt", author: "The Archivo Project Authors" },
  };
  for (const { file, licence, author } of Object.values(fonts)) {
    assert.ok(source.includes(`/fonts/${file}`), `${file} is referenced`);
    const font = readFileSync(new URL(`../public/fonts/${file}`, import.meta.url));
    assert.equal(font.subarray(0, 4).toString(), "wOF2");
    assert.ok(font.length < 80000, "Latin subsets remain small");
    assert.ok(text(`public/fonts/${licence}`).includes(author), `${licence} names ${author}`);
  }
  assert.ok(!source.includes("fonts.googleapis.com") && !source.includes("fonts.gstatic.com"), "fonts are self-hosted, not loaded from Google");
});

test("every supported document type has a non-empty Indonesian label", () => {
  const supported = ["RECEIPT", "PAYSLIP", "BANK_TRANSACTION_SCREENSHOT", "TRANSFER_PROOF", "EWALLET_SCREENSHOT", "BILL_OR_INVOICE", "TRANSACTION_HISTORY_SCREENSHOT", "WEALTH_OBSERVATION", "OTHER_FINANCIAL_DOCUMENT", "NON_FINANCIAL_OR_UNSUPPORTED"];
  for (const type of supported) assert.ok(documentTypeLabels[type]?.trim(), `${type} has a non-empty label`);
});
