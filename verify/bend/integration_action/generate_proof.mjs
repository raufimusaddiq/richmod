import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const acts = ["M.ActNone{}", "M.ActOpen{}", "M.ActResolved{}", "M.ActDismissed{}", "M.ActExpired{}"];
const srcs = ["M.SRecv{}", "M.SProc{}", "M.SFail{}", "M.SDone{}", "M.SIgnore{}"];
const events = ["M.EvSweep{}", "M.EvUserResolve{}", "M.EvAutoResolve{}", "M.EvSourceRefail{}"];

const states = [];
for (const act of acts) for (const src of srcs) {
  states.push(`M.St{${act}, ${src}}`);
}

function brute(params, depth) {
  if (params.length === 0) {
    emit(depth, "{==}");
    return;
  }
  const [name, values] = params[0];
  emit(depth, `match ${name}:`);
  for (const value of values) {
    emit(depth + 1, `case ${value}:`);
    brute(params.slice(1), depth + 2);
  }
}

function proof(name, params) {
  out.push(`def L.${name}(${params.map((p) => p[0]).join(", ")}):`);
  brute(params, 1);
  out.push("");
}

out.push(`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L
`);

for (const name of ["settled_action_never_rewritten", "no_event_expires_an_action", "no_event_dismisses_an_action", "ignored_source_is_absorbing"]) {
  proof(name, [["e", events], ["s", states]]);
}

for (const name of ["resolve_ignores_only_live_source", "sweep_creates_only_from_live_source", "sweep_needs_no_action", "resolve_needs_open", "dismissed_action_survives_source_refail"]) {
  proof(name, [["s", states]]);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
