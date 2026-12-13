import { expect, test } from "bun:test";
import { createElement } from "react";
import { renderToString } from "react-dom/server";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { CHART_DRAW_MS, CHART_EASING, COUNT_UP_MS, chartMotionProps, countUpText, countUpValue, datasetKey, easeOutCubic, parseCountUpText, prefersReducedMotion, startCountUp, subscribeReducedMotion } from "../app/lib/motion.js";
import { usePrefersReducedMotion } from "../app/lib/useMotion.js";
import { money } from "../app/lib/format.js";
import { reportMoney } from "../app/lib/reportMoney.js";

propTest("report values preserve every rupiah and animate only safe integers", property(
  gen.int({ min: -99999, max: 99999 }), gen.constantFrom(1, 10000, 10000000, 10000000000), gen.constantFrom(-1, 0, 1),
  (units, scale, offset) => {
    const amount = BigInt(units) * BigInt(scale) + BigInt(offset);
    const label = reportMoney(amount);
    expect(reportMoney(String(amount))).toBe(label);
    const parts = /^(−?)Rp([\d.]+)(?:,(\d{1,2}))?(?: (juta|miliar|triliun))?$/.exec(label);
    expect(parts).not.toBeNull();
    const [, sign, whole, fraction = "", suffix] = parts!;
    const factor = { juta: 1000000n, miliar: 1000000000n, triliun: 1000000000000n }[suffix] ?? 1n;
    const hundredths = BigInt(whole.replaceAll(".", "") + fraction.padEnd(2, "0"));
    expect(hundredths * factor * (sign ? -1n : 1n)).toBe(amount * 100n);
    if (Math.abs(units) >= 100 && offset === 0 && scale > 1) expect(factor).toBeGreaterThanOrEqual(BigInt(scale) * 100n);
    const parsed = parseCountUpText(label);
    expect(parsed?.value).toBe(Number(amount));
    expect(countUpText(parsed, parsed.value)).toBe(label);
    if (suffix) expect(countUpText(parsed, 0)).toBe(`Rp0 ${suffix}`);
    const unsafe = 9007199254740993n + BigInt(Math.abs(units));
    expect(parseCountUpText(reportMoney(unsafe))).toBeNull();
  }
).example([488, 10000, 0]).example([389, 10000, 1]));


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


test("subscribing to the reduced-motion preference registers and removes one change listener", () => {
  const env = withMatchMedia(false);
  const callback = () => {};
  const unsubscribe = subscribeReducedMotion(callback);
  expect(env.listeners.size).toBe(1);
  unsubscribe();
  expect(env.listeners.size).toBe(0);
  expect(() => subscribeReducedMotion(callback)()).not.toThrow();
  env.restore();
  expect(() => subscribeReducedMotion(callback)()).not.toThrow();
});

test("the reduced-motion hook renders reduced on the server so nothing animates before hydration", () => {
  function Probe() { return createElement("i", null, String(usePrefersReducedMotion())); }
  expect(renderToString(createElement(Probe))).toMatch(/true/);
});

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

propTest("every formatted amount round-trips through the count-up text exactly", property(gen.int({ min: -999999999999, max: 999999999999 }), (value) => {
  const formatted = money(String(value));
  const parsed = parseCountUpText(formatted);
  expect(parsed).not.toBeNull();
  expect(countUpText(parsed, parsed.value)).toBe(formatted);
}).example([0]));


test("intermediate count-up frames keep the currency shape", () => {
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
});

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

test("the count-up finishes exactly on the original upward run", () => {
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
});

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



propTest("counting down lands exactly on the lower target", property(gen.int({ min: 1, max: 100000 }), (fromRaw) => {
  const clock = fakeClock();
  const frames = [];
  const to = Math.max(0, fromRaw - 750);
  startCountUp({ from: fromRaw, to, duration: 800, onFrame: value => frames.push(value), onDone: () => {}, ...clock });
  clock.advance(400);
  clock.advance(4000);
  expect(frames.at(-1)).toBe(to);
}).example([1000]));
