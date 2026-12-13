import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join } from "node:path";

export function web1WalkJs(root) {
  return readdirSync(root).flatMap(name => {
    const path = join(root, name);
    return statSync(path).isDirectory() ? web1WalkJs(path) : path.endsWith(".js") ? [path] : [];
  });
}

const GENERATED = new Set(["lib/buildId.generated.js"]);

export function web1Resolves(root, from, specifier) {
  const base = join(dirname(from), specifier);
  const rel = (candidate) => candidate.startsWith(root) ? candidate.slice(root.length).replace(/\\/g, "/") : candidate;
  return [base, `${base}.js`, join(base, "index.js"), `${base}.css`].some(candidate => GENERATED.has(rel(candidate)) || (existsSync(candidate) && statSync(candidate).isFile()));
}

export function web1ImportSpecifiers(source) {
  const specifier = /(?:import|export)\s[^"'`]*?from\s*["'](\.{1,2}\/[^"']+)["']|import\s*["'](\.{1,2}\/[^"']+)["']|import\(\s*["'](\.{1,2}\/[^"']+)["']\s*\)/g;
  return [...source.matchAll(specifier)].map(match => match[1] || match[2] || match[3]);
}

export function web1ReviewTypesFromMigrations(dir) {
  const files = readdirSync(dir).filter(name => name.endsWith(".sql")).sort();
  let types = null;
  for (const name of files) {
    const up = readFileSync(join(dir, name), "utf8").split("-- +goose Down")[0];
    const match = up.match(/ADD CONSTRAINT review_item_review_type_check CHECK \(review_type IN \(([^)]*)\)\)/s);
    if (match) types = [...match[1].matchAll(/'([A-Z_]+)'/g)].map(entry => entry[1]);
  }
  return types;
}
