import { spawnSync } from "node:child_process";
import { readdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const webRoot = resolve(here, "../..");
const tearDir = here;

const extra = process.argv.slice(2);
const runsIndex = extra.indexOf("--runs");
const runs = runsIndex >= 0 ? extra[runsIndex + 1] : "30";

function run(cmd, args, cwd) {
  const result = spawnSync(cmd, args, { cwd, stdio: "inherit", shell: false, env: process.env });
  if (result.status !== 0) process.exit(result.status ?? 1);
}

const buildScript = join(webRoot, "scripts/build.mjs");
run("bun", [buildScript], webRoot);

const files = readdirSync(tearDir)
  .filter((name) => name.endsWith(".system.ts"))
  .sort()
  .map((name) => join(tearDir, name));

if (files.length === 0) {
  process.stderr.write("no *.system.ts found in " + tearDir + "\n");
  process.exit(1);
}

const tearArgs = ["tear", "test", ...files, "--runs", runs, ...extra.filter((arg, index) => index !== runsIndex && index !== runsIndex + 1)];
run("bunx", tearArgs, webRoot);
