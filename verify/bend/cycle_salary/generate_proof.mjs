import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const laws = readFileSync(join(here, "LAWS.bend"), "utf8");
const names = [...laws.matchAll(/^law ([A-Za-z0-9_]+):/gm)].map((m) => m[1]);

const out = [`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L
`];
for (const name of names) {
  out.push(`def L.${name}():\n  {==}\n`);
}
writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
console.log(`${names.length} laws`);
