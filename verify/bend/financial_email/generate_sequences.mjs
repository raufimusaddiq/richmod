import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));

const preview = [
  ["S,W"],
  ["S,F"],
  ["S,R"],
  ["W"],
  ["F"],
  ["R"],
  ["S,S,W"],
  ["S,W,F"],
  ["S,W,R"],
  ["S,F,F"],
  ["S,R,S"],
  ["S,F,R"],
  ["K"],
  ["V"],
  ["V,K"],
  ["K,F"],
  ["S,K"],
  ["S,V"],
  ["S,V,K"],
];

const freshSource = ["A", "E", "D", "DA", "AA", "EE", "DE"];
const testedSource = ["A", "AA", "DA", "E", "EA", "AE", "DEA", "AADA"];

const event = {
  E: "M.SourceConfigEdit{}",
  A: "M.SourceActivate{}",
  D: "M.SourceDisable{}",
  S: "M.WorkerStart{}",
  W: "M.WorkerSucceed{}",
  F: "M.JobFinalFail{}",
  R: "M.JobReclaimFail{}",
  V: "M.JobVanished{}",
  K: "M.PreviewSweep{}",
};

const world = (src, prev, cfg, job) => `M.World{M.${src}{}, M.${prev}{}, M.${cfg}{}, M.${job}{}}`;

const rows = [];

function emit(name, seed, codes, startExpr, events) {
  const defs = [];
  let previous = null;
  for (let i = 0; i < events.length; i++) {
    const ref = `${name}_w${i + 1}`;
    defs.push(`def ${ref}() -> M.World:`);
    defs.push(`  M.step(${previous === null ? startExpr : `${previous}()`}, ${event[events[i]]})`);
    defs.push("");
    previous = ref;
  }
  const parts = [`"${seed}|${codes}|" ++ F.show_world(${startExpr})`];
  for (let i = 1; i <= events.length; i++) parts.push(`"|" ++ F.show_world(${name}_w${i}())`);
  defs.push(`def ${name}() -> String:`);
  defs.push(`  ${parts.join(" ++ ")} ++ "\\n"`);
  defs.push("");
  rows.push(name);
  return defs;
}

const out = ["import Base", "import ./FIXTURE.bend as F", "import ./MODEL.bend as M", ""];

preview.forEach(([codes], i) => {
  out.push(...emit(`p${i}`, "P|-", codes, "M.fresh_world()", codes.split(",")));
});

freshSource.forEach((codes, i) => {
  out.push(...emit(`f${i}`, "S|fresh", codes, "M.fresh_world()", codes.split("")));
});

testedSource.forEach((codes, i) => {
  out.push(...emit(`t${i}`, "S|tested", codes, world("SrcDraft", "PrevSucceeded", "CfgMatch", "JobNone"), codes.split("")));
});

out.push("def main() -> IO(Unit):");
out.push("  do IO<Unit>:");
out.push(`    IO.print(${rows.map((name) => `${name}()`).join(" ++ ")})`);

writeFileSync(join(here, "SEQUENCES.bend"), out.join("\n"));
