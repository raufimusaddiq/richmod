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

propTest("a failed fetch is not an update and does not throw", property(gen.constantFrom("offline", "network down", ""), async (message) => {
  const watcher = harness({ answer: async () => { throw new Error(message); } });
  await settle();
  await watcher.poll();
  expect(watcher.fetches()).toBe(2);
  expect(watcher.updates).toEqual([]);
})
  .example(["offline"]));

const httpBodyGen = gen.record({
  ok: gen.bool(),
  body: gen.oneOf(
    gen.constant(""),
    gen.constant("   "),
    gen.constant("<html>login</html>"),
    gen.constant("not a hash!"),
    gen.stringOf(gen.oneOf(gen.constant("0"), gen.constant("1"), gen.constant("9"), gen.constant("a"), gen.constant("f")), { minLength: 8, maxLength: 64 }),
  ),
});

propTest("only a readable 200 hex id body counts as the deployed id", property(httpBodyGen, async ({ ok, body }) => {
  const response = async () => ({ ok, text: async () => body });
  const result = await fetchDeployedId(response);
  const trimmed = body.trim();
  const expected = ok && /^[0-9a-f]{8,64}$/.test(trimmed) ? trimmed : null;
  expect(result).toBe(expected);
  expect(result === null || /^[0-9a-f]{8,64}$/.test(result)).toBe(true);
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

propTest("a hidden tab does not poll and becoming visible checks exactly once", property(idGen, async (deployed) => {
  const watcher = harness({ answer: async () => deployed });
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
  expect(watcher.updates.length).toBe(updatesAfterMount + (deployed === "aaaaaaaaaaaa" ? 0 : 1));
}));

propTest("dismissal suppresses the notice for the rest of this page load", property(idGen, gen.int({ min: 1, max: 3 }), async (deployed, polls) => {
  const watcher = harness({ answer: async () => deployed });
  await settle();
  watcher.watch.dismiss();
  const seen = watcher.updates.length;
  expect(watcher.scheduled()).toBe(0);
  for (let index = 0; index < polls; index++) await watcher.poll();
  watcher.emit("visible");
  await settle();
  expect(watcher.updates.length).toBe(seen);
}));

const hashed = hashedFiles();

propTest("the hashed set covers everything that feeds the export", property(gen.int({ min: 0, max: hashed.length - 1 }), (index) => {
  const files = hashed;
  for (const required of ["scripts/splash-devices.mjs", "app/main.js", "scripts/build.mjs", "package.json"]) expect(files).toContain(required);
  expect(files.every(path => path !== SERVED_FILE && path !== GENERATED_MODULE)).toBe(true);
  expect(files.every((path, position) => position === 0 || files[position - 1] < path)).toBe(true);
  expect(files[index].length).toBeGreaterThan(0);
})
  .example([0])
  .example([hashed.length - 1]));

propTest("editing a hashed input changes the id; the generated files do not", property(gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }), (marker) => {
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
    writeFileSync(join(dir, "scripts/splash-devices.mjs"), `export const splashDevices = [{ file: '${marker}.png' }];\n`);
    expect(computeBuildId(dir)).not.toBe(before);
    const renamed = computeBuildId(dir);
    writeFileSync(join(dir, "scripts/devices.mjs"), `export const splashDevices = [{ file: '${marker}.png' }];\n`);
    expect(computeBuildId(dir)).not.toBe(renamed);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
})
  .example(["a"]));

propTest("the id baked into the page and the id served for the deployed build come from one hash", property(gen.int({ min: 1, max: 4 }), (rereads) => {
  const before = computeBuildId();
  const written = writeBuildId();
  expect(written).toBe(before);
  for (let index = 0; index < rereads; index++) expect(computeBuildId()).toBe(before);
  expect(read(GENERATED_MODULE)).toMatch(new RegExp(`export const BUILD_ID = "${written}";`));
  expect(read(SERVED_FILE)).toBe(`${written}\n`);
}));
