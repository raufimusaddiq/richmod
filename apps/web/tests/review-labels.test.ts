import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { web1ReviewTypesFromMigrations } from "./support/web1-fs.mjs";
import { reviewTypeCopy } from "../app/components/review/shared.js";

const types = web1ReviewTypesFromMigrations(new URL("../../../db/migrations/", import.meta.url).pathname);

propTest("every migration review type has an Indonesian label and explanation", property(gen.int({ min: 0, max: (types?.length || 1) - 1 }), (index) => {
  expect(types && types.length).toBeGreaterThanOrEqual(20);
  const type = types[index];
  const row = reviewTypeCopy[type];
  expect(row, type).toBeTruthy();
  expect(row[0], type).not.toContain("_");
  expect(row[1].length, type).toBeGreaterThan(20);
})
  .example([0])
  .example([types.length - 1]));
