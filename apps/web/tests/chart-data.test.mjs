import assert from "node:assert/strict";
import test from "node:test";
import { dayLabel, elapsedDaily } from "../app/lib/chartData.js";

test("elapsedDaily hides future cycle dates but preserves older API responses", () => {
  const daily = Array.from({ length: 31 }, (_, index) => ({ period: `2026-08-${String(index + 1).padStart(2, "0")}` }));
  assert.deepEqual(elapsedDaily(daily, 6), daily.slice(0, 6));
  assert.deepEqual(elapsedDaily(daily, 0), []);
  assert.deepEqual(elapsedDaily(daily), daily);
});

test("dayLabel includes the complete Indonesian date", () => {
  assert.match(dayLabel("2026-08-29"), /2026/);
  assert.equal(dayLabel(null), "");
});

