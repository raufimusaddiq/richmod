import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import test from "node:test";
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

const hueOf = hex => {
  const [r, g, b] = [1, 3, 5].map(index => parseInt(hex.slice(index, index + 2), 16) / 255);
  const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
  if (d === 0) return 0;
  const raw = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return (raw * 60 + 360) % 360;
};

const blockOf = (source, selector) => {
  const start = source.indexOf(selector);
  assert.ok(start >= 0, `${selector} block exists`);
  const open = source.indexOf("{", start);
  let depth = 0;
  for (let i = open; i < source.length; i += 1) {
    if (source[i] === "{") depth += 1;
    else if (source[i] === "}" && (depth -= 1) === 0) return source.slice(open + 1, i);
  }
  assert.fail(`${selector} block never closes`);
};

const tokensOf = block => {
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
};

const themesOf = source => {
  const light = tokensOf(blockOf(source, ":root {"));
  const dark = { ...light, ...tokensOf(blockOf(source, ':root:not([data-theme="light"]) {')) };
  const login = { ...dark, ...tokensOf(blockOf(source, ".login-shell, .auth-page, .public-legal")) };
  return { light, dark, login };
};

test("every text colour clears WCAG AA 4.5:1 on every surface in light, dark, and login themes", () => {
  const source = css();
  const themes = themesOf(source);
  const surfaces = ["surface", "surface-strong", "canvas", "canvas-deep", "surface-muted", "income-soft", "expense-soft", "warning-soft", "danger-soft", "info-soft", "accent-soft", "pastel-peach", "pastel-mint"];
  const dailyByTheme = { light: "#2f4a6d", dark: "#96b6fc", login: "#96b6fc" };
  for (const [theme, tokenValue] of Object.entries(themes)) {
    const token = name => {
      assert.ok(tokenValue[name], `${theme} theme defines --${name}`);
      return tokenValue[name];
    };
    for (const name of ["ink", "ink-soft", "muted", "faint", "income", "expense", "warning", "danger", "info", "accent"]) {
      for (const surface of surfaces) {
        const value = ratio(token(name), token(surface));
        assert.ok(value >= 4.5, `${theme} --${name} on --${surface} is ${value.toFixed(2)}:1`);
      }
    }
    assert.ok(ratio(token("on-accent"), token("accent")) >= 4.5, `${theme} primary button label remains readable`);
    assert.ok(ratio(token("on-accent"), token("accent-hover")) >= 4.5, `${theme} primary button hover label remains readable`);
    assert.ok(ratio(token("line-strong"), token("surface-strong")) >= 3, `${theme} input outlines remain visible`);
    assert.ok(ratio(token("accent"), token("canvas")) >= 3, `${theme} keyboard focus remains visible`);
    const categoryHexes = new Set();
    for (let index = 1; index <= 6; index++) {
      const hex = token(`chart-category-${index}`);
      categoryHexes.add(hex);
      assert.ok(ratio(hex, token("surface")) >= 3, `${theme} chart-category-${index} clears 3:1 on surface`);
      assert.ok(ratio(hex, token("surface-strong")) >= 3, `${theme} chart-category-${index} clears 3:1 on surface-strong`);
      const h = hueOf(hex);
      assert.ok(!(h < 15 || h > 345), `${theme} chart-category-${index} is not red (${h.toFixed(0)}°)`);
      assert.ok(!(h >= 75 && h <= 160), `${theme} chart-category-${index} is not green (${h.toFixed(0)}°)`);
    }
    assert.equal(categoryHexes.size, 6, `${theme} all six category tokens are distinct`);
    const dailyHex = token("chart-daily");
    assert.equal(dailyHex, dailyByTheme[theme], `${theme} daily spending bars use its single slate token`);
    assert.ok(ratio(dailyHex, token("surface")) >= 4.5, `${theme} chart-daily clears 4.5:1 on surface (${ratio(dailyHex, token("surface")).toFixed(2)}:1)`);
    assert.ok(ratio(dailyHex, token("surface-strong")) >= 4.5, `${theme} chart-daily clears 4.5:1 on surface-strong`);
    const dailyHue = hueOf(dailyHex);
    assert.ok(!(dailyHue < 15 || dailyHue > 345), `${theme} chart-daily is not red (${dailyHue.toFixed(0)}°)`);
    assert.ok(!(dailyHue >= 75 && dailyHue <= 175), `${theme} chart-daily is not green or teal (${dailyHue.toFixed(0)}°)`);
    assert.notEqual(dailyHex, token("accent"), `${theme} chart-daily does not reuse accent`);
    assert.ok(!categoryHexes.has(dailyHex), `${theme} chart-daily is distinct from the six category tokens`);
  }
  assert.equal(themes.light["chart-category-7"], undefined, "tokens 7 and 8 are removed");
  assert.equal(themes.light["chart-category-8"], undefined, "tokens 7 and 8 are removed");
  assert.ok(themes.light["chart-category-other"], "Kategori lain sand token exists");
});

test("type scale is tokenised and no text renders below 12px", () => {
  const source = css();
  for (const token of ["text-xs", "text-sm", "text-md", "text-base", "text-lg", "text-xl", "weight-semibold"]) assert.match(source, new RegExp(`--${token}: `));
  const sizes = [...source.matchAll(/font-size: ([0-9.]+)px/g)].map(match => Number(match[1]));
  assert.ok(sizes.length > 0);
  assert.equal(Math.min(...sizes), 12, "micro type below 12px is not allowed");
});

test("brand tokens exist and brand fonts are bundled", () => {
  const source = css();
  const themes = themesOf(source);
  for (const name of ["canvas", "ink", "accent", "accent-hover", "income", "expense", "warning", "danger", "info", "chart-daily"]) {
    assert.match(themes.light[name] ?? "", /^#[0-9a-f]{6}$/, `missing hex token --${name}`);
    assert.match(themes.dark[name] ?? "", /^#[0-9a-f]{6}$/, `dark theme missing hex token --${name}`);
  }
  const fonts = {
    geist: { file: "geist-latin-wght-normal.woff2", licence: "geist-LICENSE.txt", author: "The Geist Project Authors" },
    archivo: { file: "archivo-latin-wght-normal.woff2", licence: "archivo-LICENSE.txt", author: "The Archivo Project Authors" },
  };
  for (const { file, licence, author } of Object.values(fonts)) {
    assert.match(source, new RegExp(`/fonts/${file.replaceAll(".", "\\.")}`));
    const font = readFileSync(new URL(`../public/fonts/${file}`, import.meta.url));
    assert.equal(font.subarray(0, 4).toString(), "wOF2");
    assert.ok(font.length < 80000, "Latin subsets remain small");
    assert.match(text(`public/fonts/${licence}`), new RegExp(author.replaceAll(" ", "\\s+")));
  }
  assert.doesNotMatch(source, /fonts\.googleapis\.com|fonts\.gstatic\.com/);
  assert.doesNotMatch(source, /\/fonts\/(?:fraunces|inter)-latin\.woff2/, "retired brand fonts are not referenced");
});

test("the stylesheet is an ordered list of balanced pieces", () => {
  const read = path => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");
  const entry = read("app/globals.css");
  const imports = [...entry.matchAll(/^@import "\.\/styles\/([^"]+\.css)";$/gm)].map(match => match[1]);
  assert.ok(imports.length >= 10, "globals.css imports its pieces");
  const withoutComments = entry.replace(/\/\*[\s\S]*?\*\//g, "").split("\n").map(line => line.trim()).filter(Boolean);
  assert.ok(withoutComments.every(line => line.startsWith("@import ")), "globals.css contains only @import lines, so the cascade is the import order");
  assert.deepEqual(imports, [...imports].sort(), "pieces are imported in numeric order");
  assert.equal(new Set(imports).size, imports.length, "no piece is imported twice");
  const onDisk = readdirSync(new URL("../app/styles/", import.meta.url)).filter(name => name.endsWith(".css")).sort();
  assert.deepEqual(imports, onDisk, "every piece on disk is imported and every import exists");
  for (const name of imports) {
    const piece = read(`app/styles/${name}`).replace(/\/\*[\s\S]*?\*\//g, "").replace(/"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'/g, "");
    const opens = (piece.match(/\{/g) || []).length;
    const closes = (piece.match(/\}/g) || []).length;
    assert.equal(opens, closes, `${name} has balanced braces, so it ends outside any rule`);
    assert.doesNotMatch(piece, /@import/, `${name} does not import other files`);
  }
  assert.match(read("app/styles/01-tokens-and-base.css"), /:root \{/, "design tokens live in the first piece");
});

const appSources = dir => readdirSync(new URL(`../${dir}/`, import.meta.url), { withFileTypes: true })
  .flatMap(entry => entry.isDirectory() ? appSources(`${dir}/${entry.name}`) : entry.name.endsWith(".js") ? [`${dir}/${entry.name}`] : []);

test("every document type the worker can assign has an Indonesian label", () => {
  const processor = readFileSync(new URL("../../worker/internal/document/processor.go", import.meta.url), "utf8");
  const types = [...new Set(processor.match(/\b(?:RECEIPT|PAYSLIP|BANK_TRANSACTION_SCREENSHOT|TRANSFER_PROOF|EWALLET_SCREENSHOT|BILL_OR_INVOICE|TRANSACTION_HISTORY_SCREENSHOT|WEALTH_OBSERVATION|OTHER_FINANCIAL_DOCUMENT|NON_FINANCIAL_OR_UNSUPPORTED)\b/g))];
  assert.equal(types.length, 10);
  for (const type of types) assert.ok(documentTypeLabels[type], `${type} has no label`);
});

test("motion uses one scale and one reduced-motion guard", () => {
  const source = css();
  assert.equal((source.match(/prefers-reduced-motion: reduce/g) || []).length, 1, "the reduce guard is declared exactly once");
  const motion = text("app/styles/15-motion.css");
  const guard = motion.indexOf("@media (prefers-reduced-motion: reduce)");
  assert.ok(guard >= 0, "the motion piece owns the guard");
  assert.match(motion.slice(guard), /animation-duration: \.01ms !important/);
  assert.match(motion.slice(guard), /transition-duration: \.01ms !important/);
  for (const token of ["motion-fast", "motion-base", "motion-slow", "ease-standard", "ease-out"]) assert.match(source, new RegExp(`--${token}: `), `--${token} is missing from the scale`);
  assert.doesNotMatch(motion.slice(0, guard), /\b\d*\.?\d+m?s\b/, "motion rules must not hard-code a duration");
});
