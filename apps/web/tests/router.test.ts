import { expect } from "bun:test";
import { existsSync, readdirSync } from "node:fs";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { matchRoute } from "../app/routes.js";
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


const routePaths = Object.keys(routeMeta);
const pageDirs = readdirSync(new URL("../app/", import.meta.url), { withFileTypes: true })
  .filter(entry => entry.isDirectory() && existsSync(new URL(`${entry.name}/page.js`, new URL("../app/", import.meta.url))))
  .map(entry => `/${entry.name}`);

propTest("every route in the table has a component or redirect and metadata", property(gen.int({ min: 0, max: routePaths.length - 1 }), gen.string({ maxLength: 16, charset: "alphanumeric" }), (index, probe) => {
  const path = routePaths[index];
  const route = matchRoute(path);
  expect(Boolean(route.redirect) || typeof route.component === "function", path).toBe(true);
  expect(Boolean(route.title && route.description), path).toBe(true);
  const missing = `/definitely-missing-${probe}`;
  expect(matchRoute(missing).title).toBe("Halaman tidak ditemukan · Richmod");
  expect(matchRoute(missing).redirect).toBeUndefined();
  expect(matchRoute("/actions").redirect).toBe("/inbox?view=actions");
  expect(matchRoute("/reviews").redirect).toBe("/inbox?view=transactions");
})
  .example([0, "x"])
  .example([routePaths.length - 1, "y"]));

propTest("every page.js route directory on disk is registered and resolves", property(gen.int({ min: 0, max: pageDirs.length - 1 }), (index) => {
  const appDir = new URL("../app/", import.meta.url);
  expect(existsSync(new URL("page.js", appDir))).toBe(true);
  expect(typeof matchRoute("/").component).toBe("function");
  const routePath = pageDirs[index];
  expect(routePath in routeMeta, `${routePath} must be registered in siteMeta.routeMeta`).toBe(true);
  expect(typeof matchRoute(routePath).component, `${routePath} must resolve to a component`).toBe("function");
})
  .example([0])
  .example([pageDirs.length - 1]));
