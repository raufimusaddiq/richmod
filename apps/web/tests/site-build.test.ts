import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { afterAll } from "bun:test";
import { routeMeta } from "../app/lib/siteMeta.js";
import { PINNED_REDIRECT_ROUTES, REDIRECT_ROUTES, ROUTES, ROOT_TITLE, splashDevices, buildWeb3Site } from "./support/web3-site-build.mjs";

const built = buildWeb3Site("bun");
afterAll(() => built.cleanup());

function requireBuilt() {
  return built;
}

propTest("hashed assets are the only files under /assets and every page references them", property(gen.constant(0), () => {
  const { site, page, pageFor, assets } = requireBuilt();
  expect(site.script).toMatch(/^\/assets\/main-[a-z0-9]+\.js$/);
  expect(site.stylesheet).toMatch(/^\/assets\/main-[a-z0-9]+\.css$/);
  expect(assets).toEqual([site.script, site.stylesheet].map(name => name.replace("/assets/", "")).sort());
  for (const path of [...ROUTES, "/404"]) {
    const html = path === "/404" ? page("404.html") : pageFor(path);
    expect(html.includes(`href="${site.stylesheet}"`)).toBe(true);
    expect(html.includes(`<script type="module" src="${site.script}"></script>`)).toBe(true);
  }
}));

propTest("every route bakes its title, description and the shared social head", property(gen.constant(0), () => {
  const { pageFor, head, tag } = requireBuilt();
  for (const path of ROUTES) {
    const meta = routeMeta[path];
    const html = pageFor(path);
    expect(tag(html, /<title>([^<]*)<\/title>/)).toBe(meta.title ?? ROOT_TITLE);
    expect(head(html)).toMatch(/<meta name="description" content="[^"]+"\/>/);
    expect(tag(html, /<meta property="og:title" content="([^"]*)"/)).toBe(ROOT_TITLE);
    expect(tag(html, /<meta name="twitter:card" content="([^"]*)"/)).toBe("summary_large_image");
    expect(tag(html, /<meta property="og:image" content="([^"]*)"/)).toMatch(/^https:\/\/finance\.musaddiqr\.com\/opengraph-image\?[0-9a-f]{16}$/);
    expect(tag(html, /<meta name="viewport" content="([^"]*)"/)).toBe("width=device-width, initial-scale=1, viewport-fit=cover");
    expect(tag(html, /<meta name="theme-color" content="([^"]*)"/)).toBe("#245C54");
    expect(head(html).includes('<link rel="manifest" href="/manifest.webmanifest"/>')).toBe(true);
    expect(head(html).includes('<link rel="icon" href="/icon.svg" type="image/svg+xml"/>')).toBe(true);
    expect(head(html).includes('<meta name="apple-mobile-web-app-capable" content="yes"/>')).toBe(true);
    expect(head(html).split('rel="apple-touch-startup-image"').length - 1).toBe(splashDevices.length);
  }
}));

propTest("the 404 page is noindex, titled, and rendered without a route", property(gen.constant(0), () => {
  const { page, head, tag } = requireBuilt();
  const html = page("404.html");
  expect(head(html).includes('<meta name="robots" content="noindex"/>')).toBe(true);
  expect(tag(html, /<title>([^<]*)<\/title>/)).toBe("Halaman tidak ditemukan · Richmod");
  expect(html).toMatch(/<h1>Halaman tidak ditemukan<\/h1>/);
}));

const PRERENDERED = [
  ["/privacy", /<h1>Kebijakan Privasi<\/h1>/],
  ["/terms", /<h1>Ketentuan Layanan<\/h1>/],
  ["/invite", /<h1>Aktifkan akun<\/h1>/],
];
const SHELL_STATUS = ["/", "/login", "/transactions", "/documents", "/household", "/inbox", "/settings"];
const SHELL_LOADING = ["/analytics", "/wealth", "/admin"];

propTest("public pages prerender content, app shells prerender a loading state", property(gen.constantFrom(
  ...PRERENDERED.map(([path]) => `content|${path}`),
  ...SHELL_STATUS.map(path => `status|${path}`),
  ...SHELL_LOADING.map(path => `loading|${path}`),
), (choice) => {
  const { pageFor } = requireBuilt();
  const [kind, path] = choice.split("|");
  if (kind === "content") {
    const pattern = PRERENDERED.find(([candidate]) => candidate === path)[1];
    expect(pageFor(path)).toMatch(pattern);
  } else if (kind === "status") {
    expect(pageFor(path)).toMatch(/role="status"/);
  } else {
    expect(pageFor(path)).toMatch(/Memuat…/);
  }
}));

propTest("the legacy redirect pages are exactly the pinned paths and prerender an empty root", property(gen.constantFrom(...PINNED_REDIRECT_ROUTES), (path) => {
  const { pageFor } = requireBuilt();
  expect(REDIRECT_ROUTES).toEqual(["/actions", "/reviews"]);
  expect(pageFor(path)).toMatch(/<div id="root"><\/div>/);
}));

const STATIC_FILES = ["manifest.webmanifest", "sw.js", "build-id.txt", "icon.svg", "icons/icon-192.png", "fonts/inter-latin.woff2"];

propTest("static files are copied and the opengraph image keeps its public URL as a PNG", property(gen.constantFrom(...STATIC_FILES, "opengraph-image", "build-id"), (choice) => {
  const { existsAsFile, readBytes, site } = requireBuilt();
  if (choice === "opengraph-image") {
    const og = readBytes("opengraph-image");
    expect(og.subarray(1, 4).toString()).toBe("PNG");
    expect(og.readUInt32BE(16)).toBe(1200);
    expect(og.readUInt32BE(20)).toBe(630);
  } else if (choice === "build-id") {
    expect(readBytes("build-id.txt").toString()).toBe(`${site.buildId}\n`);
  } else {
    expect(existsAsFile(choice)).toBe(true);
  }
}));

propTest("nothing from the old framework ships in the bundle", property(gen.constant(0), () => {
  const { topLevel, readScript } = requireBuilt();
  for (const name of topLevel) {
    expect(name.startsWith("_next")).toBe(false);
    expect(name.startsWith("__next")).toBe(false);
  }
  expect(readScript()).not.toMatch(/__next_f|NEXT_REDIRECT/);
}));
