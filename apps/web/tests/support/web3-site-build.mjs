import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, readdirSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { routeMeta } from "../../app/lib/siteMeta.js";
import { splashDevices } from "../../scripts/splash-devices.mjs";

export const ROUTES = Object.keys(routeMeta);
export const PINNED_REDIRECT_ROUTES = ["/actions", "/reviews"];
export const REDIRECT_ROUTES = ROUTES.filter(path => routeMeta[path].redirect);
export const CONTENT_ROUTES = ROUTES.filter(path => !routeMeta[path].redirect);
export const ROOT_TITLE = "Richmod · Keuangan keluarga, tanpa menebak";

const childScript = fileURLToPath(new URL("./web3-build-site-child.mjs", import.meta.url));
const webRoot = fileURLToPath(new URL("../../", import.meta.url));

function buildInChild(outDir) {
  const result = spawnSync(process.execPath, [childScript, outDir], {
    cwd: webRoot,
    env: { ...process.env, NODE_ENV: "production" },
    encoding: "utf8",
    maxBuffer: 16 * 1024 * 1024,
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`site build child failed (${result.status}): ${result.stderr || result.stdout}`);
  }
  return JSON.parse(result.stdout.trim().split("\n").at(-1));
}

let cachedSite = null;

export function buildWeb3SiteCached(label) {
  if (cachedSite) return cachedSite;
  cachedSite = buildWeb3Site(label);
  const outDir = cachedSite.outDir;
  const cleanup = cachedSite.cleanup;
  cachedSite.cleanup = () => {};
  process.once("exit", () => { try { rmSync(outDir, { recursive: true, force: true }); } catch {} });
  return cachedSite;
}

export function buildWeb3Site(label) {
  const outDir = mkdtempSync(join(tmpdir(), `richmod-web3-${label}-`));
  const site = buildInChild(outDir);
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
