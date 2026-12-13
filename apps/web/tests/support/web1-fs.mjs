import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

export function web1ReviewTypesFromMigrations(dir) {
  const files = readdirSync(dir).filter(name => name.endsWith(".sql")).sort();
  let types = null;
  for (const file of files) {
    const up = readFileSync(join(dir, file), "utf8").split("-- +goose Down")[0];
    const match = up.match(/ADD CONSTRAINT review_item_review_type_check CHECK \(review_type IN \(([^)]*)\)\)/s);
    if (match) types = [...match[1].matchAll(/'([A-Z_]+)'/g)].map(entry => entry[1]);
  }
  return types;
}