import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const argv = process.argv.slice(2);
const baseAt = argv.indexOf("--base");
const base = baseAt === -1 ? "origin/main" : argv[baseAt + 1];
const run = argv.includes("--run");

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

function goPackage(file) {
  let dir = dirname(file);
  for (;;) {
    if (existsSync(join(root, dir, "tear_host_test.go"))) return dir;
    if (dir === "apps" || dir === "." || dir === "") return null;
    dir = dirname(dir);
  }
}

const go = new Set();
const web = new Set();
const webE2e = new Set();
const infra = new Set();
const repo = new Set();

for (const file of changed) {
  if (file.startsWith("apps/") && file.endsWith(".go")) {
    const pkg = goPackage(file);
    if (pkg) go.add(pkg);
  }
  if (file.startsWith("apps/web/app/") || file.startsWith("apps/web/tests/")) {
    web.add("bun run --cwd apps/web test");
    web.add("bun run --cwd apps/web test:tear");
  }
  if (file.startsWith("apps/web/app/") || file.startsWith("apps/web/e2e/")) {
    webE2e.add("bun run --cwd apps/web test:e2e");
  }
  if (file.startsWith("verify/tear/infra/") || file.startsWith("infra/")) {
    infra.add("bun run --cwd verify/tear test:infra");
  }
  if (file.startsWith("scripts/")) {
    repo.add("bun run --cwd verify/tear test:repo");
  }
}

const commands = [];
if (go.size > 0) commands.push(["bun", "run", "--cwd", "verify/tear", "test:go", ...[...go].sort(), "--runs", "10"]);
for (const line of [...web, ...webE2e, ...infra, ...repo]) commands.push(line.split(" "));

if (commands.length === 0) {
  process.stdout.write(`no tear targets (${changed.length} changed files vs ${base})\n`);
  process.exit(0);
}

for (const command of commands) process.stdout.write(`${command.join(" ")}\n`);

if (!run) process.exit(0);

let failed = 0;
for (const [cmd, ...args] of commands) {
  process.stdout.write(`\n$ ${[cmd, ...args].join(" ")}\n`);
  const res = spawnSync(cmd, args, { cwd: root, stdio: "inherit" });
  if ((res.status ?? 1) !== 0) failed += 1;
}
process.exit(failed === 0 ? 0 : 1);
