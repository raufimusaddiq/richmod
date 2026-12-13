import { expect, test } from "bun:test";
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

propTest("useBusyMap tracks each key independently and clears it after settle", property(gen.array(gen.constantFrom("a", "b", "c"), { maxLength: 4 }), async (extraKeys) => {
  const hook = renderHook(() => useBusyMap());
  const gates = new Map();
  const started = [];
  const taskFor = key => async () => {
    started.push(key);
    if (!gates.has(key)) gates.set(key, deferred());
    await gates.get(key).promise;
  };
  const pending = hook.current.run("a", taskFor("a"));
  for (const key of extraKeys) {
    if (key === "a") {
      const again = await hook.current.run("a", taskFor("a"));
      expect(again).toBeUndefined();
      expect(started.filter(item => item === "a").length).toBe(1);
    }
  }
  gates.get("a").resolve();
  await pending;
  expect(hook.current.busy.a).toBeUndefined();
  const second = hook.current.run("b", taskFor("b"));
  gates.get("b").resolve();
  await second;
  expect(hook.current.busy.b).toBeUndefined();
  hook.unmount();
}));

test("a superseded run is aborted and can neither set state nor fail the page", async () => {
  const gates = [], signals = [], applied = [];
  const hook = renderHook(() => useGuardedLoad(async ({ signal, current }, tag) => {
    signals.push(signal); const gate = deferred(); gates.push(gate); const value = await gate.promise;
    if (current()) applied.push(`${tag}:${value}`);
  }));
  hook.current.run("A"); hook.current.run("B");
  expect(hook.current.status).toBe(LOAD.LOADING);
  expect(signals[0].aborted).toBe(true);
  gates[1].resolve("ok"); await tick();
  gates[0].resolve("late"); await tick();
  expect(applied).toEqual(["B:ok"]);
  expect(hook.current.status).toBe(LOAD.READY);
  hook.unmount();
});

propTest("only the newest guarded run applies its result", property(gen.array(tagGen, { minLength: 1, maxLength: 4 }), async (tags) => {
  const gates = [], applied = [];
  const hook = renderHook(() => useGuardedLoad(async ({ current }, tag) => {
    const gate = deferred(); gates.push(gate); const value = await gate.promise;
    if (current()) applied.push(`${tag}:${value}`);
  }));
  for (const tag of tags) hook.current.run(tag);
  expect(hook.current.status).toBe(LOAD.LOADING);
  const lastIndex = gates.length - 1;
  gates[lastIndex].resolve("ok"); await tick();
  for (let index = 0; index < lastIndex; index++) { gates[index].resolve("late"); await tick(); }
  expect(applied).toEqual([`${tags[tags.length - 1]}:ok`]);
  expect(hook.current.status).toBe(LOAD.READY);
  hook.unmount();
}));

test("a superseded failure is silent, a current one shows the fallback or a LoadError message", async () => {
  const gates = [];
  const hook = renderHook(() => useGuardedLoad(async () => { const gate = deferred(); gates.push(gate); await gate.promise; }, { fallback: "fallback" }));
  hook.current.run(); hook.current.run();
  gates[0].reject(new Error("old")); await tick();
  expect(hook.current.status).toBe(LOAD.LOADING);
  expect(hook.current.error).toBe("");
  gates[1].reject(new TypeError("Failed to fetch")); await tick();
  expect(hook.current.status).toBe(LOAD.ERROR);
  expect(hook.current.error).toBe("fallback");
  hook.current.run(); gates[2].reject(new LoadError("pesan sendiri")); await tick();
  expect(hook.current.error).toBe("pesan sendiri");
  hook.unmount();
});

propTest("a superseded rejection never surfaces while the newest run is pending", property(gen.int({ min: 1, max: 3 }), async (extraRuns) => {
  const gates = [];
  const hook = renderHook(() => useGuardedLoad(async () => { const gate = deferred(); gates.push(gate); await gate.promise; }, { fallback: "fallback" }));
  hook.current.run();
  for (let runIndex = 0; runIndex < extraRuns; runIndex++) hook.current.run();
  gates[0].reject(new Error("old")); await tick();
  expect(hook.current.status).toBe(LOAD.LOADING);
  expect(hook.current.error).toBe("");
  gates[gates.length - 1].resolve(); await tick();
  expect(hook.current.status).toBe(LOAD.READY);
  hook.unmount();
}));

test("after a first success a reload is refreshing, a first failure retries as loading", async () => {
  const gates = [];
  const hook = renderHook(() => useGuardedLoad(async () => { const gate = deferred(); gates.push(gate); await gate.promise; }));
  hook.current.run(); gates[0].reject(new Error("x")); await tick();
  expect(hook.current.hasLoaded).toBe(false);
  hook.current.run();
  expect(hook.current.status).toBe(LOAD.LOADING);
  gates[1].resolve(); await tick();
  expect(hook.current.hasLoaded).toBe(true);
  hook.current.run();
  expect(hook.current.status).toBe(LOAD.REFRESHING);
  gates[2].resolve(); await tick();
  expect(hook.current.status).toBe(LOAD.READY);
  hook.unmount();
});

propTest("guarded load reload after success is refreshing until it settles", property(gen.int({ min: 1, max: 3 }), async (reloads) => {
  const gates = [];
  const hook = renderHook(() => useGuardedLoad(async () => { const gate = deferred(); gates.push(gate); await gate.promise; }));
  hook.current.run(); gates[0].resolve(); await tick();
  expect(hook.current.hasLoaded).toBe(true);
  expect(hook.current.status).toBe(LOAD.READY);
  for (let reloadIndex = 0; reloadIndex < reloads; reloadIndex++) {
    hook.current.run();
    expect(hook.current.status).toBe(LOAD.REFRESHING);
    gates[gates.length - 1].resolve(); await tick();
    expect(hook.current.status).toBe(LOAD.READY);
  }
  hook.unmount();
}));

test("useDrawerRecord: a slow response never reopens a closed drawer or overwrites another record", async () => {
  const gates = {};
  const hook = renderHook(() => useDrawerRecord(async (id) => { gates[id] = deferred(); return gates[id].promise; }));
  hook.current.open("A"); hook.current.open("B");
  expect(hook.current.id).toBe("B");
  gates.B.resolve("data-B"); await tick();
  gates.A.resolve("data-A"); await tick();
  expect(hook.current.status).toBe("ready");
  expect(hook.current.data).toBe("data-B");
  hook.current.open("C"); hook.current.close();
  gates.C.resolve("data-C"); await tick();
  expect(hook.current.status).toBe("closed");
  expect(hook.current.data).toBeNull();
  hook.current.open("D"); gates.D.reject(new Error("net")); await tick();
  expect(hook.current.status).toBe("error");
  hook.unmount();
});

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

test("drawer retry reopens the same record keeping its data as seed", async () => {
  const gates = [];
  const hook = renderHook(() => useDrawerRecord(async () => { const gate = deferred(); gates.push(gate); return gate.promise; }));
  hook.current.open("A", "seed-A");
  gates[0].resolve("data-A"); await tick();
  expect(hook.current.status).toBe("ready");
  expect(hook.current.data).toBe("data-A");
  hook.current.retry();
  expect(hook.current.status).toBe("loading");
  expect(hook.current.id).toBe("A");
  expect(hook.current.data).toBe("data-A");
  gates[1].reject(new Error("net")); await tick();
  expect(hook.current.status).toBe("error");
  expect(hook.current.data).toBe("data-A");
  hook.current.retry();
  expect(hook.current.status).toBe("loading");
  expect(hook.current.data).toBe("data-A");
  gates[2].resolve("data-A2"); await tick();
  expect(hook.current.status).toBe("ready");
  expect(hook.current.data).toBe("data-A2");
  hook.current.close();
  hook.current.retry();
  expect(hook.current.status).toBe("closed");
  hook.unmount();
});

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
