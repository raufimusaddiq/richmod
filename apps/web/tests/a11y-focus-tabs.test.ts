import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { nextTabIndex, trapTarget } from "../app/lib/focusTrap.js";
import { SETTINGS_SECTIONS } from "../app/lib/settingsTabs.js";

const itemsGen = gen.array(gen.string({ minLength: 1, maxLength: 4, charset: "alphanumeric" }).map(value => `i-${value}`), { maxLength: 8 });

propTest("trapTarget wraps only at the edges and outside the container", property(itemsGen, gen.int({ min: 0, max: 7 }), gen.bool(), (items, pick, shiftKey) => {
  const active = items.length ? items[pick % items.length] : "x";
  const first = items[0];
  const last = items[items.length - 1];
  const result = trapTarget(items, active, shiftKey);
  if (!items.length) expect(result).toBeNull();
  else if (shiftKey) expect(result).toBe(active === first ? last : null);
  else expect(result).toBe(active === last ? first : null);
  expect(trapTarget(items, "outside", false)).toBe(items.length ? first : null);
  expect(trapTarget(items, "outside", true)).toBe(items.length ? last : null);
  expect(trapTarget([], "x", false, "box")).toBe("box");
}));

propTest("trapTarget pins the original cases", property(gen.constant(0), () => {
  const items = ["a", "b", "c"];
  expect(trapTarget(items, "c", false)).toBe("a");
  expect(trapTarget(items, "a", true)).toBe("c");
  expect(trapTarget(items, "b", false)).toBeNull();
  expect(trapTarget(items, "b", true)).toBeNull();
  expect(trapTarget(items, "outside", false)).toBe("a");
  expect(trapTarget(items, "outside", true)).toBe("c");
  expect(trapTarget([], "x", false, "box")).toBe("box");
}));

const keyGen = gen.constantFrom("ArrowRight", "ArrowLeft", "Home", "End", "a", "Tab", "Escape");

propTest("nextTabIndex implements the tablist arrow, Home and End keys", property(keyGen, gen.int({ min: -2, max: 8 }), gen.int({ min: 0, max: 8 }), (key, index, count) => {
  const expected = !count
    ? null
    : key === "ArrowRight"
      ? (index + 1) % count
      : key === "ArrowLeft"
        ? (index - 1 + count) % count
        : key === "Home"
          ? 0
          : key === "End"
            ? count - 1
            : null;
  expect(nextTabIndex(key, index, count)).toBe(expected);
}));

propTest("nextTabIndex pins the original cases", property(gen.constant(0), () => {
  expect(nextTabIndex("ArrowRight", 3, 4)).toBe(0);
  expect(nextTabIndex("ArrowLeft", 0, 4)).toBe(3);
  expect(nextTabIndex("Home", 2, 4)).toBe(0);
  expect(nextTabIndex("End", 0, 4)).toBe(3);
  expect(nextTabIndex("a", 0, 4)).toBeNull();
  expect(nextTabIndex("ArrowRight", 0, 0)).toBeNull();
}));

propTest("settings jump links point at the documented section ids", property(gen.constant(0), () => {
  const links = SETTINGS_SECTIONS.map(([id]) => id);
  expect(links).toContain("akun-kekayaan");
  expect(links).toContain("status-pemrosesan");
  expect(links).not.toContain("akun-wealth");
  expect(new Set(links).size).toBe(links.length);
  for (const [id, tab] of SETTINGS_SECTIONS) {
    expect(typeof id).toBe("string");
    expect(typeof tab).toBe("string");
    expect(id.length).toBeGreaterThan(0);
    expect(tab.length).toBeGreaterThan(0);
  }
}));
