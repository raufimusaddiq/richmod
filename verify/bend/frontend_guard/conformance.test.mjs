import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));

function readCases(file) {
  return readFileSync(join(here, file), "utf8")
    .split("\n")
    .filter(Boolean)
    .map(line => line.split("|"));
}

const sequences = readCases("sequences.txt").map(([kind, name, letters]) => ({ kind, name, letters: letters.split(" ") }));
const fixtures = new Map(readCases("fixture.txt").map(([kind, name, letters, ...steps]) => [`${kind}|${name}`, { letters: letters.split(" "), steps }]));

async function loadHarness() {
  const built = await Bun.build({
    entrypoints: [join(here, "harness.js")],
    target: "bun",
    format: "esm",
    plugins: [{
      name: "fake-react",
      setup(build) {
        build.onResolve({ filter: /^react$/ }, () => ({ path: join(here, "fake_react.mjs") }));
      },
    }],
  });
  if (!built.success) throw new Error(built.logs.map(log => String(log)).join("\n"));
  const out = join(process.env.TMPDIR || "/tmp", `frontend-guard-harness-${process.pid}.mjs`);
  writeFileSync(out, await built.outputs[0].text());
  return import(pathToFileURL(out).href);
}

const settle = () => new Promise(resolve => setTimeout(resolve, 0));

function queue() {
  const pending = [];
  return {
    pending,
    fetch(signal) {
      return new Promise((resolve, reject) => pending.push({ resolve, reject }));
    },
  };
}

function responseIndex(letter) {
  if (letter >= "1" && letter <= "3") return { index: Number(letter) - 1, ok: true };
  return { index: letter.charCodeAt(0) - "a".charCodeAt(0), ok: false };
}

test("the real hooks replay every Bend sequence and match the model snapshot", async () => {
  const harness = await loadHarness();

  for (const { kind, name, letters } of sequences) {
    const fixture = fixtures.get(`${kind}|${name}`);
    assert.deepEqual(fixture.letters, letters, `${kind}|${name} letters match the fixture`);

    const fetcher = queue();
    const driver = kind === "load"
      ? harness.loadDriver(signal => fetcher.fetch(signal))
      : kind === "drawer"
        ? harness.drawerDriver((id, signal) => fetcher.fetch(signal))
        : harness.busyDriver();

    for (let step = 0; step < letters.length; step++) {
      const letter = letters[step];
      if (kind === "load") {
        if (letter === "L" || letter === "R" || letter === "K" || letter === "T") driver.run();
        else if (letter === "U") driver.unmount();
        else {
          const { index, ok } = responseIndex(letter);
          const entry = fetcher.pending[index];
          if (!entry) continue;
          if (ok) entry.resolve(String(index + 1));
          else entry.reject(new Error("request failed"));
        }
      } else if (kind === "drawer") {
        if (letter === "O") driver.open("1");
        else if (letter === "P") driver.open("2");
        else if (letter === "Q") driver.open("1", "2");
        else if (letter === "C") driver.close();
        else if (letter === "R") driver.retry();
        else if (letter === "U") driver.unmount();
        else {
          const { index, ok } = responseIndex(letter);
          const entry = fetcher.pending[index];
          if (!entry) continue;
          if (ok) entry.resolve(String(index + 1));
          else entry.reject(new Error("record failed"));
        }
      } else {
        if (letter === "B") driver.begin(() => fetcher.fetch());
        else if (letter === "E") {
          const entry = fetcher.pending.shift();
          if (entry) entry.resolve("done");
        } else if (letter === "U") driver.unmount();
      }

      await settle();
      await settle();
      driver.flush();
      assert.equal(driver.snapshot(), fixture.steps[step], `${kind}|${name} after ${letters.slice(0, step + 1).join(" ")}`);
    }
  }
});
