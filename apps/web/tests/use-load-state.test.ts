import { expect } from "bun:test";
import { createRequire } from "node:module";
import { renderHook, deferred, tick } from "./support/render-hook.mjs";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";

const require = createRequire(import.meta.url);
const { useGuardedLoad, useDrawerRecord, useBusyMap, LoadError, LOAD } = require("../app/lib/useLoadState.js");

const tagGen = gen.constantFrom("A", "B", "C");

propTest("useBusyMap refuses a second start for the same key and releases in finally", property(gen.array(tagGen, { maxLength: 3 }), async (keys) => {
  const hook = renderHook(() => useBusyMap());
  const gate = deferred();
  let calls = 0;
  const task = async () => { calls += 1; await gate.promise; };
  const first = hook.current.run("a", task);
  for (const _key of keys) {
    const second = await hook.current.run("a", task);
    expect(second).toBeUndefined();
  }
  expect(calls).toBe(1);
  expect(hook.current.busy.a).toBe(true);
  await hook.current.run("b", async () => {});
  expect(hook.current.busy.a).toBe(true);
  gate.resolve();
  await first;
  expect(hook.current.busy.a).toBeUndefined();
  await expect(hook.current.run("c", async () => { throw new Error("boom"); })).rejects.toThrow(/boom/);
  expect(hook.current.busy.c).toBeUndefined();
  expect(await hook.current.run("c", async () => "again")).toBe("again");
  hook.unmount();
})
  .example([["a"]])
  .example([[]]));

propTest("useBusyMap runs concurrent keys, suppresses duplicates and reacquires after settle", property(gen.array(gen.constantFrom("a", "b", "c"), { minLength: 1, maxLength: 3 }), async (keys) => {
  const hook = renderHook(() => useBusyMap());
  const gates = new Map(keys.map(key => [key, deferred()]));
  const started = [];
  const taskFor = key => async () => { started.push(key); await gates.get(key).promise; return key; };
  const unique = [...new Set(keys)];
  const first = keys.map(key => hook.current.run(key, taskFor(key)));
  for (const key of unique) {
    expect(hook.current.busy[key]).toBe(true);
    expect(hook.current.isBusy(key)).toBe(true);
    expect(await hook.current.run(key, taskFor(key))).toBeUndefined();
    expect(started.filter(item => item === key).length).toBe(1);
  }
  gates.get(unique[0]).resolve();
  await first[0];
  expect(hook.current.busy[unique[0]]).toBeUndefined();
  for (const key of unique.slice(1)) expect(hook.current.busy[key]).toBe(true);
  const again = deferred();
  const reacquired = hook.current.run(unique[0], async () => { await again.promise; return "again"; });
  expect(hook.current.busy[unique[0]]).toBe(true);
  again.resolve();
  expect(await reacquired).toBe("again");
  expect(hook.current.busy[unique[0]]).toBeUndefined();
  for (const key of unique.slice(1)) gates.get(key).resolve();
  await Promise.all(first);
  expect(hook.current.busy).toEqual({});
  hook.unmount();
})
  .example([["a", "b"]]));

propTest("only the newest guarded run applies its result", property(gen.array(tagGen, { minLength: 1, maxLength: 4 }), async (tags) => {
  const gates = [], applied = [], signals = [];
  const hook = renderHook(() => useGuardedLoad(async ({ signal, current }, tag) => {
    signals.push(signal); const gate = deferred(); gates.push(gate); const value = await gate.promise;
    if (current()) applied.push(`${tag}:${value}`);
  }));
  for (const tag of tags) hook.current.run(tag);
  expect(hook.current.status).toBe(LOAD.LOADING);
  for (let index = 0; index < signals.length - 1; index++) expect(signals[index].aborted).toBe(true);
  const lastIndex = gates.length - 1;
  gates[lastIndex].resolve("ok"); await tick();
  for (let index = 0; index < lastIndex; index++) { gates[index].resolve("late"); await tick(); }
  expect(applied).toEqual([`${tags[tags.length - 1]}:ok`]);
  expect(hook.current.status).toBe(LOAD.READY);
  hook.unmount();
}));

propTest("a superseded rejection never surfaces while the newest run is pending", property(gen.int({ min: 1, max: 3 }), gen.bool(), async (extraRuns, currentFails) => {
  const gates = [];
  const hook = renderHook(() => useGuardedLoad(async () => { const gate = deferred(); gates.push(gate); await gate.promise; }, { fallback: "fallback" }));
  hook.current.run();
  for (let runIndex = 0; runIndex < extraRuns; runIndex++) hook.current.run();
  gates[0].reject(new Error("old")); await tick();
  expect(hook.current.status).toBe(LOAD.LOADING);
  expect(hook.current.error).toBe("");
  const last = gates.length - 1;
  if (currentFails) {
    gates[last].reject(new TypeError("Failed to fetch")); await tick();
    expect(hook.current.status).toBe(LOAD.ERROR);
    expect(hook.current.error).toBe("fallback");
    hook.current.run();
    gates[gates.length - 1].reject(new LoadError("pesan sendiri")); await tick();
    expect(hook.current.error).toBe("pesan sendiri");
  } else {
    gates[last].resolve(); await tick();
    expect(hook.current.status).toBe(LOAD.READY);
  }
  hook.unmount();
})
  .example([1, false])
  .example([2, true]));

propTest("guarded load reload after success is refreshing until it settles", property(gen.int({ min: 1, max: 3 }), async (reloads) => {
  const gates = [];
  const hook = renderHook(() => useGuardedLoad(async () => { const gate = deferred(); gates.push(gate); await gate.promise; }));
  hook.current.run(); gates[0].reject(new Error("x")); await tick();
  expect(hook.current.hasLoaded).toBe(false);
  expect(hook.current.status).toBe(LOAD.ERROR);
  hook.current.run();
  expect(hook.current.status).toBe(LOAD.LOADING);
  gates[1].resolve(); await tick();
  expect(hook.current.hasLoaded).toBe(true);
  expect(hook.current.status).toBe(LOAD.READY);
  for (let reloadIndex = 0; reloadIndex < reloads; reloadIndex++) {
    hook.current.run();
    expect(hook.current.status).toBe(LOAD.REFRESHING);
    gates[gates.length - 1].resolve(); await tick();
    expect(hook.current.status).toBe(LOAD.READY);
  }
  hook.unmount();
})
  .example([1]));

propTest("drawer keeps only the newest opened record", property(gen.array(tagGen, { minLength: 1, maxLength: 4 }), async (ids) => {
  const gates = new Map();
  const hook = renderHook(() => useDrawerRecord(async (id) => {
    if (!gates.has(id)) gates.set(id, deferred());
    return gates.get(id).promise;
  }));
  for (const id of ids) hook.current.open(id);
  const last = ids[ids.length - 1];
  expect(hook.current.id).toBe(last);
  gates.get(last).resolve(`data-${last}`); await tick();
  for (const id of ids.slice(0, -1)) {
    if (id !== last) { gates.get(id).resolve(`data-${id}`); await tick(); }
  }
  expect(hook.current.status).toBe("ready");
  expect(hook.current.data).toBe(`data-${last}`);
  hook.unmount();
}));

propTest("drawer close discards a pending record and a rejection shows error", property(gen.constantFrom("A", "B", "C", "D"), async (id) => {
  const gates = [];
  const hook = renderHook(() => useDrawerRecord(async () => { const gate = deferred(); gates.push(gate); return gate.promise; }));
  hook.current.open(id);
  hook.current.close();
  gates[0].resolve(`data-${id}`); await tick();
  expect(hook.current.status).toBe("closed");
  expect(hook.current.data).toBeNull();
  hook.current.open(id);
  gates[1].reject(new Error("net")); await tick();
  expect(hook.current.status).toBe("error");
  hook.unmount();
}));

propTest("drawer retry reopens the same record keeping its data as seed", property(gen.constantFrom("A", "B", "D"), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), async (id, seed) => {
  const gates = [];
  const hook = renderHook(() => useDrawerRecord(async () => { const gate = deferred(); gates.push(gate); return gate.promise; }));
  hook.current.open(id, `seed-${seed}`);
  gates[0].resolve(`data-${id}`); await tick();
  expect(hook.current.status).toBe("ready");
  expect(hook.current.data).toBe(`data-${id}`);
  hook.current.retry();
  expect(hook.current.status).toBe("loading");
  expect(hook.current.id).toBe(id);
  expect(hook.current.data).toBe(`data-${id}`);
  gates[1].reject(new Error("net")); await tick();
  expect(hook.current.status).toBe("error");
  expect(hook.current.data).toBe(`data-${id}`);
  hook.current.retry();
  expect(hook.current.status).toBe("loading");
  expect(hook.current.data).toBe(`data-${id}`);
  gates[2].resolve(`data-${id}-2`); await tick();
  expect(hook.current.status).toBe("ready");
  expect(hook.current.data).toBe(`data-${id}-2`);
  hook.current.close();
  hook.current.retry();
  expect(hook.current.status).toBe("closed");
  hook.unmount();
})
  .example(["A", "seed"]));

propTest("unmount ignores every late settle for guarded load and drawer", property(gen.constantFrom("A", "B", "C", "D"), gen.bool(), async (id, resolveLoad) => {
  const loadGates = [];
  const drawerGates = [];
  const applied = [];
  const hook = renderHook(() => ({
    guarded: useGuardedLoad(async ({ signal, current }, tag) => {
      const gate = deferred();
      loadGates.push(gate);
      const value = await Promise.race([
        gate.promise,
        new Promise((_, reject) => signal.addEventListener("abort", () => {
          const error = new Error("aborted");
          error.name = "AbortError";
          reject(error);
        }, { once: true })),
      ]);
      if (current()) applied.push(`${tag}:${value}`);
    }, { fallback: "fallback" }),
    drawer: useDrawerRecord(async (recordId, signal) => {
      const gate = deferred();
      drawerGates.push(gate);
      return Promise.race([
        gate.promise,
        new Promise((_, reject) => signal.addEventListener("abort", () => {
          const error = new Error("aborted");
          error.name = "AbortError";
          reject(error);
        }, { once: true })),
      ]);
    }),
  }));
  hook.current.guarded.run("A");
  hook.current.drawer.open(id);
  const beforeStatus = hook.current.guarded.status;
  const beforeDrawer = hook.current.drawer.status;
  hook.unmount();
  if (resolveLoad) loadGates[0].resolve("ok"); else loadGates[0].reject(new Error("late"));
  drawerGates[0].resolve(`data-${id}`); await tick(); await tick();
  expect(applied).toEqual([]);
  expect(hook.current.guarded.status).toBe(beforeStatus);
  expect(hook.current.drawer.status).toBe(beforeDrawer);
  expect(hook.current.drawer.data).toBeNull();
}));
