import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "../..");
const args = process.argv.slice(2);
const tearBin = join(here, "node_modules", ".bin", "tear");
if (!existsSync(tearBin)) {
  process.stdout.write(`run-go-hosts: run "bun install --frozen-lockfile --ignore-scripts" in verify/tear first\n`);
  process.exit(3);
}

function walk(dir, out) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === "node_modules" || entry.name === ".git") continue;
    const full = join(dir, entry.name);
    if (entry.isDirectory()) walk(full, out);
    else if (entry.name === "tear_host_test.go") out.push(full);
  }
  return out;
}

function run(cmd, args, cwd) {
  const res = spawnSync(cmd, args, { cwd, stdio: "inherit", env: { TEAR_CALL_TIMEOUT_MS: "60000", ...process.env } });
  if (res.error) process.stderr.write(`run-go-hosts: ${cmd}: ${res.error.message}\n`);
  return res.status ?? 1;
}

const files = walk(join(root, "apps"), []).sort();
if (files.length === 0) {
  process.stdout.write("run-go-hosts: no tear_host_test.go under apps/\n");
  process.exit(0);
}

const known = new Set(files.map((file) => dirname(file)));
const filters = [];
const extra = [];
for (const arg of args) {
  if (arg.startsWith("-") || !arg.includes("/") || /\.(ts|tsx)$/.test(arg)) extra.push(arg);
  else if (known.has(resolve(root, arg))) filters.push(resolve(root, arg));
  else {
    process.stdout.write(`run-go-hosts: no tear_host_test.go in ${arg}\n`);
    process.exit(2);
  }
}

const selected = filters.length === 0 ? files : files.filter((file) => filters.includes(dirname(file)));

const tmp = mkdtempSync(join(tmpdir(), "richmod-tear-hosts-"));
const summary = [];
try {
  for (const file of selected) {
    const pkgDir = dirname(file);
    const modDir = findModDir(pkgDir);
    const relFromMod = "./" + relative(modDir, pkgDir).split("\\").join("/");
    const relPkg = "./" + relative(root, pkgDir).split("\\").join("/");
    const bin = join(tmp, relative(root, pkgDir).replaceAll("/", "_") + ".test");
    process.stdout.write(`building ${relPkg} -> ${bin}\n`);
    const buildStatus = run("go", ["test", "-c", "-o", bin, relFromMod], modDir);
    if (buildStatus !== 0) {
      summary.push({ pkg: relPkg, status: "build-failed" });
      continue;
    }
    const hostArg = `${bin} -test.run=^TestTearHost$ -test.timeout=0`;
    process.stdout.write(`testing ${relPkg}: tear test --host ${JSON.stringify(hostArg)} ${extra.join(" ")}\n`);
    const testStatus = run(tearBin, ["test", "--host", hostArg, ...extra], here);
    summary.push({ pkg: relPkg, status: testStatus === 0 ? "pass" : "fail" });
  }
} finally {
  rmSync(tmp, { recursive: true, force: true });
}

process.stdout.write("summary:\n");
for (const row of summary) process.stdout.write(`  ${row.status} ${row.pkg}\n`);
const failed = summary.filter((r) => r.status !== "pass").length;
process.stdout.write(`run-go-hosts: ${summary.length - failed}/${summary.length} passed\n`);
process.exit(failed > 0 ? 1 : 0);

function findModDir(pkgDir) {
  let dir = pkgDir;
  for (;;) {
    if (existsSync(join(dir, "go.mod"))) return dir;
    const parent = dirname(dir);
    if (parent === dir) return pkgDir;
    dir = parent;
  }
}
