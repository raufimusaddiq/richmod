import { expect } from "bun:test";
import { existsSync, readdirSync } from "node:fs";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { matchRoute, routePaths } from "../app/routes.js";
import { routeMeta } from "../app/lib/siteMeta.js";
import { isPlainLeftClick, normalizePath } from "../app/router/location.js";

const pathGen = gen.stringOf(gen.oneOf(gen.char({ charset: "alphanumeric" }), gen.constant("-"), gen.constant("_")), { maxLength: 12 }).map(text => `/${text}`);

propTest("normalizePath strips trailing slashes except the root", property(pathGen, gen.int({ min: 0, max: 4 }), (path, slashes) => {
  const result = normalizePath(`${path}${"/".repeat(slashes)}`);
  expect(result.endsWith("/") ? result === "/" : !result.endsWith("/")).toBe(true);
  expect(normalizePath(result)).toBe(result);
  expect(result.replace(/\/+$/, "") || "/").toBe(path.replace(/\/+$/, "") || "/");
}).example(["/transactions/", 1]).example(["/", 0]));

propTest("isPlainLeftClick is true only for button 0 without modifiers", property(gen.int({ min: 0, max: 3 }), gen.bool(), gen.bool(), gen.bool(), gen.bool(), (button, metaKey, ctrlKey, shiftKey, altKey) => {
  expect(isPlainLeftClick({ button, metaKey, ctrlKey, shiftKey, altKey })).toBe(button === 0 && !metaKey && !ctrlKey && !shiftKey && !altKey);
}).example([0, false, false, false, false]).example([1, false, false, false, false]));

const modifierGen = gen.constantFrom("metaKey", "ctrlKey", "shiftKey", "altKey");

propTest("isPlainLeftClick pins the original cases", property(modifierGen, (modifier) => {
  expect(isPlainLeftClick({ button: 0 })).toBe(true);
  expect(isPlainLeftClick({ button: 0, [modifier]: true })).toBe(false);
  expect(isPlainLeftClick({ button: 1 })).toBe(false);
}));

propTest("every route in the table has a component or redirect and metadata", property(gen.constant(0), () => {
  expect([...routePaths].sort()).toEqual(Object.keys(routeMeta).sort());
  for (const path of routePaths) {
    const route = matchRoute(path);
    expect(Boolean(route.redirect) || typeof route.component === "function", path).toBe(true);
    expect(Boolean(route.title && route.description), path).toBe(true);
  }
  expect(matchRoute("/definitely-missing").title).toBe("Halaman tidak ditemukan · Richmod");
  expect(matchRoute("/definitely-missing").redirect).toBeUndefined();
  expect(matchRoute("/actions").redirect).toBe("/inbox?view=actions");
  expect(matchRoute("/reviews").redirect).toBe("/inbox?view=transactions");
}));

propTest("every page.js route directory on disk is registered and resolves", property(gen.constant(0), () => {
  const appDir = new URL("../app/", import.meta.url);
  expect(existsSync(new URL("page.js", appDir))).toBe(true);
  expect(typeof matchRoute("/").component).toBe("function");
  for (const entry of readdirSync(appDir, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    if (existsSync(new URL(`${entry.name}/page.js`, appDir))) {
      const routePath = `/${entry.name}`;
      expect(routePath in routeMeta, `${routePath} must be registered in siteMeta.routeMeta`).toBe(true);
      expect(typeof matchRoute(routePath).component, `${routePath} must resolve to a component`).toBe("function");
    }
  }
}));
