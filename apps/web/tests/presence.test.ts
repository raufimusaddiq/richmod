import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { EXIT_LIMIT_MS, initialPresence, nextPresence, whenSettled } from "../app/components/presenceState.js";

const eventGen = gen.constantFrom("show", "hide", "settled", "other");
const phaseGen = gen.constantFrom("open", "leaving", "gone");

propTest("nextPresence follows the hide, settle and reopen rules for every phase", property(phaseGen, gen.int({ min: 0, max: 5 }), eventGen, (phase, generation, event) => {
  const state = { phase, generation };
  const result = nextPresence(state, event);
  expect(["open", "leaving", "gone"]).toContain(result.phase);
  expect(result.generation, "generation-never-goes-back").toBeGreaterThanOrEqual(generation);
  expect(result.generation, "only-a-reopen-after-leaving-restarts").toBe(generation + (event === "show" && phase === "leaving" ? 1 : 0));
  if (event === "other") expect(result, "unknown-events-are-ignored").toBe(state);
  if (event === "hide") {
    expect(result.phase, "only-an-open-panel-can-leave").toBe(phase === "open" ? "leaving" : phase);
    if (phase === "open") expect(result.generation, "leaving-keeps-the-generation").toBe(generation);
  }
  if (event === "settled") expect(result.phase, "only-a-leaving-panel-finishes").toBe(phase === "leaving" ? "gone" : phase);
  if (event === "show") {
    expect(result.phase, "showing-any-not-open-panel-opens-it").toBe("open");
    if (phase === "open") expect(result, "showing-an-open-panel-changes-nothing").toBe(state);
  }
  expect(nextPresence(state, event), "same-state-same-event-same-answer").toEqual(result);
}));

propTest("initialPresence opens only when shown", property(gen.bool(), (show) => {
  expect(initialPresence(show)).toEqual({ phase: show ? "open" : "gone", generation: 0 });
}));


const flush = () => new Promise<void>(resolve => setImmediate(resolve));

propTest("whenSettled calls back at once when nothing is animating", property(gen.constantFrom("empty-list", "no-getAnimations"), async (shape) => {
  const element = shape === "empty-list" ? { getAnimations: () => [] } : {};
  let done = 0;
  whenSettled(element, () => { done += 1; });
  expect(done).toBe(1);
  await flush();
  expect(done).toBe(1);
}));

propTest("whenSettled waits for every animation and ignores later settles", property(gen.int({ min: 1, max: 4 }), async (count) => {
  let resolveFirst: (value?: unknown) => void = () => {};
  let rejectSecond: (error: unknown) => void = () => {};
  const animations = Array.from({ length: count }, (_, index) => ({
    finished: new Promise<unknown>((resolve, reject) => {
      if (index === 0) resolveFirst = resolve;
      else if (index === 1) rejectSecond = reject;
      else resolve(undefined);
    }),
  }));
  let done = 0;
  const cancel = whenSettled({ getAnimations: () => animations }, () => { done += 1; });
  resolveFirst(undefined);
  await flush();
  if (count > 1) expect(done).toBe(0);
  else expect(done).toBe(1);
  if (count > 1) {
    rejectSecond(new Error("cancelled"));
    await flush();
    expect(done).toBe(1);
  }
  cancel();
  await flush();
  expect(done <= 1).toBe(true);
}));

propTest("whenSettled gives up at the exit cap and a cancelled waiter never calls back", property(gen.int({ min: 0, max: EXIT_LIMIT_MS - 1 }), async (elapsed) => {
  const realSetTimeout = globalThis.setTimeout;
  const realClearTimeout = globalThis.clearTimeout;
  const timers: { fn: () => void; at: number; cleared: boolean }[] = [];
  let now = 0;
  globalThis.setTimeout = ((fn: () => void, ms = 0) => {
    const timer = { fn, at: now + ms, cleared: false };
    timers.push(timer);
    return timer as unknown as ReturnType<typeof setTimeout>;
  }) as typeof setTimeout;
  globalThis.clearTimeout = ((timer: unknown) => {
    const found = timers.find(item => (item as unknown) === timer);
    if (found) found.cleared = true;
  }) as typeof clearTimeout;
  const tick = (ms: number) => {
    now += ms;
    for (const timer of [...timers].sort((a, b) => a.at - b.at)) {
      if (!timer.cleared && timer.at <= now) {
        timer.cleared = true;
        timer.fn();
      }
    }
  };
  try {
    let done = 0;
    whenSettled({ getAnimations: () => [{ finished: new Promise(() => {}) }] }, () => { done += 1; });
    if (elapsed > 0) tick(elapsed);
    expect(done).toBe(0);
    tick(EXIT_LIMIT_MS - elapsed);
    expect(done).toBe(1);
    tick(EXIT_LIMIT_MS * 2);
    expect(done).toBe(1);
    let resolveAnimation: (value?: unknown) => void = () => {};
    let cancelledDone = 0;
    const cancel = whenSettled({ getAnimations: () => [{ finished: new Promise<unknown>(resolve => { resolveAnimation = resolve; }) }] }, () => { cancelledDone += 1; });
    cancel();
    resolveAnimation(undefined);
    await flush();
    tick(EXIT_LIMIT_MS * 2);
    await flush();
    expect(cancelledDone).toBe(0);
  } finally {
    globalThis.setTimeout = realSetTimeout;
    globalThis.clearTimeout = realClearTimeout;
  }
})
  .example([EXIT_LIMIT_MS - 1]));
