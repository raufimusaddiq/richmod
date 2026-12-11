import { expect } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { web1ImportSpecifiers, web1Resolves, web1WalkJs } from "./support/web1-fs.mjs";

const root = fileURLToPath(new URL("../app/", import.meta.url));

const specifierGen = gen.oneOf(
  gen.constant("./CanonicalCard"),
  gen.constant("./review/CanonicalCard"),
  gen.constant("./nonexistent.js"),
  gen.constant("../lib/slug.js"),
  gen.constant("./format"),
  gen.constant("./index.js"),
);

propTest("every relative import in app/ resolves to a file", property(gen.constant(0), () => {
  let checked = 0;
  const broken = [];
  for (const file of web1WalkJs(root)) {
    const source = readFileSync(file, "utf8");
    for (const target of web1ImportSpecifiers(source)) {
      checked += 1;
      if (!web1Resolves(root, file, target)) broken.push(`${file.slice(root.length)} -> ${target}`);
    }
  }
  expect(checked).toBeGreaterThan(60);
  expect(broken).toEqual([]);
}));

propTest("resolve verdicts agree for probe specifiers from ReviewCards.js", property(specifierGen, (specifier) => {
  const entry = join(root, "components", "ReviewCards.js");
  const result = web1Resolves(root, entry, specifier);
  expect(typeof result).toBe("boolean");
  if (specifier === "./CanonicalCard") expect(result).toBe(false);
  if (specifier === "./review/CanonicalCard") expect(result).toBe(true);
  if (specifier === "./nonexistent.js") expect(result).toBe(false);
})
  .example(["./CanonicalCard"])
  .example(["./review/CanonicalCard"]));

propTest("the import check would catch the review-card mistake", property(gen.constant(0), () => {
  const entry = join(root, "components", "ReviewCards.js");
  expect(web1Resolves(root, entry, "./CanonicalCard")).toBe(false);
  expect(web1Resolves(root, entry, "./review/CanonicalCard")).toBe(true);
}));
