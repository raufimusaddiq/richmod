import { assert, choice, expect, host, test } from "@anomaly/tear/mbt";
import { attachKeyboardViewport } from "../app/lib/keyboardViewport.js";

function createEmitter() {
  const listeners = new Map();
  return {
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, new Set());
      listeners.get(type).add(fn);
    },
    removeEventListener(type, fn) { listeners.get(type)?.delete(fn); },
    dispatch(type, event = {}) { for (const fn of [...(listeners.get(type) || [])]) fn(event); },
    count(type) { return listeners.get(type)?.size || 0; },
  };
}

interface Field {
  tagName: string;
  type?: string;
  scrollIntoView?: (options: unknown) => void;
}

interface Env {
  win: any;
  doc: any;
  vv: any;
  root: any;
  props: Map<string, string>;
  classes: Set<string>;
  scrolled: string[];
  fields: Record<string, Field>;
  detach: () => void;
}

function makeField(name: string, tagName: string, type?: string, scrolled?: string[]): Field {
  const field: Field = { tagName, ...(type !== undefined ? { type } : {}) };
  if (scrolled) field.scrollIntoView = () => { scrolled.push(name); };
  return field;
}

function createEnv(): Env {
  const props = new Map<string, string>();
  const classes = new Set<string>();
  const root = {
    style: {
      setProperty(name: string, value: string) { props.set(name, value); },
      removeProperty(name: string) { props.delete(name); },
      getPropertyValue(name: string) { return props.get(name) || ""; },
    },
    classList: {
      toggle(name: string, force?: boolean) {
        if (force === undefined) {
          if (classes.has(name)) classes.delete(name);
          else classes.add(name);
        } else if (force) classes.add(name);
        else classes.delete(name);
      },
      remove(name: string) { classes.delete(name); },
      contains(name: string) { return classes.has(name); },
    },
  };
  const docEmitter = createEmitter();
  const doc: any = {
    documentElement: root,
    activeElement: null,
    addEventListener: docEmitter.addEventListener,
    removeEventListener: docEmitter.removeEventListener,
    dispatch: docEmitter.dispatch,
    listenerCount: docEmitter.count,
  };
  const vvEmitter = createEmitter();
  const vv: any = {
    height: 800,
    offsetTop: 0,
    scale: 1,
    addEventListener: vvEmitter.addEventListener,
    removeEventListener: vvEmitter.removeEventListener,
    dispatch: vvEmitter.dispatch,
    listenerCount: vvEmitter.count,
  };
  const winEmitter = createEmitter();
  const win: any = {
    innerHeight: 800,
    visualViewport: vv,
    addEventListener: winEmitter.addEventListener,
    removeEventListener: winEmitter.removeEventListener,
    dispatch: winEmitter.dispatch,
    listenerCount: winEmitter.count,
  };
  const scrolled: string[] = [];
  const textField = makeField("text", "INPUT", "text", scrolled);
  const checkboxField = makeField("checkbox", "INPUT", "checkbox", scrolled);
  const fields: Record<string, Field> = { text: textField, checkbox: checkboxField };
  const detach = attachKeyboardViewport(win, doc);
  return { win, doc, vv, root, props, classes, scrolled, fields, detach };
}

const REPLY: Record<Act["op"], string> = {
  focus: "focus",
  blurTo: "blur",
  shrink: "shrink",
  restore: "restore",
  scrollViewport: "scroll",
  detach: "detach",
  reattach: "reattach",
};

type Act =
  | { op: "focus"; field: "text" | "checkbox" | "none" }
  | { op: "blurTo"; field: "text" | "checkbox" | "none" }
  | { op: "shrink" }
  | { op: "restore" }
  | { op: "scrollViewport" }
  | { op: "detach" }
  | { op: "reattach" };

interface Ref {
  attached: boolean;
  activeField: "text" | "checkbox" | "none";
  keyboardFocuses: number;
}

const kbObserve = (env: Env) => ({
  inset: env.root.style.getPropertyValue("--kb-inset"),
  vvHeight: env.root.style.getPropertyValue("--vv-height"),
  kbOpen: env.root.classList.contains("kb-open"),
  kbFocused: env.root.classList.contains("kb-focused"),
  scrolled: env.scrolled.length,
  listeners: env.vv.listenerCount("resize") + env.vv.listenerCount("scroll") + env.win.listenerCount("resize") + env.doc.listenerCount("focusin") + env.doc.listenerCount("focusout"),
});

const kbHost = host<Env, Act, string, { inset: string; vvHeight: string; kbOpen: boolean; kbFocused: boolean; scrolled: number; listeners: number }>({
  open: () => createEnv(),
  act(env, action) {
    return kbAct(env, action);
  },
  round(env, actions) {
    return actions.map(action => kbAct(env, action));
  },
  observe: kbObserve,
  close: (env) => {
    try { env.detach(); } catch {}
  },
});

function kbAct(env: Env, action: Act): string {
    switch (action.op) {
      case "focus": {
        const field = action.field === "none" ? null : env.fields[action.field];
        env.doc.activeElement = field;
        env.doc.dispatch("focusin", { target: field });
        return "focus";
      }
      case "blurTo": {
        const field = action.field === "none" ? null : env.fields[action.field];
        env.doc.dispatch("focusout", { target: env.doc.activeElement, relatedTarget: field });
        env.doc.activeElement = field;
        return "blur";
      }
      case "shrink":
        env.vv.height = 470;
        env.vv.dispatch("resize");
        return "shrink";
      case "restore":
        env.vv.height = 800;
        env.vv.offsetTop = 0;
        env.vv.dispatch("resize");
        return "restore";
      case "scrollViewport":
        env.vv.offsetTop = 20;
        env.vv.dispatch("scroll");
        return "scroll";
      case "detach":
        env.detach();
        return "detach";
      case "reattach":
        try { env.detach(); } catch {}
        env.detach = attachKeyboardViewport(env.win, env.doc);
        return "reattach";
    }
}



export default test<Act, Ref, { kb: typeof kbHost }>({
  id: "keyboard-viewport",
  description: "keyboard inset, focus classes and centering track the visual viewport; detach cleans up",
  maxSteps: 14,
  concurrency: 2,
  hosts: { kb: kbHost },
  state: (): Ref => ({ attached: true, activeField: "none", keyboardFocuses: 0, offsetTop: 0 }),
  choices: () => [
    choice<Act>({ op: "focus", field: "text" }),
    choice<Act>({ op: "focus", field: "checkbox" }),
    choice<Act>({ op: "focus", field: "none" }),
    choice<Act>({ op: "blurTo", field: "text" }),
    choice<Act>({ op: "blurTo", field: "none" }),
    choice<Act>({ op: "shrink" }),
    choice<Act>({ op: "restore" }),
    choice<Act>({ op: "scrollViewport" }),
    choice<Act>({ op: "detach" }),
    choice<Act>({ op: "reattach" }),
  ],
  act(w, action) {
    w.hosts.kb.send(action);
  },
  reply(w, sent, reply) {
    const action = sent.action;
    const st = w.state;
    const expectedReply = REPLY[action.op];
    if (!st.attached && action.op !== "reattach") {
      if (action.op === "focus" || action.op === "blurTo") st.activeField = action.field;
      if (action.op === "restore") st.offsetTop = 0;
      if (action.op === "scrollViewport") st.offsetTop = 20;
      expect(reply, "reply").toEqual(expectedReply);
      return;
    }
    switch (action.op) {
      case "focus":
      case "blurTo": {
        st.activeField = action.field;
        if (action.op === "focus" && action.field === "text") st.keyboardFocuses += 1;
        break;
      }
      case "restore": st.offsetTop = 0; break;
      case "scrollViewport": st.offsetTop = 20; break;
      case "detach": st.attached = false; break;
      case "reattach": st.attached = true; break;
    }
    expect(reply, "reply").toEqual(expectedReply);
  },
  check(w) {
    const snap = w.snapshots.kb;
    const st = w.state;
    if (!st.attached) {
      assert(snap.inset === "" && snap.vvHeight === "" && !snap.kbOpen && !snap.kbFocused, "detached-clean", `inset=${snap.inset} vv=${snap.vvHeight} open=${snap.kbOpen} focused=${snap.kbFocused}`);
      assert(snap.listeners === 0, "detached-listeners", `listeners=${snap.listeners}`);
      return;
    }
    assert(/^\d+px$/.test(snap.inset), "inset-is-pixels", `inset=${snap.inset}`);
    assert(/^\d+px$/.test(snap.vvHeight), "height-is-pixels", `height=${snap.vvHeight}`);
    const inset = Number(snap.inset.replace("px", ""));
    const height = Number(snap.vvHeight.replace("px", ""));
    assert(Number.isInteger(inset) && inset >= 0, "inset-is-a-pixel-count", `inset=${inset}`);
    assert(height > 0 && height <= 800, "height-is-inside-the-window", `height=${height}`);
    assert(snap.kbOpen === inset > 0, "open-iff-something-is-hidden", `open=${snap.kbOpen} inset=${inset}`);
    const covered = height + inset + st.offsetTop;
    assert(inset > 0 ? covered === 800 : covered >= 800, "inset-fills-what-the-keyboard-hides", `height=${height} inset=${inset} offsetTop=${st.offsetTop}`);
    assert(snap.kbFocused === (st.activeField === "text"), "focus-follows-the-field", `focused=${snap.kbFocused} field=${st.activeField}`);
    assert(snap.scrolled >= st.keyboardFocuses, "a-text-field-is-centred", `scrolled=${snap.scrolled} focuses=${st.keyboardFocuses}`);
    assert(snap.listeners === 5, "listeners-attached", `listeners=${snap.listeners}`);
  },
});
