import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { mergeFreshDocuments } from "../app/lib/documentPaging.js";

const rowGen = gen.record({
  id: gen.string({ minLength: 1, maxLength: 3, charset: "alphanumeric" }),
  createdAt: gen.constantFrom("2026-11-14T10:00:00Z", "2026-11-15T10:00:00Z", "2026-11-15T11:00:00Z"),
});

function oracleMerge(fresh, current) {
  const freshIds = new Set(fresh.map(row => row.id));
  return [...fresh, ...current.filter(row => !freshIds.has(row.id))];
}

propTest("mergeFreshDocuments keeps fresh rows first and drops current rows already fresh", property(gen.array(rowGen, { maxLength: 6 }), gen.array(rowGen, { maxLength: 6 }), (fresh, current) => {
  const merged = mergeFreshDocuments(fresh, current);
  expect(merged).toEqual(oracleMerge(fresh, current));
  expect(merged.slice(0, fresh.length)).toEqual(fresh);
  const freshIds = new Set(fresh.map(row => row.id));
  expect(merged.slice(fresh.length).every(row => !freshIds.has(row.id))).toBe(true);
  expect(merged.every(row => fresh.includes(row) || current.includes(row))).toBe(true);
}));

propTest("mergeFreshDocuments a boundary-tied row survives a refresh", property(gen.constant(0), () => {
  const at = "2026-11-15T10:00:00Z";
  const fresh = [{ id: "c", createdAt: "2026-11-15T11:00:00Z" }, { id: "b", createdAt: at }];
  const current = [{ id: "b", createdAt: at }, { id: "a", createdAt: at }, { id: "z", createdAt: "2026-11-14T10:00:00Z" }];
  expect(mergeFreshDocuments(fresh, current).map(row => row.id)).toEqual(["c", "b", "a", "z"]);
  const page = [{ id: "a" }, { id: "b" }];
  expect(mergeFreshDocuments(page, page)).toEqual(page);
}));
