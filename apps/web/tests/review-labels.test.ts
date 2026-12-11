import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { web1ReviewTypesFromMigrations } from "./support/web1-fs.mjs";
import { reviewTypeCopy } from "../app/components/review/shared.js";

const types = web1ReviewTypesFromMigrations(new URL("../../../db/migrations/", import.meta.url).pathname);

propTest("every database review type has an Indonesian label and explanation", property(gen.constant(0), () => {
  expect(types && types.length).toBeGreaterThanOrEqual(20);
  for (const type of types) {
    const row = reviewTypeCopy[type];
    expect(row).toBeTruthy();
    expect(row[0]).not.toContain("_");
    expect(row[1].length).toBeGreaterThan(20);
  }
}));

propTest("each migration review type is labelled in the shared copy table", property(gen.array(gen.constantFrom(...(types as string[])), { minLength: 1, maxLength: 4 }), (picked) => {
  for (const type of picked) {
    expect(reviewTypeCopy[type]).toBeTruthy();
    expect(reviewTypeCopy[type][0]).not.toContain("_");
    expect(reviewTypeCopy[type][1].length).toBeGreaterThan(20);
  }
}));
