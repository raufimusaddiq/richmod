import { spawnSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const argv = process.argv.slice(2);
const baseAt = argv.indexOf("--base");
const base = baseAt === -1 ? "origin/main" : argv[baseAt + 1];
const run = argv.includes("--run");
const strict = argv.includes("--strict");

if (baseAt !== -1 && (!base || base.startsWith("-"))) {
  process.stderr.write("tear-touched: --base needs a revision\n");
  process.exit(2);
}

function git(args) {
  const res = spawnSync("git", args, { cwd: root, encoding: "utf8" });
  if (res.status !== 0) {
    process.stderr.write(`tear-touched: git ${args.join(" ")} failed\n${res.stderr ?? ""}`);
    process.exit(2);
  }
  return res.stdout.split("\n").filter(Boolean);
}

const changed = [...new Set([...git(["diff", "--name-only", base]), ...git(["ls-files", "--others", "--exclude-standard"])])].sort();
const deleted = new Set(git(["diff", "--name-only", "--diff-filter=D", base]));
const hostPkgs = new Map();

function walk(dir, out) {
  let entries;
  try {
    entries = readdirSync(dir, { withFileTypes: true });
  } catch {
    return out;
  }
  for (const entry of entries) {
    if (entry.name === "node_modules" || entry.name === ".git") continue;
    const full = join(dir, entry.name);
    if (entry.isDirectory()) walk(full, out);
    else if (entry.name === "tear_host_test.go") out.push(dirname(full).slice(root.length + 1));
  }
  return out;
}

for (const pkg of walk(join(root, "apps"), []).sort()) hostPkgs.set(pkg, true);

function nearestHost(pkgDir) {
  let dir = pkgDir;
  for (;;) {
    if (hostPkgs.has(dir)) return dir;
    if (dir === "apps" || dir === "." || dir === "") return null;
    dir = dirname(dir);
  }
}

function packageOf(file) {
  return dirname(file);
}

function importPathOf(pkgDir) {
  const modDir = findModDir(join(root, pkgDir));
  if (!modDir) return null;
  const relMod = modDir.slice(root.length + 1);
  let modulePath = "";
  try {
    const goMod = readFileSync(join(modDir, "go.mod"), "utf8");
    const m = goMod.match(/^module\s+(\S+)/m);
    if (m) modulePath = m[1];
  } catch {
    return null;
  }
  if (!modulePath) return null;
  const suffix = pkgDir === relMod ? "" : "/" + pkgDir.slice(relMod.length + 1);
  return modulePath + suffix;
}

function findModDir(pkgAbs) {
  let dir = pkgAbs;
  for (;;) {
    if (existsSync(join(dir, "go.mod"))) return dir;
    const parent = dirname(dir);
    if (parent === dir) return null;
    if (parent === root || !parent.startsWith(root)) return null;
    dir = parent;
  }
}

function hostImporters(importPath) {
  const found = new Set();
  const needle = `"${importPath}"`;
  for (const hostPkg of hostPkgs.keys()) {
    const abs = join(root, hostPkg);
    let entries;
    try {
      entries = readdirSync(abs);
    } catch {
      continue;
    }
    for (const name of entries) {
      if (!name.endsWith(".go")) continue;
      try {
        if (readFileSync(join(abs, name), "utf8").includes(needle)) {
          found.add(hostPkg);
          break;
        }
      } catch {}
    }
  }
  return [...found].sort();
}

const sharedHostLibs = new Set(["apps/reviewdomain/tearhost", "apps/reviewdomain/testsupport"]);
const go = new Set();
const uncovered = new Set();
const removedPkgs = new Set();
const web = new Set();
const webE2e = new Set();
const infra = new Set();
const repo = new Set();
let fullGoSuite = false;
const sharedChangedPkgs = new Set();

for (const file of changed) {
  if (file.startsWith("apps/") && file.endsWith(".go")) {
    const pkgDir = packageOf(file);
    const isDeletedFile = deleted.has(file) && !existsSync(join(root, file));
    if (isDeletedFile) {
      const stillThere = changed.some((f) => f !== file && f.startsWith(pkgDir + "/") && f.endsWith(".go") && existsSync(join(root, f)));
      if (!stillThere) {
        if (!existsSync(join(root, pkgDir))) {
          removedPkgs.add(pkgDir);
          continue;
        }
      }
    }
    if ([...sharedHostLibs].some((lib) => pkgDir === lib || pkgDir.startsWith(lib + "/"))) {
      sharedChangedPkgs.add(pkgDir);
      fullGoSuite = true;
      continue;
    }
    const host = nearestHost(pkgDir);
    if (host) go.add(host);
    else uncovered.add(pkgDir);
  }
  const webBuildInput =
    file.startsWith("apps/web/scripts/") ||
    file.startsWith("apps/web/public/") ||
    file === "apps/web/package.json" ||
    file === "apps/web/bun.lock";
  if (file.startsWith("apps/web/app/") || file.startsWith("apps/web/tests/") || webBuildInput) {
    web.add("bun run --cwd apps/web test");
    web.add("bun run --cwd apps/web test:tear");
  }
  if (file.startsWith("apps/web/app/") || file.startsWith("apps/web/e2e/") || webBuildInput) {
    webE2e.add("bun run --cwd apps/web test:e2e");
  }
  if (file.startsWith("verify/tear/infra/") || file.startsWith("infra/")) {
    infra.add("bun run --cwd verify/tear test:infra");
  }
  if (file.startsWith("scripts/")) {
    repo.add("bun run --cwd verify/tear test:repo");
  }
}

const warnings = [];
for (const pkg of [...uncovered].sort()) {
  warnings.push(`no tear model covers ${pkg}: add one or explain in the PR`);
}
const removedLines = [];
for (const pkg of [...removedPkgs].sort()) {
  removedLines.push(`package removed: ${pkg}`);
  const imp = importPathOf(pkg);
  if (!imp) continue;
  for (const importer of hostImporters(imp)) {
    go.add(importer);
    removedLines.push(`  imported by ${importer}`);
  }
}

for (const w of warnings) process.stdout.write(`tear-touched: warning: ${w}\n`);
for (const line of removedLines) process.stdout.write(`${line}\n`);

const commands = [];
if (fullGoSuite) {
  process.stdout.write(`tear-touched: unfiltered Go suite covers ${hostPkgs.size} hosts\n`);
  commands.push(["bun", "run", "--cwd", "verify/tear", "test:go", "--runs", "10"]);
} else if (go.size > 0) {
  commands.push(["bun", "run", "--cwd", "verify/tear", "test:go", ...[...go].sort(), "--runs", "10"]);
}
if (sharedChangedPkgs.size > 0) {
  const ownTests = [...sharedChangedPkgs].filter((p) => {
    try {
      return readdirSync(join(root, p)).some((n) => n.endsWith("_test.go"));
    } catch {
      return false;
    }
  }).sort();
  if (ownTests.length > 0) {
    const pkgs = ownTests.map((p) => `./${p}/...`);
    commands.push(["go", "test", ...pkgs]);
  }
}
for (const line of [...web, ...webE2e, ...infra, ...repo]) commands.push(line.split(" "));

if (commands.length === 0) {
  process.stdout.write(`no tear targets (${changed.length} changed files vs ${base})\n`);
  if (strict && uncovered.size > 0) process.exit(1);
  process.exit(0);
}

for (const command of commands) process.stdout.write(`${command.join(" ")}\n`);

if (!run) {
  if (strict && uncovered.size > 0) process.exit(1);
  process.exit(0);
}

const bunDirs = new Set();
for (const command of commands) {
  if (command[0] === "bun" && command[2] === "--cwd") bunDirs.add(command[3]);
}
for (const dir of [...bunDirs].sort()) {
  if (!existsSync(join(root, dir, "node_modules", ".bin", "tear"))) {
    process.stdout.write(`tear-touched: run "bun install --frozen-lockfile --ignore-scripts" in ${dir} first\n`);
    process.exit(3);
  }
}

let failed = 0;
for (const [cmd, ...args] of commands) {
  process.stdout.write(`\n$ ${[cmd, ...args].join(" ")}\n`);
  const res = spawnSync(cmd, args, { cwd: root, stdio: "inherit" });
  if ((res.status ?? 1) !== 0) failed += 1;
}
if (strict && uncovered.size > 0) failed += 1;
process.exit(failed === 0 ? 0 : 1);
