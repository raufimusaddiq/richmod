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

const edges = web1WalkJs(root).flatMap(file => web1ImportSpecifiers(readFileSync(file, "utf8")).map(target => ({ file, target })));

propTest("every relative import in app/ resolves to a file", property(gen.int({ min: 0, max: edges.length - 1 }), (index) => {
  const { file, target } = edges[index];
  expect(edges.length, "imports checked").toBeGreaterThan(60);
  expect(web1Resolves(root, file, target), `${file.slice(root.length)} -> ${target}`).toBe(true);
})
  .example([0])
  .example([edges.length - 1]));

propTest("resolve verdicts agree for probe specifiers from ReviewCards.js", property(specifierGen, (specifier) => {
  const entry = join(root, "components", "ReviewCards.js");
  const result = web1Resolves(root, entry, specifier);
  expect(typeof result).toBe("boolean");
  if (specifier === "./CanonicalCard") expect(result).toBe(false);
  if (specifier === "./review/CanonicalCard") expect(result).toBe(true);
  if (specifier === "./nonexistent.js") expect(result).toBe(false);
})
  .example(["./review/CanonicalCard"]));
