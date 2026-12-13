import { assert, choice, expect, host, test } from "@anomaly/tear/mbt";
import { routeMeta } from "../app/lib/siteMeta.js";
import { PINNED_REDIRECT_ROUTES, ROUTES, ROOT_TITLE, splashDevices, buildWeb3SiteCached } from "./support/web3-site-build.mjs";

interface Built {
  outDir: string;
  site: { script: string; stylesheet: string; buildId: string };
  page: (name: string) => string;
  pageFor: (path: string) => string;
  head: (html: string) => string;
  tag: (html: string, pattern: RegExp) => string | undefined;
  assets: string[];
  topLevel: string[];
  cleanup: () => void;
  existsAsFile: (name: string) => boolean;
  readBytes: (name: string) => Buffer;
  readScript: () => string;
}

const PRERENDERED: Record<string, RegExp> = {
  "/privacy": /<h1>Kebijakan Privasi<\/h1>/,
  "/terms": /<h1>Ketentuan Layanan<\/h1>/,
  "/invite": /<h1>Aktifkan akun<\/h1>/,
};
const SHELL_STATUS = ["/", "/login", "/transactions", "/documents", "/household", "/inbox", "/settings"];
const SHELL_LOADING = ["/analytics", "/wealth", "/admin"];
const STATIC_FILES = ["manifest.webmanifest", "sw.js", "build-id.txt", "icon.svg", "icons/icon-192.png", "fonts/geist-latin-wght-normal.woff2", "fonts/archivo-latin-wght-normal.woff2"];

type Act =
  | { op: "visit"; path: string }
  | { op: "visit404" }
  | { op: "prerender"; path: string }
  | { op: "shell"; path: string }
  | { op: "redirect"; path: string }
  | { op: "static"; file: string }
  | { op: "assets" }
  | { op: "framework" };

interface Ref {
  visits: number;
}

function openBuilt(): Built {
  return buildWeb3SiteCached("tear") as Built;
}

function chunksReachable(app: Built) {
  const entry = app.site.script.slice("/assets/".length);
  const css = app.site.stylesheet.slice("/assets/".length);
  const scripts = app.assets.filter(name => name.endsWith(".js"));
  if (!app.assets.includes(css) || scripts.length < 2 || scripts.length + 1 !== app.assets.length) return false;
  if (!scripts.includes(entry) || scripts.some(name => !/^[^/]+-[a-z0-9]{6,}\.js$/i.test(name))) return false;
  const seen = new Set([entry]);
  for (const name of seen) {
    const source = app.readBytes(`assets/${name}`).toString();
    for (const chunk of scripts) if (source.includes(`/${chunk}`)) seen.add(chunk);
  }
  return seen.size === scripts.length;
}

const siteObserve = (app: Built) => ({
  scriptOk: /^\/assets\/main-[a-z0-9]+\.js$/.test(app.site.script),
  stylesheetOk: /^\/assets\/main-[a-z0-9]+\.css$/.test(app.site.stylesheet),
  assetCount: app.assets.length,
  frameworkFree: !app.topLevel.some(name => name.startsWith("_next") || name.startsWith("__next")),
});

const siteHost = host<Built, Act, string, { scriptOk: boolean; stylesheetOk: boolean; assetCount: number; frameworkFree: boolean }>({
  open: () => openBuilt(),
  async act(app, action) {
    return siteAct(app, action);
  },
  async round(app, actions) {
    const replies: string[] = [];
    for (const action of actions) replies.push(await siteAct(app, action));
    return replies;
  },
  observe: siteObserve,
  close: (app) => {
    app.cleanup();
  },
});

async function siteAct(app: Built, action: Act): Promise<string> {
    switch (action.op) {
      case "visit": {
        const html = app.pageFor(action.path);
        const meta = routeMeta[action.path];
        const title = app.tag(html, /<title>([^<]*)<\/title>/);
        const expected = meta?.title ?? ROOT_TITLE;
        const head = app.head(html);
        const ok =
          title === expected &&
          /<meta name="description" content="[^"]+"\/>/.test(head) &&
          app.tag(html, /<meta property="og:title" content="([^"]*)"/) === ROOT_TITLE &&
          app.tag(html, /<meta name="twitter:card" content="([^"]*)"/) === "summary_large_image" &&
          /^https:\/\/finance\.musaddiqr\.com\/opengraph-image\?[0-9a-f]{16}$/.test(app.tag(html, /<meta property="og:image" content="([^"]*)"/) ?? "") &&
          app.tag(html, /<meta name="viewport" content="([^"]*)"/) === "width=device-width, initial-scale=1, viewport-fit=cover" &&
          app.tag(html, /<meta name="theme-color" content="([^"]*)"/) === "#000000" &&
          head.includes('<link rel="manifest" href="/manifest.webmanifest"/>') &&
          /rel="icon" href="\/icon\.svg\?[a-f0-9]{16}"/.test(head) &&
          head.includes(`/icons/apple-touch-icon-180.png?${app.tag(html, /href="\/icon\.svg\?([^"]+)"/)}`) &&
          head.includes('<meta name="apple-mobile-web-app-capable" content="yes"/>') &&
          head.split('rel="apple-touch-startup-image"').length - 1 === splashDevices.length &&
          html.includes(`href="${app.site.stylesheet}"`) &&
          html.split('<script type="module"').length === 2 &&
          html.includes(`<script type="module" src="${app.site.script}"></script>`);
        return ok ? "ok" : "bad";
      }
      case "visit404": {
        const html = app.page("404.html");
        const ok =
          app.head(html).includes('<meta name="robots" content="noindex"/>') &&
          app.tag(html, /<title>([^<]*)<\/title>/) === "Halaman tidak ditemukan · Richmod" &&
          /<h1>Halaman tidak ditemukan<\/h1>/.test(html);
        return ok ? "ok" : "bad";
      }
      case "prerender": {
        const pattern = PRERENDERED[action.path];
        return pattern && pattern.test(app.pageFor(action.path)) ? "ok" : "bad";
      }
      case "shell": {
        const html = app.pageFor(action.path);
        const ok = SHELL_STATUS.includes(action.path) ? /role="status"/.test(html) : /Memuat…/.test(html);
        return ok ? "ok" : "bad";
      }
      case "redirect":
        return /<div id="root"><\/div>/.test(app.pageFor(action.path)) ? "ok" : "bad";
      case "static": {
        if (action.file === "opengraph-image") {
          const og = app.readBytes("opengraph-image");
          return og.subarray(1, 4).toString() === "PNG" && og.readUInt32BE(16) === 1200 && og.readUInt32BE(20) === 630 ? "ok" : "bad";
        }
        if (action.file === "build-id") {
          return app.readBytes("build-id.txt").toString() === `${app.site.buildId}\n` ? "ok" : "bad";
        }
        return app.existsAsFile(action.file) ? "ok" : "bad";
      }
      case "assets":
        return chunksReachable(app) ? "ok" : "bad";
      case "framework": {
        const dirty = app.topLevel.some(name => name.startsWith("_next") || name.startsWith("__next")) || /__next_f|NEXT_REDIRECT/.test(app.readScript());
        return dirty ? "bad" : "ok";
      }
    }
}



export default test<Act, Ref, { site: typeof siteHost }>({
  id: "site-build",
  description: "production build emits hashed assets, per-route heads, prerenders and copied statics",
  maxSteps: 12,
  concurrency: 2,
  hosts: { site: siteHost },
  state: (): Ref => ({ visits: 0 }),
  choices: () => [
    ...ROUTES.map(path => choice<Act>({ op: "visit", path })),
    choice<Act>({ op: "visit404" }),
    ...Object.keys(PRERENDERED).map(path => choice<Act>({ op: "prerender", path })),
    ...[...SHELL_STATUS, ...SHELL_LOADING].map(path => choice<Act>({ op: "shell", path })),
    ...PINNED_REDIRECT_ROUTES.map(path => choice<Act>({ op: "redirect", path })),
    ...[...STATIC_FILES, "opengraph-image", "build-id"].map(file => choice<Act>({ op: "static", file })),
    choice<Act>({ op: "assets" }),
    choice<Act>({ op: "framework" }),
  ],
  act(w, action) {
    w.hosts.site.send(action);
  },
  reply(w, sent, reply) {
    w.state.visits += 1;
    expect(reply, "reply").toEqual("ok");
  },
  check(w) {
    const snap = w.snapshots.site;
    assert(snap.scriptOk, "script-name-ok");
    assert(snap.stylesheetOk, "stylesheet-name-ok");
    assert(snap.assetCount >= 3, "entry-stylesheet-and-lazy-chunks", `assets=${snap.assetCount}`);
    assert(snap.frameworkFree, "no-framework-dirs");
    assert(routeMeta["/404"] === undefined, "404-not-a-route");
    assert("/actions" in routeMeta && "/reviews" in routeMeta, "redirect-routes-present");
  },
});
