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

function slugOracle(name: string): string {
  return String(name || "")
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

propTest("categorySlug is lowercase ASCII hyphenated and matches the slug oracle", property(nameGen, (name) => {
  const slug = categorySlug(name);
  expect(slug).toBe(slugOracle(name));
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

propTest("categorySlug pins the original cases", property(gen.constant(0), () => {
  expect(categorySlug("Belanja Rumah")).toBe("belanja-rumah");
  expect(categorySlug("  Makan  ")).toBe("makan");
  expect(categorySlug("Café & Resto")).toBe("cafe-resto");
  expect(categorySlug("Kopi—Susu")).toBe("kopi-susu");
  expect(categorySlug("50% Diskon!")).toBe("50-diskon");
  expect(categorySlug("")).toBe("");
  expect(categorySlug("🍜")).toBe("");
}));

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
  const base = slugOracle(name) || "kategori";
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

propTest("uniqueCategorySlug pins the original cases", property(gen.constant(0), () => {
  expect(uniqueCategorySlug("Makan", [])).toBe("makan");
  expect(uniqueCategorySlug("Makan", ["makan"])).toBe("makan-2");
  expect(uniqueCategorySlug("Makan", ["makan", "makan-2"])).toBe("makan-3");
  expect(uniqueCategorySlug("🍜", [])).toBe("kategori");
}));
