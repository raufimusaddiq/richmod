import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

export function globalCss() {
  const entry = new URL("../app/globals.css", import.meta.url);
  return readFileSync(entry, "utf8").replace(/^@import\s+"([^"]+)";\s*$/gm, (_, path) => readFileSync(new URL(path, entry), "utf8"));
}

export function blockOf(source, selector) {
  const start = source.indexOf(selector);
  assert.ok(start >= 0, `${selector} block exists`);
  const open = source.indexOf("{", start);
  let depth = 0;
  for (let i = open; i < source.length; i += 1) {
    if (source[i] === "{") depth += 1;
    else if (source[i] === "}" && (depth -= 1) === 0) return source.slice(open + 1, i);
  }
  assert.fail(`${selector} block never closes`);
}

export function tokensOf(block) {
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

export function themesOf(source) {
  const light = tokensOf(blockOf(source, ":root {"));
  const dark = { ...light, ...tokensOf(blockOf(source, ':root:not([data-theme="light"]) {')) };
  const login = { ...dark, ...tokensOf(blockOf(source, ".login-shell, .auth-page, .public-legal")) };
  const publicTheme = { ...light, ...tokensOf(blockOf(source, 'html[data-public-theme="dark"][data-theme="dark"] {')) };
  return { light, dark, login, publicTheme };
}

export function tokenIn(tokens, name, theme = "theme") {
  assert.ok(tokens[name], `${theme} theme defines --${name}`);
  return tokens[name];
}

function channel(hex, index) {
  return parseInt(hex.slice(1 + index * 2, 3 + index * 2), 16) / 255;
}

export function luminance(hex) {
  const rgb = [0, 1, 2].map(index => channel(hex, index)).map(value => value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
  return 0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2];
}

export function contrastRatio(a, b) {
  const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (high + 0.05) / (low + 0.05);
}

export function hueOf(hex) {
  const [r, g, b] = [0, 1, 2].map(index => channel(hex, index));
  const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
  if (d === 0) return 0;
  const raw = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return (raw * 60 + 360) % 360;
}
