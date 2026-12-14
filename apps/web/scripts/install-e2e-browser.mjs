import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "..");
const bin = join(root, "node_modules", ".bin", "playwright-core");
if (!existsSync(bin)) {
  process.stdout.write(`install-e2e-browser: run "bun install --frozen-lockfile --ignore-scripts" in apps/web first\n`);
  process.exit(3);
}
const res = spawnSync(bin, ["install", "chromium-headless-shell"], { cwd: root, stdio: "inherit" });
if (res.error) process.stderr.write(`install-e2e-browser: ${res.error.message}\n`);
process.exit(res.status ?? 1);