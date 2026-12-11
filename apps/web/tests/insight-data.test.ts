import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { insightPeriod, pollInsight, selectCycleInsight } from "../app/lib/insightData.js";

const isoDay = (year, month, day) => `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
const addDays = (dateValue, days) => {
  const date = new Date(`${dateValue}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
};

const dateGen = gen.record({
  year: gen.int({ min: 2024, max: 2030 }),
  month: gen.int({ min: 1, max: 12 }),
  day: gen.int({ min: 1, max: 28 }),
});

const insightGen = gen.record({
  id: gen.string({ minLength: 1, maxLength: 6, charset: "alphanumeric" }),
  historical: gen.bool(),
  status: gen.constantFrom("SUCCEEDED", "PENDING", "FAILED"),
  kind: gen.constantFrom("CURRENT_CYCLE", "SALARY_CYCLE", "OTHER"),
  startOffset: gen.int({ min: -5, max: 5 }),
  endOffset: gen.int({ min: -5, max: 10 }),
  createdOffset: gen.int({ min: 0, max: 5 }),
});

function makeInsight(spec, base, cycleStart) {
  const metricsStart = addDays(cycleStart, spec.startOffset);
  const metricsEnd = base && !spec.endOffset && cycleStart ? cycleStart : addDays(cycleStart, spec.endOffset);
  return {
    id: spec.id || "insight",
    historical: spec.historical,
    status: spec.status,
    createdAt: `2026-09-${String(1 + spec.createdOffset).padStart(2, "0")}T00:00:00Z`,
    metrics: { period_kind: spec.kind, period_start: metricsStart, period_end: metricsEnd },
  };
}

propTest("cycle insight matches the active cycle, not array position", property(dateGen, insightGen, gen.int({ min: 0, max: 3 }), (value, spec, extraIndex) => {
  const cycleStart = isoDay(value.year, value.month, value.day);
  const measuredUntil = addDays(cycleStart, 7);
  const cycle = { start: cycleStart, measuredUntil, state: "CLOSED" };
  const match = makeInsight({ ...spec, historical: false, kind: "CURRENT_CYCLE", startOffset: 0, endOffset: 7 }, true, cycleStart);
  match.id = "current";
  const selected = selectCycleInsight([match], cycle);
  expect(selected?.id).toBe("current");
  expect(selectCycleInsight([], cycle)).toBeNull();
  expect(selectCycleInsight([match], { cycleStart })?.id).toBe("current");
  const extras = [0, 1, 2].slice(0, extraIndex).map(index => ({ ...match, id: `old-${index}`, createdAt: "2026-01-01T00:00:00Z", metrics: { ...match.metrics, period_start: addDays(cycleStart, -30), period_end: addDays(cycleStart, -1) } }));
  expect(selectCycleInsight([...extras, match], cycle)?.id).toBe("current");
}).example([{ year: 2026, month: 8, day: 25 }, { id: "x", historical: false, status: "PENDING", kind: "CURRENT_CYCLE", startOffset: 0, endOffset: 7, createdOffset: 0 }, 1]));

propTest("cycle insight pins the original active-cycle case", property(gen.constant(0), () => {
  const insight = selectCycleInsight([
    { id: "old", status: "SUCCEEDED", createdAt: "2026-08-29T10:00:00Z", metrics: { period_kind: "CURRENT_CYCLE", period_start: "2026-07-25" } },
    { id: "current", status: "PENDING", createdAt: "2026-08-29T09:00:00Z", metrics: { period_kind: "CURRENT_CYCLE", period_start: "2026-08-25" } },
  ], { cycleStart: "2026-08-25" });
  expect(insight?.id).toBe("current");
  expect(selectCycleInsight([], { cycleStart: "2026-08-25" })).toBeNull();
}));

propTest("closed commentary cutoff must match current facts, including during polling", property(gen.constant(0), async () => {
  const cycle = { start: "2026-09-25", measuredUntil: "2026-10-02", state: "CLOSED" };
  const old = { id: "old", historical: false, status: "SUCCEEDED", metrics: { period_kind: "CURRENT_CYCLE", period_start: cycle.start, period_end: "2026-09-26" } };
  const fresh = { ...old, id: "fresh", metrics: { ...old.metrics, period_end: cycle.measuredUntil } };
  expect(selectCycleInsight([old], cycle)).toBeNull();
  expect(selectCycleInsight([fresh, old], cycle)?.id).toBe("fresh");
  let rendered = false;
  await expect(pollInsight({ insightId: old.id, cycle, load: async () => [old], onUpdate: () => { rendered = true; } })).rejects.toThrow(/insight cutoff mismatch/);
  expect(rendered).toBe(false);
  await expect(pollInsight({ insightId: old.id, cycle, load: async () => [{ ...old, status: "PENDING" }] })).rejects.toThrow(/insight cutoff mismatch/);
}));

propTest("active commentary retains a dated earlier snapshot, never future or malformed cutoffs", property(dateGen, gen.int({ min: -3, max: 10 }), (value, endOffset) => {
  const cycleStart = isoDay(value.year, value.month, value.day);
  const measuredUntil = addDays(cycleStart, 7);
  const cycle = { start: cycleStart, measuredUntil, state: "ACTIVE" };
  const end = addDays(cycleStart, endOffset);
  const insight = { id: "old", historical: false, status: "SUCCEEDED", metrics: { period_kind: "CURRENT_CYCLE", period_start: cycleStart, period_end: end } };
  const selected = selectCycleInsight([insight], cycle);
  if (endOffset > 0 && endOffset <= 7) expect(selected?.id).toBe("old");
  else expect(selected).toBeNull();
  expect(insightPeriod(insight)).toEqual({ start: cycleStart, measuredUntil: end });
}).example([{ year: 2026, month: 9, day: 25 }, 6]));

propTest("active commentary pins invalid ends and historical or wrong-start insights", property(gen.constant(0), async () => {
  const cycle = { start: "2026-09-25", measuredUntil: "2026-10-02", state: "ACTIVE" };
  const old = { id: "old", historical: false, status: "SUCCEEDED", metrics: { period_kind: "CURRENT_CYCLE", period_start: cycle.start, period_end: "2026-10-01" } };
  expect(selectCycleInsight([old], cycle)?.id).toBe("old");
  expect(insightPeriod(old)).toEqual({ start: cycle.start, measuredUntil: "2026-10-01" });
  expect((await pollInsight({ insightId: old.id, cycle, load: async () => [old] })).id).toBe("old");
  for (const end of [undefined, "bad", "2026-09-31", "2026-10-03", cycle.start]) {
    expect(selectCycleInsight([{ ...old, metrics: { ...old.metrics, period_end: end } }], cycle)).toBeNull();
  }
  expect(selectCycleInsight([{ ...old, historical: true }], cycle)).toBeNull();
  expect(selectCycleInsight([{ ...old, metrics: { ...old.metrics, period_start: "2026-08-25" } }], cycle)).toBeNull();
  expect(insightPeriod({ metrics: JSON.stringify({ period_start: "2026-09-25", period_end: "2026-10-01" }) })).toEqual({ start: "2026-09-25", measuredUntil: "2026-10-01" });
  expect(insightPeriod({ metrics: "not-json" }).start).toBeUndefined();
  expect(insightPeriod(null).start).toBeUndefined();
}));

propTest("closed-cycle commentary shares cycle binding but excludes historical advice", property(gen.constant(0), () => {
  const cycle = { start: "2026-08-26" };
  const legacy = { id: "legacy", historical: true, createdAt: "2026-09-06T12:00:00Z", metrics: { period_kind: "SALARY_CYCLE", period_start: cycle.start } };
  const current = { id: "current", historical: false, status: "SUCCEEDED", createdAt: "2026-09-05T12:00:00Z", metrics: { period_kind: "SALARY_CYCLE", period_start: cycle.start } };
  expect(selectCycleInsight([legacy, current], cycle)?.id).toBe("current");
  expect(selectCycleInsight([legacy], cycle)).toBeNull();
}));

propTest("selectCycleInsight picks the newest matching insight", property(gen.array(gen.int({ min: 1, max: 28 }), { maxLength: 5 }), (days) => {
  const cycle = { start: "2026-08-25" };
  const items = days.map((day, index) => ({
    id: `i-${index}`,
    historical: false,
    status: "SUCCEEDED",
    createdAt: `2026-09-${String(day).padStart(2, "0")}T00:00:00Z`,
    metrics: { period_kind: "CURRENT_CYCLE", period_start: cycle.start },
  }));
  const selected = selectCycleInsight(items, cycle);
  if (items.length === 0) expect(selected).toBeNull();
  else expect(selected?.createdAt).toBe(items.reduce((best, item) => item.createdAt > best.createdAt ? item : best).createdAt);
}));

propTest("polling stops on success and failure", property(gen.constant(0), async () => {
  let calls = 0;
  const succeeded = await pollInsight({ insightId: "current", attempts: 3, wait: async () => {}, load: async () => { calls += 1; return [{ id: "current", status: calls === 2 ? "SUCCEEDED" : "PENDING" }]; } });
  expect(succeeded.status).toBe("SUCCEEDED");
  expect(calls).toBe(2);
  calls = 0;
  const failed = await pollInsight({ insightId: "current", load: async () => { calls += 1; return [{ id: "current", status: "FAILED" }]; } });
  expect(failed.status).toBe("FAILED");
  expect(calls).toBe(1);
}));

propTest("polling returns the first terminal status within the attempt budget", property(gen.int({ min: 1, max: 5 }), gen.constantFrom("SUCCEEDED", "FAILED"), async (terminalAt, terminalStatus) => {
  let calls = 0;
  const result = await pollInsight({
    insightId: "current",
    attempts: 6,
    wait: async () => {},
    load: async () => { calls += 1; return [{ id: "current", status: calls >= terminalAt ? terminalStatus : "PENDING" }]; },
  });
  expect(result.status).toBe(terminalStatus);
  expect(calls).toBe(terminalAt);
}));

propTest("default polling covers three worker attempts without increasing request frequency", property(gen.constant(0), async () => {
  let calls = 0;
  const delays = [];
  const result = await pollInsight({ insightId: "current", wait: async milliseconds => delays.push(milliseconds), load: async () => [{ id: "current", status: ++calls === 90 ? "SUCCEEDED" : "PENDING" }] });
  expect(result.status).toBe("SUCCEEDED");
  expect(calls).toBe(90);
  expect(delays.length).toBe(89);
  expect(delays.every(delay => delay === 5000)).toBe(true);
  expect(delays.reduce((sum, delay) => sum + delay, 0) >= 3 * 125000 + 6000).toBe(true);
}));

propTest("polling is bounded and honors cancellation", property(gen.constantFrom(1, 2, 3), async (attempts) => {
  let calls = 0;
  await expect(pollInsight({ insightId: "missing", attempts, wait: async () => {}, load: async () => { calls += 1; return []; } })).rejects.toThrow(/insight polling timeout/);
  expect(calls).toBe(attempts);
  const controller = new AbortController();
  controller.abort();
  await expect(pollInsight({ insightId: "missing", signal: controller.signal, load: async () => [] })).rejects.toThrow();
  let aborted = false;
  try {
    await pollInsight({ insightId: "missing", signal: controller.signal, load: async () => [] });
  } catch (error) {
    aborted = error.name === "AbortError";
  }
  expect(aborted).toBe(true);
}));

propTest("polling notifies updates only for the requested insight", property(gen.constant(0), async () => {
  const seen = [];
  const result = await pollInsight({
    insightId: "wanted",
    attempts: 2,
    wait: async () => {},
    load: async () => [{ id: "other", status: "SUCCEEDED" }, { id: "wanted", status: "SUCCEEDED" }],
    onUpdate: item => seen.push(item.id),
  });
  expect(result.id).toBe("wanted");
  expect(seen).toEqual(["wanted"]);
}));
