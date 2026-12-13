import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { attachKeyboardViewport, isKeyboardField, measureVisualViewport } from "../app/lib/keyboardViewport.js";

const ALLOWED_TYPES = ["text", "search", "email", "password", "number", "tel", "url", "date"];
const REJECTED_TYPES = ["checkbox", "radio", "file", "button", "hidden", "range", "submit", "color", "image", "reset"];

const fieldGen = gen.oneOf(
  gen.constant([{ tagName: "TEXTAREA" }, true]),
  gen.constant([{ tagName: "select" }, true]),
  gen.constant([{ tagName: "TEXTAREA", type: "checkbox" }, true]),
  gen.constant([{ tagName: "BUTTON" }, false]),
  gen.constant([{ tagName: "DIV" }, false]),
  gen.constant([{ tagName: "" }, false]),
  gen.constant([{ tagName: "INPUT" }, true]),
  gen.constant([{ tagName: "input" }, true]),
  gen.constantFrom(...ALLOWED_TYPES).map(type => [{ tagName: "INPUT", type }, true]),
  gen.constantFrom(...ALLOWED_TYPES).map(type => [{ tagName: "input", type: type.toUpperCase() }, true]),
  gen.constantFrom(...REJECTED_TYPES).map(type => [{ tagName: "INPUT", type }, false]),
  gen.constantFrom(...REJECTED_TYPES).map(type => [{ tagName: "input", type: type.toUpperCase() }, false]),
  gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }).map(type => [{ tagName: "INPUT", type: `x-${type}` }, true]),
);

propTest("isKeyboardField accepts text-entry controls and rejects the rest", property(fieldGen, gen.bool(), ([element, expected], markReadOnly) => {
  expect(isKeyboardField(element), "tag-and-type-table").toBe(expected);
  expect(isKeyboardField({ ...element, [markReadOnly ? "readOnly" : "disabled"]: true }), "disabled-or-readonly-is-never-a-field").toBe(false);
  expect(isKeyboardField({ ...element }), "same-element-same-answer").toBe(expected);
}));

propTest("isKeyboardField rejects anything that is not an element object", property(gen.constantFrom(null, undefined, "INPUT", 0, true, []), (value) => {
  expect(isKeyboardField(value), "non-element").toBe(false);
}));


const viewportGen = gen.tuple(
  gen.int({ min: 0, max: 1200 }),
  gen.int({ min: 0, max: 1200 }),
  gen.int({ min: 0, max: 300 }),
  gen.constantFrom(0.5, 1, 1.05, 1.06, 2),
  gen.bool(),
);

propTest("measureVisualViewport reports an integer inset that conserves the window height", property(viewportGen, ([innerHeight, vvHeight, offsetTop, scale, hasVv]) => {
  const win = hasVv ? { innerHeight, visualViewport: { height: vvHeight, offsetTop, scale } } : { innerHeight, visualViewport: null };
  const measured = measureVisualViewport(win);
  expect(Number.isInteger(measured.inset) && Number.isInteger(measured.height), "pixel-integers").toBe(true);
  expect(measured.inset >= 0 && measured.height >= 0, "never-negative").toBe(true);
  if (!hasVv) {
    expect(measured.inset, "no-visual-viewport-no-inset").toBe(0);
    expect(measured.height, "no-visual-viewport-window-height").toBe(innerHeight);
    return;
  }
  expect(measured.height, "reports-the-viewport-height").toBe(vvHeight > 0 ? vvHeight : innerHeight);
  if (scale > 1.05) {
    expect(measured.inset, "pinch-zoom-is-not-a-keyboard").toBe(0);
    return;
  }
  const covered = measured.height + measured.inset + offsetTop;
  if (measured.inset > 0) expect(covered, "height-plus-inset-fills-the-window").toBe(innerHeight);
  else expect(covered >= innerHeight, "no-inset-means-nothing-is-hidden").toBe(true);
}));

propTest("a taller visual viewport never asks for a bigger inset", property(gen.int({ min: 0, max: 1200 }), gen.int({ min: 1, max: 1000 }), gen.int({ min: 0, max: 300 }), (innerHeight, vvHeight, offsetTop) => {
  const taller = vvHeight + 200;
  const low = measureVisualViewport({ innerHeight, visualViewport: { height: vvHeight, offsetTop, scale: 1 } });
  const high = measureVisualViewport({ innerHeight, visualViewport: { height: taller, offsetTop, scale: 1 } });
  expect(low.inset >= high.inset, "inset-shrinks-with-a-taller-viewport").toBe(true);
  expect(high.height >= low.height, "height-grows-with-the-viewport").toBe(true);
  const stillHidden = Math.max(0, innerHeight - offsetTop - low.height);
  expect(low.inset - high.inset, "inset-follows-the-height-it-lost").toBe(Math.min(high.height - low.height, stillHidden));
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

