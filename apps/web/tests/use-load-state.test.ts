import { describe, expect, test } from "bun:test";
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

describe("useGuardedLoad pins", () => {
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
});
