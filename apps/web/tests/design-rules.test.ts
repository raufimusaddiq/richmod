import { expect } from "bun:test";
import { readFileSync, readdirSync } from "node:fs";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { globalCss } from "./source.mjs";
import { documentTypeLabels } from "../app/lib/labels.js";

const text = path => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");
const css = () => globalCss();

const contrast = hex => {
  const channel = value => {
    const c = value / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  const [r, g, b] = [1, 3, 5].map(index => parseInt(hex.slice(index, index + 2), 16));
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
};

const ratio = (a, b) => {
  const [high, low] = [contrast(a), contrast(b)].sort((left, right) => right - left);
  return (high + 0.05) / (low + 0.05);
};

const SURFACES = ["surface", "surface-strong", "canvas", "canvas-deep", "surface-muted", "income-soft", "expense-soft", "warning-soft", "danger-soft", "info-soft", "accent-soft", "pastel-peach", "pastel-mint"];
const TEXT_TOKENS = ["ink", "ink-soft", "muted", "faint", "income", "expense", "warning", "danger", "info", "accent"];

function token(source, name) {
  const match = source.match(new RegExp(`--${name}: (#[0-9a-f]{6});`));
  expect(match).not.toBeNull();
  return match[1];
}

propTest("every text colour clears WCAG AA 4.5:1 on every surface", property(gen.int({ min: 0, max: TEXT_TOKENS.length - 1 }), gen.int({ min: 0, max: SURFACES.length - 1 }), (textIndex, surfaceIndex) => {
  const source = css();
  const name = TEXT_TOKENS[textIndex];
  const surface = SURFACES[surfaceIndex];
  const value = ratio(token(source, name), token(source, surface));
  expect(value).toBeGreaterThanOrEqual(4.5);
}).example([0, 0]));


propTest("type scale is tokenised and no text renders below 12px", property(gen.constant(0), () => {
  const source = css();
  for (const tokenName of ["text-xs", "text-sm", "text-md", "text-base", "text-lg", "text-xl", "weight-semibold"]) {
    expect(source).toMatch(new RegExp(`--${tokenName}: `));
  }
  const sizes = [...source.matchAll(/font-size: ([0-9.]+)px/g)].map(match => Number(match[1]));
  expect(sizes.length).toBeGreaterThan(0);
  expect(Math.min(...sizes)).toBe(12);
}));

propTest("brand tokens exist and brand fonts are bundled", property(gen.constantFrom("canvas", "ink", "accent", "accent-hover", "income", "expense", "warning", "danger", "info", "chart-daily"), (name) => {
  expect(css()).toMatch(new RegExp(`--${name}: #[0-9a-f]{6};`));
}));

propTest("brand fonts are bundled and referenced", property(gen.constantFrom("fraunces", "inter"), (name) => {
  const source = css();
  const file = `${name}-latin.woff2`;
  expect(source).toMatch(new RegExp(`/fonts/${file}`));
  const font = readFileSync(new URL(`../public/fonts/${file}`, import.meta.url));
  expect(font.subarray(0, 4).toString()).toBe("wOF2");
  expect(font.length < 80000).toBe(true);
}));

propTest("bundled fonts carry their licence and no external font host is used", property(gen.constantFrom("The Fraunces Project Authors", "The Inter Project Authors"), (author) => {
  expect(text("public/fonts/OFL.txt")).toContain(author);
  expect(css()).not.toMatch(/fonts\.googleapis\.com|fonts\.gstatic\.com/);
}));

propTest("the stylesheet is an ordered list of balanced pieces", property(gen.constant(0), () => {
  const read = path => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");
  const entry = read("app/globals.css");
  const imports = [...entry.matchAll(/^@import "\.\/styles\/([^"]+\.css)";$/gm)].map(match => match[1]);
  expect(imports.length >= 10).toBe(true);
  const withoutComments = entry.replace(/\/\*[\s\S]*?\*\//g, "").split("\n").map(line => line.trim()).filter(Boolean);
  expect(withoutComments.every(line => line.startsWith("@import "))).toBe(true);
  expect(imports).toEqual([...imports].sort());
  expect(new Set(imports).size).toBe(imports.length);
  const onDisk = readdirSync(new URL("../app/styles/", import.meta.url)).filter(name => name.endsWith(".css")).sort();
  expect(imports).toEqual(onDisk);
  for (const name of imports) {
    const piece = read(`app/styles/${name}`).replace(/\/\*[\s\S]*?\*\//g, "").replace(/"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'/g, "");
    const opens = (piece.match(/\{/g) || []).length;
    const closes = (piece.match(/\}/g) || []).length;
    expect(opens).toBe(closes);
    expect(piece).not.toMatch(/@import/);
  }
  expect(read("app/styles/01-tokens-and-base.css")).toMatch(/:root \{/);
}));

propTest("every document type the worker can assign has an Indonesian label", property(gen.constant(0), () => {
  const processor = readFileSync(new URL("../../worker/internal/document/processor.go", import.meta.url), "utf8");
  const types = [...new Set(processor.match(/\b(?:RECEIPT|PAYSLIP|BANK_TRANSACTION_SCREENSHOT|TRANSFER_PROOF|EWALLET_SCREENSHOT|BILL_OR_INVOICE|TRANSACTION_HISTORY_SCREENSHOT|WEALTH_OBSERVATION|OTHER_FINANCIAL_DOCUMENT|NON_FINANCIAL_OR_UNSUPPORTED)\b/g))];
  expect(types.length).toBe(10);
  for (const type of types) expect(documentTypeLabels[type]).toBeTruthy();
}));

propTest("motion uses one scale and one reduced-motion guard", property(gen.constant(0), () => {
  const source = css();
  expect((source.match(/prefers-reduced-motion: reduce/g) || []).length).toBe(1);
  const motion = text("app/styles/15-motion.css");
  const guard = motion.indexOf("@media (prefers-reduced-motion: reduce)");
  expect(guard >= 0).toBe(true);
  expect(motion.slice(guard)).toMatch(/animation-duration: \.01ms !important/);
  expect(motion.slice(guard)).toMatch(/transition-duration: \.01ms !important/);
  for (const tokenName of ["motion-fast", "motion-base", "motion-slow", "ease-standard", "ease-out"]) {
    expect(source).toMatch(new RegExp(`--${tokenName}: `));
  }
  expect(motion.slice(0, guard)).not.toMatch(/\b\d*\.?\d+m?s\b/);
}));

propTest("stylesheet structure follows the entry import order for generated probes", property(gen.int({ min: 0, max: 14 }), (index) => {
  const entry = text("app/globals.css");
  const imports = [...entry.matchAll(/^@import "\.\/styles\/([^"]+\.css)";$/gm)].map(match => match[1]);
  const name = imports[index % imports.length];
  expect(name).toBeDefined();
  expect(name).toMatch(/^\d{2}-.+\.css$/);
}));

propTest("contrast ratio is symmetric and bounded below by one", property(gen.constantFrom(...TEXT_TOKENS), gen.constantFrom(...SURFACES), (textTokenName, surfaceTokenName) => {
  const source = css();
  const a = token(source, textTokenName);
  const b = token(source, surfaceTokenName);
  expect(ratio(a, b)).toBe(ratio(b, a));
  expect(ratio(a, b) >= 1).toBe(true);
  expect(ratio(a, a)).toBe(1);
}));
