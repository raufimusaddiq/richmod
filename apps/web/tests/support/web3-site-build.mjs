import { mkdtempSync, readFileSync, readdirSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { buildSite } from "../../scripts/build.mjs";
import { routeMeta } from "../../app/lib/siteMeta.js";
import { splashDevices } from "../../scripts/splash-devices.mjs";

export const ROUTES = Object.keys(routeMeta);
export const REDIRECT_ROUTES = ROUTES.filter(path => routeMeta[path].redirect);
export const CONTENT_ROUTES = ROUTES.filter(path => !routeMeta[path].redirect);
export const ROOT_TITLE = "Richmod · Keuangan keluarga, tanpa menebak";

export async function buildWeb3Site(label) {
  const outDir = mkdtempSync(join(tmpdir(), `richmod-web3-${label}-`));
  const site = await buildSite({ mode: "production", outDir, quiet: true });
  const read = name => readFileSync(join(outDir, name), "utf8");
  const page = name => read(name);
  const pageFor = path => page(path === "/" ? "index.html" : `${path.slice(1)}.html`);
  const head = html => html.slice(html.indexOf("<head>"), html.indexOf("</head>"));
  const tag = (html, pattern) => head(html).match(pattern)?.[1];
  return {
    outDir,
    site,
    page,
    pageFor,
    head,
    tag,
    assets: readdirSync(join(outDir, "assets")).sort(),
    topLevel: readdirSync(outDir),
    cleanup: () => rmSync(outDir, { recursive: true, force: true }),
    existsAsFile: name => { try { return statSync(join(outDir, name)).isFile(); } catch { return false; } },
    readBytes: name => readFileSync(join(outDir, name)),
    readScript: () => readFileSync(join(outDir, site.script.slice(1)), "utf8"),
  };
}

export { splashDevices };
