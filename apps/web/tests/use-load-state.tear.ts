import { assert, choice, expect, host, test } from "@anomaly/tear/mbt";
import { createRequire } from "node:module";
import { renderHook, deferred, tick } from "./support/render-hook.mjs";

const require = createRequire(import.meta.url);
const { useGuardedLoad, useDrawerRecord, useBusyMap, LoadError, LOAD } = require("../app/lib/useLoadState.js");

interface Gate {
  promise: Promise<unknown>;
  resolve: (value?: unknown) => void;
  reject: (error: unknown) => void;
}

type Act =
  | { op: "run" }
  | { op: "runFailOld" }
  | { op: "runFailLoad" }
  | { op: "resolveNewest" }
  | { op: "rejectNewest" }
  | { op: "drawerOpen"; id: string }
  | { op: "drawerClose" }
  | { op: "drawerRetry" }
  | { op: "drawerResolve" }
  | { op: "drawerReject" }
  | { op: "busyRun"; key: string }
  | { op: "busyResolve"; key: string }
  | { op: "unmountLate" };

interface LoadApp {
  hook: ReturnType<typeof renderHook>;
  gates: Gate[];
  settled: boolean[];
  applied: string[];
  drawerGates: Map<string, Gate>;
  drawerSettled: Set<string>;
  busyGates: Map<string, Gate>;
  calls: number;
}

const FALLBACK = "fallback";

async function awaitGate(gate: Gate, signal: AbortSignal): Promise<unknown> {
  return Promise.race([
    gate.promise,
    new Promise<never>((_, reject) => {
      if (signal.aborted) {
        const error = new Error("aborted");
        error.name = "AbortError";
        reject(error);
        return;
      }
      signal.addEventListener("abort", () => {
        const error = new Error("aborted");
        error.name = "AbortError";
        reject(error);
      }, { once: true });
    }),
  ]);
}

const loadHost = host<LoadApp, Act, string, { status: string; error: string; hasLoaded: boolean; drawerStatus: string; drawerId: string | null; drawerData: string | null; busyKeys: string[]; applied: string[]; pendingLoads: number; settled: boolean[] }>({
  open: () => {
    const gates: Gate[] = [];
    const settled: boolean[] = [];
    const applied: string[] = [];
    const drawerGates = new Map<string, Gate>();
    const drawerSettled = new Set<string>();
    const busyGates = new Map<string, Gate>();
    const hook = renderHook(() => ({
      guarded: useGuardedLoad(async ({ signal, current }, tag) => {
        const gate = deferred();
        const slot = gates.push(gate) - 1;
        settled[slot] = false;
        try {
          const value = await awaitGate(gate, signal);
          settled[slot] = true;
          if (current()) applied.push(`${tag}:${value}`);
        } catch (error) {
          settled[slot] = true;
          throw error;
        }
      }, { fallback: FALLBACK }),
      drawer: useDrawerRecord(async (id, signal) => {
        const gate = deferred();
        drawerGates.set(id, gate);
        return awaitGate(gate, signal);
      }),
      busy: useBusyMap(),
    }));
    return { hook, gates, settled, applied, drawerGates, drawerSettled, busyGates, calls: 0 };
  },
  async act(app, action) {
    return doAct(app, action);
  },
  async round(app, actions) {
    const replies: string[] = [];
    for (const action of actions) replies.push(await doAct(app, action));
    return replies;
  },
  observe: (app) => {
    const { guarded, drawer, busy } = app.hook.current;
    return {
      status: guarded.status,
      error: guarded.error,
      hasLoaded: guarded.hasLoaded,
      drawerStatus: drawer.status,
      drawerId: drawer.id,
      drawerData: drawer.data,
      busyKeys: Object.keys(busy.busy).sort(),
      applied: [...app.applied],
      pendingLoads: app.gates.length > 0 && !app.settled[app.gates.length - 1] ? 1 : 0,
      settled: [...app.settled],
    };
  },
  close: (app) => {
    app.hook.unmount();
  },
});

async function doAct(app: LoadApp, action: Act): Promise<string> {
    const { guarded, drawer, busy } = app.hook.current;
    switch (action.op) {
      case "run":
        guarded.run("A");
        return "run";
      case "resolveNewest": {
        const index = app.gates.length - 1;
        const gate = app.gates[index];
        if (gate && !app.settled[index]) gate.resolve("ok");
        await tick();
        if (gate && !app.settled[index]) app.settled[index] = true;
        return "resolved";
      }
      case "rejectNewest": {
        const index = app.gates.length - 1;
        const gate = app.gates[index];
        if (gate && !app.settled[index]) gate.reject(new TypeError("Failed to fetch"));
        await tick();
        if (gate && !app.settled[index]) app.settled[index] = true;
        return "rejected";
      }
      case "runFailOld": {
        guarded.run("A");
        guarded.run("B");
        const index = app.gates.length - 2;
        const gate = app.gates[index];
        if (gate) gate.reject(new Error("old"));
        await tick();
        if (gate && !app.settled[index]) app.settled[index] = true;
        return "old-failed";
      }
      case "runFailLoad": {
        guarded.run("A");
        const index = app.gates.length - 1;
        const gate = app.gates[index];
        if (gate) gate.reject(new LoadError("pesan sendiri"));
        await tick();
        if (gate && !app.settled[index]) app.settled[index] = true;
        return "load-failed";
      }
      case "drawerOpen":
        app.drawerSettled.delete(action.id);
        drawer.open(action.id);
        return action.id;
      case "drawerClose":
        drawer.close();
        return "closed";
      case "drawerResolve": {
        const id = drawer.id;
        const gate = id ? app.drawerGates.get(id) : undefined;
        if (gate && id && !app.drawerSettled.has(id)) gate.resolve(`data-${id}`);
        await tick();
        if (id) app.drawerSettled.add(id);
        return "drawer-resolved";
      }
      case "drawerReject": {
        const id = drawer.id;
        const gate = id ? app.drawerGates.get(id) : undefined;
        if (gate && id && !app.drawerSettled.has(id)) gate.reject(new Error("net"));
        await tick();
        if (id) app.drawerSettled.add(id);
        return "drawer-rejected";
      }
      case "busyRun": {
        if (!app.busyGates.has(action.key)) {
          const gate = deferred();
          app.busyGates.set(action.key, gate);
          busy.run(action.key, async () => { app.calls += 1; await gate.promise; }).catch(() => {});
        }
        return "busy-started";
      }
      case "busyResolve": {
        const gate = app.busyGates.get(action.key);
        if (gate) gate.resolve();
        await tick();
        app.busyGates.delete(action.key);
        return "busy-resolved";
      }
      case "drawerRetry": {
        const id = drawer.id;
        if (id) app.drawerSettled.delete(id);
        drawer.retry();
        return "drawer-retried";
      }
      case "unmountLate": {
        const before = JSON.stringify({
          status: guarded.status,
          drawerStatus: drawer.status,
          applied: [...app.applied],
        });
        app.hook.unmount();
        const loadGate = app.gates[app.gates.length - 1];
        if (loadGate) loadGate.resolve("ok");
        const drawerId = drawer.id;
        const drawerGate = drawerId ? app.drawerGates.get(drawerId) : undefined;
        if (drawerGate) drawerGate.resolve(`data-${drawerId}`);
        await tick();
        await tick();
        return `unmounted:${before}`;
      }
    }
}



interface Ref {
  loadSeq: number;
  failed: boolean;
  everReady: boolean;
  newestPending: boolean;
  lastTag: string;
  appliedExpected: string[];
  drawerId: string | null;
  drawerExpected: string;
  drawerPending: boolean;
  drawerSeedData: string | null;
  busyLive: string[];
  unmountedBefore: string | null;
}

export default test<Act, Ref, { load: typeof loadHost }>({
  id: "use-load-state",
  description: "guarded loads, drawer records and busy map keep only the newest run",
  maxSteps: 14,
  concurrency: 2,
  hosts: { load: loadHost },
  state: (): Ref => ({ loadSeq: 0, failed: false, everReady: false, newestPending: false, lastTag: "A", appliedExpected: [], drawerId: null, drawerExpected: "closed", drawerPending: false, drawerSeedData: null, busyLive: [], unmountedBefore: null }),
  choices: (w) => {
    if (w.state.unmountedBefore != null) return [];
    return [
    choice<Act>({ op: "run" }, 3),
    choice<Act>({ op: "resolveNewest" }, 3),
    choice<Act>({ op: "rejectNewest" }),
    choice<Act>({ op: "runFailOld" }),
    choice<Act>({ op: "runFailLoad" }),
    choice<Act>({ op: "drawerOpen", id: "A" }),
    choice<Act>({ op: "drawerOpen", id: "B" }),
    choice<Act>({ op: "drawerOpen", id: "D" }),
    choice<Act>({ op: "drawerClose" }),
    choice<Act>({ op: "drawerRetry" }),
    choice<Act>({ op: "drawerResolve" }),
    choice<Act>({ op: "drawerReject" }),
    choice<Act>({ op: "busyRun", key: "a" }),
    choice<Act>({ op: "busyRun", key: "b" }),
    ...(w.state.busyLive.includes("a") ? [choice<Act>({ op: "busyResolve", key: "a" })] : []),
    ...(w.state.busyLive.includes("b") ? [choice<Act>({ op: "busyResolve", key: "b" })] : []),
    ...(w.state.loadSeq > 0 || w.state.drawerId != null ? [choice<Act>({ op: "unmountLate" })] : []),
    ];
  },
  act(w, action) {
    w.hosts.load.send(action);
  },
  reply(w, sent, reply) {
    const action = sent.action;
    if (action.op === "run") {
      w.state.loadSeq += 1;
      w.state.lastTag = "A";
      w.state.failed = false;
      w.state.newestPending = true;
      expect(reply, "reply").toEqual("run");
    } else if (action.op === "resolveNewest") {
      if (w.state.newestPending) {
        w.state.appliedExpected = [...w.state.appliedExpected, `${w.state.lastTag}:ok`];
        w.state.everReady = true;
        w.state.failed = false;
        w.state.newestPending = false;
      }
      expect(reply, "reply").toEqual("resolved");
    } else if (action.op === "rejectNewest") {
      if (w.state.newestPending) {
        w.state.failed = true;
        w.state.newestPending = false;
      }
      expect(reply, "reply").toEqual("rejected");
    } else if (action.op === "runFailOld") {
      w.state.loadSeq += 2;
      w.state.lastTag = "B";
      w.state.failed = false;
      w.state.newestPending = true;
      expect(reply, "reply").toEqual("old-failed");
    } else if (action.op === "runFailLoad") {
      w.state.loadSeq += 1;
      w.state.everReady = false;
      w.state.failed = true;
      w.state.newestPending = false;
      expect(reply, "reply").toEqual("load-failed");
    } else if (action.op === "drawerOpen") {
      w.state.drawerId = action.id;
      w.state.drawerExpected = "loading";
      w.state.drawerPending = true;
      w.state.drawerSeedData = null;
      expect(reply, "reply").toEqual(action.id);
    } else if (action.op === "drawerClose") {
      w.state.drawerId = null;
      w.state.drawerExpected = "closed";
      w.state.drawerPending = false;
      w.state.drawerSeedData = null;
      expect(reply, "reply").toEqual("closed");
    } else if (action.op === "drawerRetry") {
      if (w.state.drawerId != null && w.state.drawerExpected !== "closed") {
        if (w.state.drawerExpected === "ready" || w.state.drawerExpected === "error") {
          w.state.drawerSeedData = w.state.drawerExpected === "ready" ? `data-${w.state.drawerId}` : w.state.drawerSeedData;
        }
        w.state.drawerExpected = "loading";
        w.state.drawerPending = true;
      }
      expect(reply, "reply").toEqual("drawer-retried");
    } else if (action.op === "drawerResolve") {
      if (w.state.drawerPending) {
        w.state.drawerExpected = "ready";
        w.state.drawerPending = false;
      }
      expect(reply, "reply").toEqual("drawer-resolved");
    } else if (action.op === "drawerReject") {
      if (w.state.drawerPending) {
        w.state.drawerExpected = "error";
        w.state.drawerPending = false;
      }
      expect(reply, "reply").toEqual("drawer-rejected");
    } else if (action.op === "unmountLate") {
      const text = String(reply);
      assert(text.startsWith("unmounted:"), "reply", text);
      w.state.unmountedBefore = text.slice("unmounted:".length);
      w.state.newestPending = false;
      w.state.drawerPending = false;
      expect(reply, "reply").toEqual(text);
    } else if (action.op === "busyRun") {
      if (!w.state.busyLive.includes(action.key)) w.state.busyLive = [...w.state.busyLive, action.key].sort();
      expect(reply, "reply").toEqual("busy-started");
    } else if (action.op === "busyResolve") {
      w.state.busyLive = w.state.busyLive.filter(key => key !== action.key);
      expect(reply, "reply").toEqual("busy-resolved");
    }
  },
  check(w) {
    const snap = w.snapshots.load;
    if (w.state.unmountedBefore != null) {
      const before = JSON.parse(w.state.unmountedBefore) as { status: string; drawerStatus: string; applied: string[] };
      expect(snap.status, "unmount-ignores-late-settle").toEqual(before.status);
      expect(snap.drawerStatus, "unmount-ignores-late-settle").toEqual(before.drawerStatus);
      expect(snap.applied, "unmount-ignores-late-settle").toEqual(before.applied);
      return;
    }
    if (w.state.loadSeq === 0) {
      expect(snap.status, "status").toEqual(LOAD.IDLE);
    } else if (!w.state.newestPending && w.state.failed) {
      expect(snap.status, "status").toEqual(LOAD.ERROR);
    } else if (!w.state.newestPending && w.state.everReady && !w.state.failed) {
      expect(snap.status, "status").toEqual(LOAD.READY);
    }
    if (w.state.newestPending) assert(snap.status === LOAD.LOADING || snap.status === LOAD.REFRESHING, "pending-status", `status ${snap.status} with newest pending`);
    assert(snap.pendingLoads === (w.state.newestPending ? 1 : 0), "pending-agree", `pending ${snap.pendingLoads}, oracle ${w.state.newestPending ? 1 : 0}`);
    if (snap.status === LOAD.ERROR) assert(snap.error === FALLBACK || snap.error === "pesan sendiri", "error-message");
    assert(snap.drawerStatus === w.state.drawerExpected, "drawer-status", `drawer ${snap.drawerStatus}, oracle ${w.state.drawerExpected}`);
    if (w.state.drawerExpected === "ready") expect(snap.drawerData, "drawer-data").toEqual(`data-${w.state.drawerId}`);
    if (w.state.drawerExpected === "closed") assert(snap.drawerData === null, "drawer-data");
    if (w.state.drawerExpected === "loading" && w.state.drawerSeedData != null) {
      expect(snap.drawerData, "drawer-retry-keeps-data").toEqual(w.state.drawerSeedData);
    }
    if (w.state.drawerExpected === "error" && w.state.drawerSeedData != null) {
      expect(snap.drawerData, "drawer-retry-keeps-data").toEqual(w.state.drawerSeedData);
    }
    expect(snap.busyKeys, "busy-keys").toEqual(w.state.busyLive);
    assert(snap.applied.every(entry => /^[AB]:ok$/.test(entry)), "applied-only-current", `applied ${JSON.stringify(snap.applied)}`);
    expect(snap.applied, "applied").toEqual(w.state.appliedExpected);
  },
});
