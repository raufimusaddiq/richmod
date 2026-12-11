import { expect } from "bun:test";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { deployedIdFrom, fetchDeployedId, startBuildWatch } from "../app/lib/buildWatch.js";
import { GENERATED_MODULE, SERVED_FILE, computeBuildId, hashedFiles, writeBuildId } from "../scripts/build-id.mjs";

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");
const settle = () => new Promise<void>(resolve => setImmediate(resolve));

type HarnessOptions = { ownId?: string; answer?: () => Promise<string>; visibility?: string };

function harness({ ownId = "aaaaaaaaaaaa", answer, visibility = "visible" }: HarnessOptions = {}) {
  const timers: (() => void)[] = [];
  const listeners = new Set<() => void>();
  const doc = {
    visibilityState: visibility,
    addEventListener: (type: string, listener: () => void) => { if (type === "visibilitychange") listeners.add(listener); },
    removeEventListener: (type: string, listener: () => void) => { if (type === "visibilitychange") listeners.delete(listener); },
  };
  const updates: number[] = [];
  let fetches = 0;
  const watch = startBuildWatch({
    ownId,
    fetchDeployedId: async () => {
      fetches += 1;
      return answer();
    },
    onUpdate: () => updates.push(1),
    document: doc,
    interval: 1000,
    setTimer: (fn: () => void) => { timers.push(fn); return fn; },
    clearTimer: (fn: () => void) => { timers.splice(timers.indexOf(fn), 1); },
  });
  const emit = (state: string) => {
    doc.visibilityState = state;
    for (const listener of listeners) listener();
  };
  return {
    watch,
    updates,
    fetches: () => fetches,
    scheduled: () => timers.length,
    emit,
    async poll() {
      for (const timer of timers.splice(0)) timer();
      await settle();
    },
  };
}

const idGen = gen.oneOf(
  gen.string({ minLength: 12, maxLength: 12, charset: "alphanumeric" }).map(value => value.toLowerCase().replace(/[^0-9a-f]/g, "a").padEnd(12, "a").slice(0, 12)),
  gen.constant("aaaaaaaaaaaa"),
  gen.constant("bbbbbbbbbbbb"),
  gen.constant("0123456789ab"),
);

propTest("the same id stays quiet and a different id asks for a reload", property(idGen, async (deployed) => {
  const same = harness({ answer: async () => deployed });
  await settle();
  await same.poll();
  expect(same.fetches()).toBe(2);
  expect(same.updates).toEqual(deployed === "aaaaaaaaaaaa" ? [] : [1, 1]);
}));

propTest("mounting checks at once and a hidden document checks nothing", property(idGen, async (deployed) => {
  const watcher = harness({ answer: async () => deployed });
  await settle();
  expect(watcher.fetches()).toBe(1);
  expect(watcher.scheduled()).toBe(1);
  const next = harness({ answer: async () => deployed });
  await settle();
  expect(next.fetches()).toBe(1);
  const hidden = harness({ answer: async () => deployed, visibility: "hidden" });
  await settle();
  expect(hidden.fetches()).toBe(0);
  expect(hidden.scheduled()).toBe(0);
  expect(hidden.updates).toEqual([]);
}));

propTest("a failed fetch is not an update and does not throw", property(gen.constant(0), async () => {
  const watcher = harness({ answer: async () => { throw new Error("offline"); } });
  await settle();
  await watcher.poll();
  expect(watcher.fetches()).toBe(2);
  expect(watcher.updates).toEqual([]);
}));

propTest("only a readable id body counts: non-200, empty body and HTML are not updates", property(gen.constant(0), async () => {
  const response = (ok: boolean, body: string) => async () => ({ ok, text: async () => body });
  expect(await fetchDeployedId(response(false, "bbbbbbbbbbbb"))).toBeNull();
  expect(await fetchDeployedId(response(true, ""))).toBeNull();
  expect(await fetchDeployedId(response(true, "  "))).toBeNull();
  expect(await fetchDeployedId(response(true, "<html>login</html>"))).toBeNull();
  expect(await fetchDeployedId(response(true, "bbbbbbbbbbbb\n"))).toBe("bbbbbbbbbbbb");
  expect(deployedIdFrom("not a hash!")).toBeNull();
}));

const bodyGen = gen.oneOf(
  gen.constant("aaaaaaaaaaaa"),
  gen.constant("bbbbbbbbbbbb\n"),
  gen.constant("  aaaaaaaaaaaa  "),
  gen.constant(""),
  gen.constant("   "),
  gen.constant("<html>login</html>"),
  gen.constant("not a hash!"),
  gen.string({ maxLength: 16, charset: "alphanumeric" }),
);

propTest("deployedIdFrom accepts only a trimmed 8-to-64 hex body", property(bodyGen, (body) => {
  const trimmed = String(body ?? "").trim();
  const expected = /^[0-9a-f]{8,64}$/.test(trimmed) ? trimmed : null;
  expect(deployedIdFrom(body)).toBe(expected);
}));

propTest("a hidden tab does not poll and becoming visible checks exactly once", property(gen.constant(0), async () => {
  const watcher = harness({ answer: async () => "bbbbbbbbbbbb" });
  await settle();
  expect(watcher.scheduled()).toBe(1);
  const afterMount = watcher.fetches();
  const updatesAfterMount = watcher.updates.length;
  watcher.emit("hidden");
  expect(watcher.scheduled()).toBe(0);
  await watcher.poll();
  expect(watcher.fetches()).toBe(afterMount);
  watcher.emit("visible");
  await settle();
  expect(watcher.fetches()).toBe(afterMount + 1);
  expect(watcher.updates.length).toBe(updatesAfterMount + 1);
}));

propTest("dismissal suppresses the notice for the rest of this page load", property(gen.constant(0), async () => {
  const watcher = harness({ answer: async () => "bbbbbbbbbbbb" });
  await settle();
  watcher.watch.dismiss();
  const seen = watcher.updates.length;
  expect(watcher.scheduled()).toBe(0);
  await watcher.poll();
  watcher.emit("visible");
  await settle();
  expect(watcher.updates.length).toBe(seen);
}));

propTest("the hashed set covers everything that feeds the export", property(gen.constant(0), () => {
  const files = hashedFiles();
  expect(files).toContain("scripts/splash-devices.mjs");
  expect(files).toContain("app/main.js");
  expect(files).toContain("scripts/build.mjs");
  expect(files).toContain("package.json");
  expect(files.every(path => path !== SERVED_FILE && path !== GENERATED_MODULE)).toBe(true);
  expect(files.every((path, index) => index === 0 || files[index - 1] < path)).toBe(true);
}));

propTest("editing a hashed input changes the id; the generated files do not", property(gen.constant(0), () => {
  const dir = mkdtempSync(join(tmpdir(), "richmod-build-id-"));
  try {
    mkdirSync(join(dir, "app/lib"), { recursive: true });
    mkdirSync(join(dir, "public"), { recursive: true });
    mkdirSync(join(dir, "scripts"), { recursive: true });
    writeFileSync(join(dir, "app/main.js"), "import x from '../scripts/splash-devices.mjs';\n");
    writeFileSync(join(dir, "public/manifest.webmanifest"), "{}\n");
    writeFileSync(join(dir, "scripts/splash-devices.mjs"), "export const splashDevices = [];\n");
    writeFileSync(join(dir, "package.json"), "{}\n");
    const before = computeBuildId(dir);
    expect(computeBuildId(dir)).toBe(before);
    writeFileSync(join(dir, GENERATED_MODULE), "export const BUILD_ID = 'x';\n");
    writeFileSync(join(dir, SERVED_FILE), "x\n");
    expect(computeBuildId(dir)).toBe(before);
    writeFileSync(join(dir, "scripts/splash-devices.mjs"), "export const splashDevices = [{ file: 'a.png' }];\n");
    expect(computeBuildId(dir)).not.toBe(before);
    const renamed = computeBuildId(dir);
    writeFileSync(join(dir, "scripts/splash-devices.mjs"), "export const splashDevices = [{ file: 'a.png' }];\n");
    writeFileSync(join(dir, "scripts/devices.mjs"), "export const splashDevices = [{ file: 'a.png' }];\n");
    expect(computeBuildId(dir)).not.toBe(renamed);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}));

propTest("the id baked into the page and the id served for the deployed build come from one hash", { timeout: 30000, maxRuns: 1 }, property(gen.constant(0), () => {
  const before = computeBuildId();
  const written = writeBuildId();
  expect(written).toBe(before);
  expect(computeBuildId()).toBe(before);
  expect(read(GENERATED_MODULE)).toMatch(new RegExp(`export const BUILD_ID = "${written}";`));
  expect(read(SERVED_FILE)).toBe(`${written}\n`);
}));
