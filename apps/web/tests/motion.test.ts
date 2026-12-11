import { expect } from "bun:test";
import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToString } from "react-dom/server";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { CHART_DRAW_MS, CHART_EASING, COUNT_UP_MS, chartMotionProps, countUpText, countUpValue, datasetKey, easeOutCubic, parseCountUpText, prefersReducedMotion, startCountUp, subscribeReducedMotion } from "../app/lib/motion.js";
import { usePrefersReducedMotion } from "../app/lib/useMotion.js";
import { money } from "../app/lib/format.js";

const text = path => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");

function withMatchMedia(matches) {
  const listeners = new Set();
  const query = {
    matches,
    addEventListener: (_, callback) => listeners.add(callback),
    removeEventListener: (_, callback) => listeners.delete(callback),
  };
  const previous = globalThis.window;
  globalThis.window = { matchMedia: media => Object.assign(query, { media }) };
  return { query, listeners, restore: () => { if (previous === undefined) delete globalThis.window; else globalThis.window = previous; } };
}

propTest("reduced-motion preference follows prefers-reduced-motion and defaults to reduced without matchMedia", property(gen.bool(), (matches) => {
  const env = withMatchMedia(matches);
  try {
    expect(prefersReducedMotion()).toBe(matches);
    expect(env.query.media).toBe("(prefers-reduced-motion: reduce)");
  } finally {
    env.restore();
  }
}).example([true]));

propTest("reduced-motion pins the original cases", property(gen.constant(0), () => {
  const reduced = withMatchMedia(true);
  expect(prefersReducedMotion()).toBe(true);
  expect(reduced.query.media).toBe("(prefers-reduced-motion: reduce)");
  reduced.restore();
  const full = withMatchMedia(false);
  expect(prefersReducedMotion()).toBe(false);
  full.restore();
  expect(prefersReducedMotion()).toBe(true);
}));

propTest("subscribing to the reduced-motion preference registers and removes one change listener", property(gen.constant(0), () => {
  const env = withMatchMedia(false);
  const callback = () => {};
  const unsubscribe = subscribeReducedMotion(callback);
  expect(env.listeners.size).toBe(1);
  unsubscribe();
  expect(env.listeners.size).toBe(0);
  expect(() => subscribeReducedMotion(callback)()).not.toThrow();
  env.restore();
  expect(() => subscribeReducedMotion(callback)()).not.toThrow();
}));

propTest("the reduced-motion hook renders reduced on the server so nothing animates before hydration", property(gen.constant(0), () => {
  function Probe() { return createElement("i", null, String(usePrefersReducedMotion())); }
  expect(renderToString(createElement(Probe))).toMatch(/true/);
}));

propTest("chart motion props animate over the chart duration only when active", property(gen.bool(), (active) => {
  const props = chartMotionProps(active);
  expect(props.isAnimationActive).toBe(active);
  expect(props.animationBegin).toBe(0);
  expect(props.animationDuration).toBe(CHART_DRAW_MS);
  expect(props.animationEasing).toBe(CHART_EASING);
  const done = () => {};
  expect(chartMotionProps(true, done).onAnimationEnd).toBe(done);
  expect(CHART_DRAW_MS >= 500 && CHART_DRAW_MS <= 800).toBe(true);
  expect(COUNT_UP_MS >= 600 && COUNT_UP_MS <= 900).toBe(true);
}));

propTest("chart motion props pin the original cases", property(gen.constant(0), () => {
  expect(chartMotionProps(true)).toEqual({ isAnimationActive: true, animationBegin: 0, animationDuration: CHART_DRAW_MS, animationEasing: CHART_EASING });
  const done = () => {};
  expect(chartMotionProps(true, done).onAnimationEnd).toBe(done);
  expect(chartMotionProps(false).isAnimationActive).toBe(false);
  expect(CHART_DRAW_MS >= 500 && CHART_DRAW_MS <= 800).toBe(true);
  expect(COUNT_UP_MS >= 600 && COUNT_UP_MS <= 900).toBe(true);
  expect(text("app/styles/01-tokens-and-base.css")).toMatch(new RegExp(`--motion-chart: ${CHART_DRAW_MS}ms;`));
}));

propTest("the dataset key is stable for equal data and changes with the data", property(gen.record({
  a: gen.int({ min: 0, max: 1000000 }),
  b: gen.string({ maxLength: 4, charset: "alphanumeric" }),
}), (value) => {
  expect(datasetKey([{ a: value.a, b: value.b }])).toBe(datasetKey([{ a: value.a, b: value.b }]));
  expect(datasetKey([{ a: value.a }])).not.toBe(datasetKey([{ a: value.a + 1 }]));
  expect(datasetKey(undefined)).toBe(datasetKey(null));
  expect(datasetKey(undefined)).toBe("null");
}));

propTest("easing starts at zero, ends at one and never overshoots", property(gen.int({ min: 0, max: 4 }), (probe) => {
  expect(easeOutCubic(0)).toBe(0);
  expect(easeOutCubic(1)).toBe(1);
  expect(easeOutCubic(2)).toBe(1);
  expect(easeOutCubic(-1)).toBe(0);
  let previous = 0;
  for (let step = 1; step <= 20; step++) {
    const value = easeOutCubic(step / 20);
    expect(value >= previous && value <= 1).toBe(true);
    expect(value).toBe(1 - Math.pow(1 - step / 20, 3));
    previous = value;
  }
  expect(countUpValue(100, 900, 1)).toBe(900);
  expect(countUpValue(100, 900, 0)).toBe(100);
  expect(countUpValue(900, 100, 0.5)).toBeLessThan(900);
  expect(countUpValue(900, 100, 0.5)).toBeGreaterThan(100);
}));

const moneyValueGen = gen.oneOf(
  gen.int({ min: -999999999999, max: 999999999999 }),
  gen.stringOf(gen.oneOf(gen.char({ charset: "alphanumeric" }), gen.constant(".")), { minLength: 0, maxLength: 14 }),
);

function safeMoneyString(value) {
  if (typeof value === "number") return String(value);
  return value;
}

propTest("every formatted amount round-trips through the count-up text exactly", property(gen.int({ min: -999999999999, max: 999999999999 }), (value) => {
  const formatted = money(String(value));
  const parsed = parseCountUpText(formatted);
  expect(parsed).not.toBeNull();
  expect(countUpText(parsed, parsed.value)).toBe(formatted);
}).example([0]));

propTest("count-up text pins the original round-trip cases", property(gen.constant(0), () => {
  for (const value of ["0", "7", "999", "1000", "6796525", "-6796525", "123456789012", "-1", "12345.67"]) {
    const formatted = money(value);
    const parsed = parseCountUpText(formatted);
    expect(parsed).not.toBeNull();
    expect(countUpText(parsed, parsed.value)).toBe(formatted);
  }
  const signed = parseCountUpText("+Rp 1.250.000");
  expect(countUpText(signed, signed.value)).toBe("+Rp 1.250.000");
  expect(parseCountUpText("—")).toBeNull();
  expect(parseCountUpText("Rp 99999999999999999999")).toBeNull();
  expect(parseCountUpText(null)).toBeNull();
  expect(parseCountUpText("")).toBeNull();
}));

propTest("intermediate count-up frames keep the currency shape", property(gen.constant(0), () => {
  const parsed = parseCountUpText(money("-6796525"));
  expect(parsed.value).toBe(-6796525);
  expect(countUpText(parsed, -1234.4)).toBe(money("-1234"));
  expect(countUpText(parsed, 1234.4)).toBe(money("1234"));
  expect(countUpText(parsed, -0.4)).toBe(money("0"));
  const plus = parseCountUpText("+Rp 1.250.000");
  expect(plus.value).toBe(1250000);
  expect(countUpText(plus, 800.2)).toBe("+Rp 800");
  expect(countUpText(plus, 0.2)).toBe("Rp 0");
  expect(countUpText(plus, -300)).toBe("−Rp 300");
}));

function fakeClock() {
  let time = 0;
  let queue = [];
  let nextHandle = 1;
  return {
    now: () => time,
    schedule: callback => { const handle = nextHandle++; queue.push([handle, callback]); return handle; },
    cancel: handle => { queue = queue.filter(([id]) => id !== handle); },
    advance: ms => { time += ms; const due = queue; queue = []; for (const [, callback] of due) callback(); },
    pending: () => queue.length,
  };
}

propTest("the count-up always finishes on the exact target, even if frames are skipped", property(gen.int({ min: 1, max: 10000000 }), gen.int({ min: 1, max: 10000000 }), (fromRaw, toRaw) => {
  const clock = fakeClock();
  const frames = [];
  let done = 0;
  startCountUp({ from: fromRaw, to: toRaw, duration: COUNT_UP_MS, onFrame: value => frames.push(value), onDone: () => { done += 1; }, ...clock });
  clock.advance(100);
  clock.advance(300);
  const lo = Math.min(fromRaw, toRaw), hi = Math.max(fromRaw, toRaw);
  frames.slice(0, -1).forEach(value => {
    expect(value >= lo && value <= hi).toBe(true);
  });
  if (frames.length > 1) {
    for (let index = 1; index < frames.length; index++) {
      if (toRaw >= fromRaw) expect(frames[index] >= frames[index - 1]).toBe(true);
    }
  }
  expect(done).toBe(0);
  clock.advance(10000);
  expect(frames.at(-1)).toBe(toRaw);
  expect(done).toBe(1);
  expect(clock.pending()).toBe(0);
}).example([0, 6796525]));

propTest("the count-up finishes exactly on the original upward run", property(gen.constant(0), () => {
  const clock = fakeClock();
  const frames = [];
  let done = 0;
  startCountUp({ from: 0, to: 6796525, duration: COUNT_UP_MS, onFrame: value => frames.push(value), onDone: () => { done += 1; }, ...clock });
  clock.advance(100);
  clock.advance(300);
  expect(frames.every((value, index) => index === 0 || value >= frames[index - 1])).toBe(true);
  expect(frames.at(-1) > 0 && frames.at(-1) < 6796525).toBe(true);
  expect(done).toBe(0);
  clock.advance(10000);
  expect(frames.at(-1)).toBe(6796525);
  expect(done).toBe(1);
  expect(clock.pending()).toBe(0);
}));

propTest("a cancelled count-up emits nothing and never reports done", property(gen.int({ min: 1, max: 100000 }), (toRaw) => {
  const clock = fakeClock();
  const frames = [];
  let done = 0;
  const cancel = startCountUp({ from: 0, to: toRaw, duration: 800, onFrame: value => frames.push(value), onDone: () => { done += 1; }, ...clock });
  clock.advance(200);
  cancel();
  const emitted = frames.length;
  clock.advance(5000);
  expect(frames.length).toBe(emitted);
  expect(done).toBe(0);
}).example([500]));

function runCountUp(fromText, toText) {
  const from = parseCountUpText(fromText);
  const to = parseCountUpText(toText);
  const clock = fakeClock();
  const frames = [];
  startCountUp({ from: from.value, to: to.value, duration: 800, onFrame: value => frames.push(value), onDone: () => {}, ...clock });
  for (let step = 0; step < 40; step += 1) clock.advance(25);
  return { to, frames };
}

const crossingGen = gen.record({
  from: gen.int({ min: -9000000, max: 9000000 }),
  to: gen.int({ min: -9000000, max: 9000000 }),
});

propTest("count-up frames always render the formatted rounded value with a matching sign", property(crossingGen, (value) => {
  const { to, frames } = runCountUp(money(String(value.from)), money(String(value.to)));
  expect(frames.length > 3).toBe(true);
  for (const frame of frames) {
    const rendered = countUpText(to, frame);
    const rounded = Math.round(frame);
    expect(rendered).toBe(money(String(rounded)));
    expect(rendered.startsWith("−")).toBe(rounded < 0);
  }
  expect(countUpText(to, frames.at(-1))).toBe(money(String(value.to)));
}).example([{ from: 5000000, to: -2000000 }]));

propTest("count-up sign pins the original crossings", property(gen.constantFrom(
  "5000000|-2000000",
  "-3000000|4500000",
  "-6796525|-1200000",
  "1200000|6796525",
), (pair) => {
  const [fromAmount, toAmount] = pair.split("|");
  const { to, frames } = runCountUp(money(fromAmount), money(toAmount));
  expect(frames.length > 3).toBe(true);
  for (const frame of frames) {
    const rendered = countUpText(to, frame);
    const rounded = Math.round(frame);
    expect(rendered).toBe(money(String(rounded)));
    expect(rendered.startsWith("−")).toBe(rounded < 0);
  }
  expect(countUpText(to, frames.at(-1))).toBe(money(toAmount));
}));

propTest("a count-up that crosses zero passes through zero instead of flipping the sign early", property(gen.constant(0), () => {
  const { to, frames } = runCountUp(money("5000000"), money("-2000000"));
  const rendered = frames.map(value => countUpText(to, value));
  expect(rendered.at(0).startsWith("−")).toBe(false);
  expect(rendered.at(-1).startsWith("−")).toBe(true);
  const firstNegative = rendered.findIndex(item => item.startsWith("−"));
  expect(firstNegative > 0).toBe(true);
  expect(rendered.slice(0, firstNegative).every(item => !item.startsWith("−"))).toBe(true);
  expect(rendered.slice(firstNegative).every(item => item.startsWith("−"))).toBe(true);
}));

propTest("counting down lands exactly on the lower target", property(gen.int({ min: 1, max: 100000 }), (fromRaw) => {
  const clock = fakeClock();
  const frames = [];
  const to = Math.max(0, fromRaw - 750);
  startCountUp({ from: fromRaw, to, duration: 800, onFrame: value => frames.push(value), onDone: () => {}, ...clock });
  clock.advance(400);
  clock.advance(4000);
  expect(frames.at(-1)).toBe(to);
}).example([1000]));
