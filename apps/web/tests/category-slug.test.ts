import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { categorySlug, uniqueCategorySlug } from "../app/lib/slug.js";

const nameChunk = gen.oneOf(
  gen.constant("Belanja"),
  gen.constant("Rumah"),
  gen.constant("Makan"),
  gen.constant("Café"),
  gen.constant("50%"),
  gen.constant("—"),
  gen.constant("🍜"),
  gen.constant("  "),
  gen.constant("Diskon!"),
  gen.constant("a1"),
  gen.constant("Susu"),
);
const nameGen = gen.stringOf(nameChunk, { maxLength: 6 }).map(text => text || "x");

propTest("categorySlug is lowercase ASCII hyphenated, idempotent and empty only without letters or digits", property(nameGen, (name) => {
  const slug = categorySlug(name);
  expect(slug === "").toBe(!/[A-Za-z0-9\u00C0-\u024F]/.test(String(name || "")));
  expect(/^[a-z0-9-]*$/.test(slug)).toBe(true);
  expect(slug.includes("--")).toBe(false);
  expect(slug.startsWith("-") || slug.endsWith("-")).toBe(false);
  expect(categorySlug(slug)).toBe(slug);
})
  .example(["Belanja Rumah"])
  .example(["  Makan  "])
  .example(["Café & Resto"])
  .example(["Kopi—Susu"])
  .example(["50% Diskon!"])
  .example([""])
  .example(["🍜"]));


const takenGen = gen.array(gen.oneOf(
  gen.constant("makan"),
  gen.constant("makan-2"),
  gen.constant("makan-3"),
  gen.constant("kategori"),
  gen.constant("kategori-2"),
  gen.constant("lainnya"),
), { maxLength: 6 });

propTest("uniqueCategorySlug picks the base or the smallest free numbered suffix", property(nameGen, takenGen, (name, taken) => {
  const result = uniqueCategorySlug(name, taken);
  const base = categorySlug(name) || "kategori";
  expect(taken.includes(result)).toBe(false);
  expect(result === base || /^.+-\d+$/.test(result)).toBe(true);
  if (!taken.includes(base)) {
    expect(result).toBe(base);
  } else {
    let suffix = 2;
    while (taken.includes(`${base}-${suffix}`)) suffix += 1;
    expect(result).toBe(`${base}-${suffix}`);
  }
})
  .example(["Makan", []])
  .example(["Makan", ["makan"]])
  .example(["Makan", ["makan", "makan-2"]])
  .example(["🍜", []]));

