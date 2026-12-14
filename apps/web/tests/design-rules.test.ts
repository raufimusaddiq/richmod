import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { readFileSync, readdirSync } from "node:fs";
import { contrastRatio, globalCss, hueOf, themesOf, tokenIn } from "./source.mjs";
import { documentTypeLabels } from "../app/lib/labels.js";

const css = globalCss();
const themes = themesOf(css);
const surfaces = ["surface", "surface-strong", "canvas", "surface-muted", "income-soft", "expense-soft", "warning-soft", "danger-soft", "info-soft", "accent-soft", "pastel-peach", "pastel-mint"];
const inks = ["ink", "ink-soft", "muted", "faint", "income", "expense", "warning", "danger", "info", "accent"];

propTest("every theme keeps labels, buttons, focus and chart marks distinguishable", property(
  gen.constantFrom(...Object.keys(themes)), gen.constantFrom(...surfaces),
  (theme, surface) => {
    const token = (key: string) => tokenIn(themes[theme], key, theme);
    const contrast = (a: string, b: string) => contrastRatio(token(a), token(b));
    for (const ink of inks) expect(contrast(ink, surface), `${theme} ${ink}/${surface}`).toBeGreaterThanOrEqual(4.5);
    for (const button of ["accent", "accent-hover"]) expect(contrast("on-accent", button)).toBeGreaterThanOrEqual(4.5);
    expect(contrast("line-strong", "surface-strong")).toBeGreaterThanOrEqual(3);
    expect(contrast("accent", "canvas")).toBeGreaterThanOrEqual(3);
    expect(token("chart-daily")).toBe(theme === "light" ? "#2f4a6d" : "#96b6fc");
    for (const bg of ["surface", "surface-strong"]) expect(contrast("chart-daily", bg)).toBeGreaterThanOrEqual(4.5);
  }
));

const palette = {
  light: ["#1f6f68", "#b07d12", "#4a78a8", "#8a4f86", "#b8602a", "#7d68b3"],
  dark: ["#87a8e0", "#e3b576", "#cf8d68", "#b69de9", "#e3a5c4", "#aaaeb9"],
};
propTest("category colours stay distinct from direction and accent colours", property(
  gen.constantFrom("light", "dark"), gen.int({ min: 1, max: 6 }),
  (theme, index) => {
    const tokens = themes[theme];
    const colour = tokenIn(tokens, `chart-category-${index}`);
    expect(colour).toBe(palette[theme][index - 1]);
    expect(colour).not.toBe(tokens.accent);
    expect(Object.keys(tokens).filter(k => /^chart-category-\d+$/.test(k))).toHaveLength(6);
    const h = hueOf(colour);
    expect(h >= 15 && h <= 345 && (h < 75 || h > 160)).toBe(true);
    for (const bg of ["surface", "surface-strong"]) expect(contrastRatio(colour, tokens[bg])).toBeGreaterThanOrEqual(3);
    expect([tokens.income, tokens.expense, tokens["chart-category-other"]]).toEqual(theme === "light"
      ? ["#315b3f", "#8b4437", "#cfc9b6"] : ["#9ebcf2", "#ff9393", "#757a83"]);
  }
));

propTest("brand styles ship once and use licensed local fonts", property(
  gen.constantFrom("geist", "archivo"), (family) => {
    const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url));
    const entry = read("app/globals.css").toString();
    const names = entry.split("\n").filter(line => line.trim().startsWith("@import ")).map(line => line.split("/").pop()!.replaceAll('"', "").replaceAll(";", "").trim());
    expect(names.sort()).toEqual(readdirSync(new URL("../app/styles/", import.meta.url)).filter(f => f.endsWith(".css")).sort());
    const sizes = css.split("font-size:").slice(1).map(part => Number(part.split("px")[0])).filter(Number.isFinite);
    expect(sizes.length).toBeGreaterThan(0);
    expect(Math.min(...sizes)).toBeGreaterThanOrEqual(12);
    const path = `/fonts/${family}-latin-wght-normal.woff2`;
    const font = read(`public${path}`);
    expect(font.subarray(0, 4).toString()).toBe("wOF2");
    expect(font.length).toBeLessThan(80000);
    expect(css).toContain(path);
    expect(css.includes("fonts.googleapis.com") || css.includes("fonts.gstatic.com")).toBe(false);
    expect(read(`public/fonts/${family}-LICENSE.txt`).toString().toLowerCase()).toContain(`${family} project authors`);
  }
));

propTest("supported document types have human-readable labels", property(
  gen.constantFrom("RECEIPT", "PAYSLIP", "BANK_TRANSACTION_SCREENSHOT", "TRANSFER_PROOF", "EWALLET_SCREENSHOT", "BILL_OR_INVOICE", "TRANSACTION_HISTORY_SCREENSHOT", "WEALTH_OBSERVATION", "OTHER_FINANCIAL_DOCUMENT", "NON_FINANCIAL_OR_UNSUPPORTED"),
  type => {
    expect(documentTypeLabels[type]?.trim()).toBeTruthy();
    expect(documentTypeLabels[type]).not.toBe(type);
  }
));
