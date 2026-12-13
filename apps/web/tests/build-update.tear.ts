import { assert, choice, expect, host, test } from "@anomaly/tear/mbt";
import { startBuildWatch } from "../app/lib/buildWatch.js";

const settle = () => new Promise<void>(resolve => setImmediate(resolve));
const OWN_ID = "aaaaaaaaaaaa";
const NEW_ID = "bbbbbbbbbbbb";

type Act =
  | { op: "tick" }
  | { op: "hide" }
  | { op: "show" }
  | { op: "dismiss" }
  | { op: "stop" }
  | { op: "setDeployed"; id: string }
  | { op: "setFailing" };

interface WatchApp {
  watch: ReturnType<typeof startBuildWatch>;
  timers: (() => void)[];
  listeners: Set<() => void>;
  doc: { visibilityState: string; addEventListener: (type: string, listener: () => void) => void; removeEventListener: (type: string, listener: () => void) => void };
  updates: number;
  fetches: number;
  deployed: () => Promise<string>;
  setDeployed: (id: string) => void;
  setFailing: () => void;
}

const watchHost = host<WatchApp, Act, string, { fetches: number; updates: number; scheduled: number; hidden: boolean }>({
  open: () => {
    const timers: (() => void)[] = [];
    const listeners = new Set<() => void>();
    const doc = {
      visibilityState: "visible",
      addEventListener: (type: string, listener: () => void) => { if (type === "visibilitychange") listeners.add(listener); },
      removeEventListener: (type: string, listener: () => void) => { if (type === "visibilitychange") listeners.delete(listener); },
    };
    let mode: string = NEW_ID;
    const app: WatchApp = {
      timers,
      listeners,
      doc,
      updates: 0,
      fetches: 0,
      setDeployed: id => { mode = id; },
      setFailing: () => { mode = "fail"; },
      deployed: async () => {
        app.fetches += 1;
        if (mode === "fail") throw new Error("offline");
        return mode;
      },
      watch: null as unknown as ReturnType<typeof startBuildWatch>,
    };
    app.watch = startBuildWatch({
      ownId: OWN_ID,
      fetchDeployedId: () => app.deployed(),
      onUpdate: () => { app.updates += 1; },
      document: doc,
      interval: 1000,
      setTimer: fn => { timers.push(fn); return fn; },
      clearTimer: fn => { timers.splice(timers.indexOf(fn), 1); },
    });
    return app;
  },
  async act(app, action) {
    return appAct(app, action);
  },
  observe: app => ({
    fetches: app.fetches,
    updates: app.updates,
    scheduled: app.timers.length,
    hidden: app.doc.visibilityState === "hidden",
  }),
  close: app => {
    app.watch.stop();
  },
  async round(app, actions) {
    const replies: string[] = [];
    for (const action of actions) replies.push(await appAct(app, action));
    return replies;
  },
});

async function appAct(app: WatchApp, action: Act): Promise<string> {
  const emit = (state: string) => {
    app.doc.visibilityState = state;
    for (const listener of app.listeners) listener();
  };
  switch (action.op) {
    case "tick": {
      for (const timer of app.timers.splice(0)) timer();
      await settle();
      await settle();
      return "ticked";
    }
    case "hide":
      emit("hidden");
      await settle();
      return "hidden";
    case "show":
      emit("visible");
      await settle();
      await settle();
      return "visible";
    case "dismiss":
      app.watch.dismiss();
      await settle();
      return "dismissed";
    case "stop":
      app.watch.stop();
      await settle();
      return "stopped";
    case "setDeployed":
      app.setDeployed(action.id);
      return `deployed:${action.id}`;
    case "setFailing":
      app.setFailing();
      return "failing";
  }
}

interface Ref {
  hidden: boolean;
  dismissed: boolean;
  stopped: boolean;
  deployed: string;
  failing: boolean;
  fetches: number;
  updates: number;
  booted: boolean;
}

function isLive(ref: Ref) {
  return !ref.dismissed && !ref.stopped;
}

function checkNow(ref: Ref) {
  if (!isLive(ref) || ref.hidden) return;
  ref.fetches += 1;
  if (!ref.failing && ref.deployed !== OWN_ID) ref.updates += 1;
}

function expectedScheduled(ref: Ref) {
  return isLive(ref) && !ref.hidden ? 1 : 0;
}

export default test<Act, Ref, { watch: typeof watchHost }>({
  id: "build-update-watch",
  description: "build watch polls only while visible and undismissed, and dismissal or stop silences it",
  maxSteps: 12,
  concurrency: 2,
  hosts: { watch: watchHost },
  state: (): Ref => ({ hidden: false, dismissed: false, stopped: false, deployed: NEW_ID, failing: false, fetches: 0, updates: 0, booted: false }),
  choices: () => [
    choice<Act>({ op: "tick" }, 3),
    choice<Act>({ op: "show" }, 3),
    choice<Act>({ op: "hide" }, 2),
    choice<Act>({ op: "setDeployed", id: NEW_ID }, 2),
    choice<Act>({ op: "setDeployed", id: OWN_ID }, 2),
    choice<Act>({ op: "setFailing" }),
    choice<Act>({ op: "dismiss" }),
    choice<Act>({ op: "stop" }),
  ],
  act(w, action) {
    const ref = w.state;
    if (!ref.booted) {
      checkNow(ref);
      ref.booted = true;
    }
    w.hosts.watch.send(action);
    switch (action.op) {
      case "tick":
        if (expectedScheduled(ref) === 1) checkNow(ref);
        break;
      case "hide":
        ref.hidden = true;
        break;
      case "show":
        ref.hidden = false;
        checkNow(ref);
        break;
      case "dismiss":
        ref.dismissed = true;
        break;
      case "stop":
        ref.stopped = true;
        break;
      case "setDeployed":
        ref.deployed = action.id;
        ref.failing = false;
        break;
      case "setFailing":
        ref.failing = true;
        break;
    }
  },
  reply(w, sent, reply) {
    const action = sent.action;
    const expectedReply = action.op === "tick"
      ? "ticked"
      : action.op === "hide"
        ? "hidden"
        : action.op === "show"
          ? "visible"
          : action.op === "dismiss"
            ? "dismissed"
            : action.op === "stop"
              ? "stopped"
              : action.op === "setDeployed"
                ? `deployed:${action.id}`
                : "failing";
    expect(reply, "reply").toEqual(expectedReply);
  },
  check(w) {
    const snap = w.snapshots.watch;
    const ref = w.state;
    if (!ref.booted) return;
    assert(snap.fetches === ref.fetches, "fetch-count", `fetches ${snap.fetches}, oracle ${ref.fetches}`);
    assert(snap.updates === ref.updates, "update-count", `updates ${snap.updates}, oracle ${ref.updates}`);
    assert(snap.scheduled === expectedScheduled(ref), "scheduled", `scheduled ${snap.scheduled}, oracle ${expectedScheduled(ref)}`);
    assert(snap.hidden === ref.hidden, "hidden", `hidden ${snap.hidden}, oracle ${ref.hidden}`);
  },
});
