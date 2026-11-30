import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const sigs = ["M.SigPend{}", "M.SigSucc{}", "M.SigFail{}"];
const jobs = ["M.JNone{}", "M.JPend{}", "M.JRun{}", "M.JFail{}", "M.JSucc{}"];
const ages = ["M.AFresh{}", "M.AOld{}"];
const events = ["M.EvComplete{}", "M.EvFail{}", "M.EvClaim{}", "M.EvDefer{}", "M.EvRetry{}", "M.EvFinalFail{}", "M.EvJobSucceed{}", "M.EvSweep{}", "M.EvOlder{}"];

const states = [];
for (const sig of sigs) for (const job of jobs) for (const age of ages) {
  states.push(`M.St{${sig}, ${job}, ${age}}`);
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

proof("terminal_absorbing", [["e", events], ["s", states]]);

for (const name of [
  "sweep_spares_live_job",
  "sweep_fails_orphan",
  "sweep_never_succeeds",
  "sweep_idempotent",
  "retry_keeps_pending",
  "final_failure_fails_pending",
  "complete_requires_pending",
  "succeeded_is_never_swept",
  "job_success_leaves_pending_for_sweep",
]) {
  proof(name, [["s", states]]);
}

for (const name of ["complete_beats_late_fail", "fail_beats_late_complete"]) {
  proof(name, [["s", states]]);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
