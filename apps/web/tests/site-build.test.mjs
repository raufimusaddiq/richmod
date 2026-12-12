import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, readdirSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { buildSite } from "../scripts/build.mjs";
import { routeMeta } from "../app/lib/siteMeta.js";
import { splashDevices } from "../scripts/splash-devices.mjs";

const outDir = mkdtempSync(join(tmpdir(), "richmod-site-"));
const site = await buildSite({ mode: "production", outDir, quiet: true });
const page = name => readFileSync(join(outDir, name), "utf8");
const pageFor = path => page(path === "/" ? "index.html" : `${path.slice(1)}.html`);
const head = html => html.slice(html.indexOf("<head>"), html.indexOf("</head>"));
const rootTitle = "Richmod · Keuangan keluarga, tanpa menebak";
const tag = (html, pattern) => head(html).match(pattern)?.[1];

test.after(() => rmSync(outDir, { recursive: true, force: true }));

const assetNames = () => readdirSync(join(outDir, "assets")).sort();
const scriptNames = () => assetNames().filter(name => name.endsWith(".js"));
const entryScripts = () => scriptNames().filter(name => /^main-[a-z0-9]+\.js$/.test(name));

test("exactly one hashed main script and one hashed stylesheet are linked per page, with every emitted JS chunk hashed and shipped", () => {
  assert.match(site.script, /^\/assets\/main-[a-z0-9]+\.js$/);
  assert.match(site.stylesheet, /^\/assets\/main-[a-z0-9]+\.css$/);
  const names = assetNames();
  const scripts = scriptNames();
  assert.ok(scripts.length > 1, `code splitting ships lazy chunks alongside the entry (${scripts.length} scripts)`);
  for (const name of scripts) assert.match(name, /^[^/]+-[a-z0-9]{6,}\.js$/i, `${name} is a hashed JS chunk`);
  assert.deepEqual(entryScripts(), [site.script.replace("/assets/", "")], "exactly one main entry script ships");
  assert.deepEqual(names.filter(name => name.endsWith(".css")), [site.stylesheet.replace("/assets/", "")], "exactly one stylesheet ships");
  assert.deepEqual(names, [...scripts, site.stylesheet.replace("/assets/", "")].sort(), "assets are exactly the hashed JS chunks plus the stylesheet");
  const entryName = site.script.replace("/assets/", "");
  const reachable = new Set([entryName]);
  const queue = [entryName];
  while (queue.length) {
    const current = queue.shift();
    const source = readFileSync(join(outDir, "assets", current), "utf8");
    for (const name of scripts) {
      if (reachable.has(name)) continue;
      if (source.includes(`./${name}`) || source.includes(`/${name}`)) {
        reachable.add(name);
        queue.push(name);
      }
    }
  }
  assert.deepEqual([...reachable].sort(), scripts, "every JS chunk is reachable through the chunk graph from the entry script");
  for (const path of [...Object.keys(routeMeta), "/404"]) {
    const html = path === "/404" ? page("404.html") : pageFor(path);
    assert.ok(html.includes(`href="${site.stylesheet}"`), path);
    const linked = [...html.matchAll(/<script type="module" src="([^"]+)"><\/script>/g)].map(match => match[1]);
    assert.deepEqual(linked, [site.script], `${path} links exactly the main script`);
  }
});

test("every route bakes its own title and description, and keeps the root social head", () => {
  for (const [path, meta] of Object.entries(routeMeta)) {
    const html = pageFor(path);
    assert.equal(tag(html, /<title>([^<]*)<\/title>/), meta.title ?? rootTitle, path);
    assert.match(head(html), /<meta name="description" content="[^"]+"\/>/, path);
    assert.equal(tag(html, /<meta property="og:title" content="([^"]*)"/), rootTitle, path);
    assert.equal(tag(html, /<meta name="twitter:card" content="([^"]*)"/), "summary_large_image", path);
    assert.match(tag(html, /<meta property="og:image" content="([^"]*)"/), /^https:\/\/finance\.musaddiqr\.com\/opengraph-image\?[0-9a-f]{16}$/, path);
    assert.equal(tag(html, /<meta name="viewport" content="([^"]*)"/), "width=device-width, initial-scale=1, viewport-fit=cover", path);
    assert.equal(tag(html, /<meta name="theme-color" content="([^"]*)"/), "#000000", path);
    assert.ok(head(html).includes('<link rel="manifest" href="/manifest.webmanifest"/>'), path);
    assert.ok(head(html).includes('<link rel="icon" href="/icon.svg" type="image/svg+xml"/>'), path);
    assert.ok(head(html).includes('<meta name="apple-mobile-web-app-capable" content="yes"/>'), path);
    assert.equal(head(html).split('rel="apple-touch-startup-image"').length - 1, splashDevices.length, path);
  }
});

test("the 404 page is noindex, titled, and rendered without a route", () => {
  const html = page("404.html");
  assert.ok(head(html).includes('<meta name="robots" content="noindex"/>'));
  assert.equal(tag(html, /<title>([^<]*)<\/title>/), "Halaman tidak ditemukan · Richmod");
  assert.match(html, /<h1>Halaman tidak ditemukan<\/h1>/);
});

test("public pages prerender their content and the app shells prerender a loading state", () => {
  assert.match(pageFor("/privacy"), /<h1>Kebijakan Privasi<\/h1>/);
  assert.match(pageFor("/terms"), /<h1>Ketentuan Layanan<\/h1>/);
  assert.match(pageFor("/invite"), /<h1>Aktifkan akun<\/h1>/);
  for (const path of ["/", "/login", "/transactions", "/documents", "/household", "/inbox", "/settings"]) assert.match(pageFor(path), /role="status"/, path);
  for (const path of ["/analytics", "/wealth", "/admin"]) assert.match(pageFor(path), /Memuat…/, path);
});

test("the legacy redirect pages prerender an empty root", () => {
  for (const path of ["/actions", "/reviews"]) assert.match(pageFor(path), /<div id="root"><\/div>/, path);
});

test("the static files are copied and the opengraph image keeps its public URL as a PNG", () => {
  for (const file of ["manifest.webmanifest", "sw.js", "build-id.txt", "icon.svg", "icons/icon-192.png", "fonts/geist-latin-wght-normal.woff2", "fonts/archivo-latin-wght-normal.woff2", "fonts/geist-LICENSE.txt", "fonts/archivo-LICENSE.txt"]) assert.ok(statSync(join(outDir, file)).isFile(), file);
  const og = readFileSync(join(outDir, "opengraph-image"));
  assert.equal(og.subarray(1, 4).toString(), "PNG");
  assert.equal(og.readUInt32BE(16), 1200);
  assert.equal(og.readUInt32BE(20), 630);
  assert.equal(readFileSync(join(outDir, "build-id.txt"), "utf8"), `${site.buildId}\n`);
});

test("nothing from the old framework ships", () => {
  for (const name of readdirSync(outDir)) assert.ok(!name.startsWith("_next") && !name.startsWith("__next"), name);
  for (const name of scriptNames()) assert.doesNotMatch(readFileSync(join(outDir, "assets", name), "utf8"), /__next_f|NEXT_REDIRECT/, name);
});
