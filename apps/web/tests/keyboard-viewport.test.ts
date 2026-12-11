import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { attachKeyboardViewport, isKeyboardField, measureVisualViewport } from "../app/lib/keyboardViewport.js";

const NON_KEYBOARD = new Set(["button", "checkbox", "color", "file", "hidden", "image", "radio", "range", "reset", "submit"]);

function oracleField(element) {
  if (!element || typeof element !== "object") return false;
  const tag = String(element.tagName || "").toUpperCase();
  if (element.disabled || element.readOnly) return false;
  if (tag === "TEXTAREA" || tag === "SELECT") return true;
  if (tag !== "INPUT") return false;
  return !NON_KEYBOARD.has(String(element.type || "text").toLowerCase());
}

const ALLOWED_TYPES = ["text", "search", "email", "password", "number", "tel", "url", "date", "", "TEXT"];
const REJECTED_TYPES = ["checkbox", "radio", "file", "button", "hidden", "range", "submit", "color", "image", "reset"];

const fieldGen = gen.tuple(
  gen.constantFrom("INPUT", "TEXTAREA", "SELECT", "BUTTON", "DIV", ""),
  gen.oneOf(gen.constantFrom(...ALLOWED_TYPES), gen.constantFrom(...REJECTED_TYPES), gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" })),
  gen.bool(),
  gen.bool(),
);

propTest("isKeyboardField mirrors the tag, type and disabled rules", property(fieldGen, gen.bool(), ([tagName, type, disabled, readOnly], includeType) => {
  const element = { tagName, ...(includeType ? { type } : {}), ...(disabled ? { disabled: true } : {}), ...(readOnly ? { readOnly: true } : {}) };
  expect(isKeyboardField(element)).toBe(oracleField(element));
  expect(isKeyboardField(null)).toBe(false);
  expect(isKeyboardField(undefined)).toBe(false);
  expect(isKeyboardField("INPUT")).toBe(false);
}));

propTest("isKeyboardField pins the original cases", property(gen.constant(0), () => {
  expect(isKeyboardField({ tagName: "INPUT", type: "text" })).toBe(true);
  expect(isKeyboardField({ tagName: "INPUT", type: "search" })).toBe(true);
  expect(isKeyboardField({ tagName: "INPUT", type: "email" })).toBe(true);
  expect(isKeyboardField({ tagName: "INPUT", type: "password" })).toBe(true);
  expect(isKeyboardField({ tagName: "TEXTAREA" })).toBe(true);
  expect(isKeyboardField({ tagName: "SELECT" })).toBe(true);
  expect(isKeyboardField({ tagName: "INPUT", type: "checkbox" })).toBe(false);
  expect(isKeyboardField({ tagName: "INPUT", type: "radio" })).toBe(false);
  expect(isKeyboardField({ tagName: "INPUT", type: "file" })).toBe(false);
  expect(isKeyboardField({ tagName: "INPUT", type: "text", readOnly: true })).toBe(false);
  expect(isKeyboardField({ tagName: "INPUT", type: "text", disabled: true })).toBe(false);
  expect(isKeyboardField({ tagName: "BUTTON" })).toBe(false);
  expect(isKeyboardField(null)).toBe(false);
}));

function oracleMeasure(innerHeight, vv) {
  const inner = Math.max(0, Number(innerHeight) || 0);
  if (!vv) return { inset: 0, height: Math.round(inner) };
  const raw = Number(vv.height);
  const height = Math.max(0, Math.round(Number.isFinite(raw) && raw > 0 ? raw : inner));
  const scale = Number(vv.scale) || 1;
  const inset = scale > 1.05 ? 0 : Math.max(0, Math.round(inner - height - (Number(vv.offsetTop) || 0)));
  return { inset, height };
}

const viewportGen = gen.tuple(
  gen.int({ min: 0, max: 1200 }),
  gen.int({ min: 0, max: 1200 }),
  gen.int({ min: 0, max: 300 }),
  gen.constantFrom(0.5, 1, 1.05, 1.06, 2),
  gen.bool(),
);

propTest("measureVisualViewport mirrors inset and height math", property(viewportGen, ([innerHeight, vvHeight, offsetTop, scale, hasVv]) => {
  const win = hasVv ? { innerHeight, visualViewport: { height: vvHeight, offsetTop, scale } } : { innerHeight, visualViewport: null };
  expect(measureVisualViewport(win)).toEqual(oracleMeasure(innerHeight, hasVv ? win.visualViewport : null));
}));

propTest("measureVisualViewport pins the original cases", property(gen.constant(0), () => {
  expect(measureVisualViewport({ innerHeight: 800, visualViewport: { height: 800, offsetTop: 0, scale: 1 } })).toEqual({ inset: 0, height: 800 });
  expect(measureVisualViewport({ innerHeight: 800, visualViewport: { height: 460, offsetTop: 0, scale: 1 } })).toEqual({ inset: 340, height: 460 });
  expect(measureVisualViewport({ innerHeight: 800, visualViewport: { height: 460, offsetTop: 40, scale: 1 } })).toEqual({ inset: 300, height: 460 });
  expect(measureVisualViewport({ innerHeight: 800, visualViewport: { height: 400, offsetTop: 0, scale: 2 } })).toEqual({ inset: 0, height: 400 });
  expect(measureVisualViewport({ innerHeight: 740, visualViewport: null })).toEqual({ inset: 0, height: 740 });
}));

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

function createFakeEnv({ innerHeight = 800, visualViewport = { height: 800, offsetTop: 0, scale: 1 } } = {}) {
  const props = new Map();
  const classes = new Set();
  const root = {
    style: {
      setProperty(name, value) { props.set(name, value); },
      removeProperty(name) { props.delete(name); },
      getPropertyValue(name) { return props.get(name) || ""; },
    },
    classList: {
      toggle(name, force) {
        if (force === undefined) {
          if (classes.has(name)) classes.delete(name);
          else classes.add(name);
        } else if (force) classes.add(name);
        else classes.delete(name);
      },
      remove(name) { classes.delete(name); },
      contains(name) { return classes.has(name); },
    },
  };
  const docEmitter = createEmitter();
  const doc = {
    documentElement: root,
    activeElement: null,
    addEventListener: docEmitter.addEventListener,
    removeEventListener: docEmitter.removeEventListener,
    dispatch: docEmitter.dispatch,
    listenerCount: docEmitter.count,
  };
  const vvEmitter = createEmitter();
  const vv = visualViewport ? {
    height: visualViewport.height,
    offsetTop: visualViewport.offsetTop ?? 0,
    scale: visualViewport.scale ?? 1,
    addEventListener: vvEmitter.addEventListener,
    removeEventListener: vvEmitter.removeEventListener,
    dispatch: vvEmitter.dispatch,
    listenerCount: vvEmitter.count,
  } : null;
  const winEmitter = createEmitter();
  const win = {
    innerHeight,
    visualViewport: vv,
    addEventListener: winEmitter.addEventListener,
    removeEventListener: winEmitter.removeEventListener,
    dispatch: winEmitter.dispatch,
    listenerCount: winEmitter.count,
  };
  return { win, doc, vv, root };
}

propTest("attachKeyboardViewport tracks inset, focus classes, centering and cleanup", property(gen.int({ min: 400, max: 1200 }), gen.int({ min: 100, max: 1199 }), (innerHeight, openHeight) => {
  const { win, doc, vv, root } = createFakeEnv({ innerHeight, visualViewport: { height: innerHeight, offsetTop: 0, scale: 1 } });
  const scrolled = [];
  const amount = { tagName: "INPUT", type: "text", scrollIntoView(options) { scrolled.push(["amount", options]); } };
  const checkbox = { tagName: "INPUT", type: "checkbox", scrollIntoView(options) { scrolled.push(["checkbox", options]); } };

  const detach = attachKeyboardViewport(win, doc);
  expect(root.style.getPropertyValue("--kb-inset")).toBe("0px");
  expect(root.style.getPropertyValue("--vv-height")).toBe(`${innerHeight}px`);
  expect(root.classList.contains("kb-open")).toBe(false);
  expect(root.classList.contains("kb-focused")).toBe(false);

  doc.activeElement = amount;
  doc.dispatch("focusin", { target: amount });
  expect(root.classList.contains("kb-focused")).toBe(true);
  expect(scrolled).toEqual([["amount", { block: "center" }]]);

  vv.height = openHeight;
  vv.dispatch("resize");
  const inset = Math.max(0, innerHeight - openHeight);
  expect(root.style.getPropertyValue("--kb-inset")).toBe(`${inset}px`);
  expect(root.style.getPropertyValue("--vv-height")).toBe(`${openHeight}px`);
  expect(root.classList.contains("kb-open")).toBe(inset > 0);
  expect(scrolled.length).toBe(inset > 0 || openHeight !== innerHeight ? 2 : 1);
  if (scrolled.length === 2) expect(scrolled[1]).toEqual(["amount", { block: "center" }]);

  vv.offsetTop = 20;
  const beforeScroll = scrolled.length;
  vv.dispatch("scroll");
  expect(root.style.getPropertyValue("--kb-inset")).toBe(`${Math.max(0, inset - 20)}px`);
  expect(scrolled.length).toBe(beforeScroll);

  doc.activeElement = checkbox;
  doc.dispatch("focusout", { target: amount, relatedTarget: checkbox });
  doc.dispatch("focusin", { target: checkbox });
  expect(root.classList.contains("kb-focused")).toBe(false);
  expect(scrolled.length).toBe(beforeScroll);

  vv.height = innerHeight;
  vv.offsetTop = 0;
  vv.dispatch("resize");
  expect(root.style.getPropertyValue("--kb-inset")).toBe("0px");
  expect(root.style.getPropertyValue("--vv-height")).toBe(`${innerHeight}px`);
  expect(root.classList.contains("kb-open")).toBe(false);

  detach();
  expect(root.style.getPropertyValue("--kb-inset")).toBe("");
  expect(root.style.getPropertyValue("--vv-height")).toBe("");
  expect(root.classList.contains("kb-open")).toBe(false);
  expect(root.classList.contains("kb-focused")).toBe(false);
  expect(vv.listenerCount("resize")).toBe(0);
  expect(vv.listenerCount("scroll")).toBe(0);
  expect(win.listenerCount("resize")).toBe(0);
  expect(doc.listenerCount("focusin")).toBe(0);
  expect(doc.listenerCount("focusout")).toBe(0);
}));

propTest("attachKeyboardViewport pins the original sequence", property(gen.constant(0), () => {
  const { win, doc, vv, root } = createFakeEnv({ innerHeight: 800, visualViewport: { height: 800, offsetTop: 0, scale: 1 } });
  const scrolled = [];
  const amount = { tagName: "INPUT", type: "text", scrollIntoView(options) { scrolled.push(["amount", options]); } };
  const checkbox = { tagName: "INPUT", type: "checkbox", scrollIntoView(options) { scrolled.push(["checkbox", options]); } };
  const detach = attachKeyboardViewport(win, doc);
  expect(root.style.getPropertyValue("--kb-inset")).toBe("0px");
  expect(root.style.getPropertyValue("--vv-height")).toBe("800px");
  doc.activeElement = amount;
  doc.dispatch("focusin", { target: amount });
  expect(root.classList.contains("kb-focused")).toBe(true);
  expect(scrolled).toEqual([["amount", { block: "center" }]]);
  vv.height = 470;
  vv.dispatch("resize");
  expect(root.style.getPropertyValue("--kb-inset")).toBe("330px");
  expect(root.style.getPropertyValue("--vv-height")).toBe("470px");
  expect(root.classList.contains("kb-open")).toBe(true);
  expect(scrolled.length).toBe(2);
  expect(scrolled[1]).toEqual(["amount", { block: "center" }]);
  vv.offsetTop = 20;
  vv.dispatch("scroll");
  expect(root.style.getPropertyValue("--kb-inset")).toBe("310px");
  expect(scrolled.length).toBe(2);
  doc.activeElement = checkbox;
  doc.dispatch("focusout", { target: amount, relatedTarget: checkbox });
  doc.dispatch("focusin", { target: checkbox });
  expect(root.classList.contains("kb-focused")).toBe(false);
  expect(scrolled.length).toBe(2);
  vv.height = 800;
  vv.offsetTop = 0;
  vv.dispatch("resize");
  expect(root.style.getPropertyValue("--kb-inset")).toBe("0px");
  expect(root.style.getPropertyValue("--vv-height")).toBe("800px");
  expect(root.classList.contains("kb-open")).toBe(false);
  detach();
  expect(root.style.getPropertyValue("--kb-inset")).toBe("");
  expect(root.style.getPropertyValue("--vv-height")).toBe("");
  expect(root.classList.contains("kb-open")).toBe(false);
  expect(root.classList.contains("kb-focused")).toBe(false);
  expect(vv.listenerCount("resize")).toBe(0);
  expect(vv.listenerCount("scroll")).toBe(0);
  expect(win.listenerCount("resize")).toBe(0);
  expect(doc.listenerCount("focusin")).toBe(0);
  expect(doc.listenerCount("focusout")).toBe(0);
}));
