import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const ind = (d) => "  ".repeat(d);

const srcs = ["M.SrcDraft{}", "M.SrcActive{}", "M.SrcDisabled{}"];
const prevs = ["M.PrevPending{}", "M.PrevProcessing{}", "M.PrevSucceeded{}", "M.PrevFailed{}"];
const cfgs = ["M.CfgMatch{}", "M.CfgStale{}"];
const jobs = ["M.JobNone{}", "M.JobLive{}"];

const fields = [
  ["src", srcs],
  ["prev", prevs],
  ["cfg", cfgs],
  ["job", jobs],
];

const events = [
  "SourceConfigEdit",
  "SourceActivate",
  "SourceDisable",
  "WorkerStart",
  "WorkerSucceed",
  "JobFinalFail",
  "JobReclaimFail",
  "JobVanished",
  "PreviewSweep",
];

function leaf(d) {
  return [`${ind(d)}{==}`];
}

function overFields(level, d, inner) {
  if (level === fields.length) return inner(d);
  const [name, values] = fields[level];
  const lines = [`${ind(d)}match ${name}:`];
  for (const value of values) {
    lines.push(`${ind(d + 1)}case ${value}:`);
    lines.push(...overFields(level + 1, d + 2, inner));
  }
  return lines;
}

function overEvents(d, inner) {
  const lines = [`${ind(d)}match e:`];
  for (const name of events) {
    lines.push(`${ind(d + 1)}case M.${name}{}:`);
    lines.push(...inner(d + 2));
  }
  return lines;
}

out.push(`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L

def bool_disc(b: Bool) -> Type:
  match b:
    case False{}:
      Unit
    case True{}:
      Empty

def absurd(h: {False{} == True{} : Bool}) -> Empty:
  %h : bool_disc(_)
  Unit{}

def empty_elim(-P: Type, e: Empty) -> P:
  match e:

def explode(-P: Type, h: {False{} == True{} : Bool}) -> P:
  empty_elim(P, absurd(h))

def L.and_left(a, b):
  match a:
    case False{}:
      h => h
    case True{}:
      h => {==}

def L.and_right(a, b):
  match a:
    case False{}:
      hi => explode({b == True{} : Bool}, hi)
    case True{}:
      h => h

def L.implies_elim(a, b):
  match a:
    case False{}:
      hi => ha => explode({b == True{} : Bool}, ha)
    case True{}:
      hi => ha => hi
`);

out.push("def L.fresh_world_ok():");
out.push("  {==}");
out.push("");

out.push("def L.event_checked(w, e):");
out.push("  match w:");
out.push("    case M.World{src, prev, cfg, job}:");
out.push(...overFields(0, 3, (d) => overEvents(d, leaf)));
out.push("");

out.push("def L.succeeded_preview_absorbing(w, e):");
out.push("  match w:");
out.push("    case M.World{src, prev, cfg, job}:");
out.push(...overFields(0, 3, (d) => overEvents(d, leaf)));
out.push("");

for (const name of [
  "failed_preview_ignores_start",
  "failed_preview_ignores_final_fail",
  "failed_preview_ignores_reclaim_fail",
  "failed_preview_ignores_config_edit",
  "failed_preview_ignores_activation",
  "failed_preview_ignores_vanish",
  "failed_preview_ignores_sweep",
  "sweep_leaves_a_live_job_alone",
  "sweep_keeps_a_terminal_preview",
  "sweep_fails_only_open_previews_without_a_live_job",
  "sweep_settles_an_orphan_when_it_runs",
]) {
  out.push(`def L.${name}(w):`);
  out.push("  match w:");
  out.push("    case M.World{src, prev, cfg, job}:");
  out.push(...overFields(0, 3, leaf));
  out.push("");
}

out.push(`def L.step_preserves_invariant(w, e):
  h => L.implies_elim(M.inv(w), M.inv(M.step(w, e)), L.event_checked(w, e), h)

def L.run_preserves_invariant(es, w):
  match es:
    case Nil{}:
      h => h
    case Con{e, rest}:
      h => L.run_preserves_invariant(rest, M.step(w, e), L.step_preserves_invariant(w, e, h))

def L.reachable_invariant(es):
  L.run_preserves_invariant(es, M.fresh_world(), L.fresh_world_ok())
`);

for (const name of [
  "final_fail_then_success_never_revives",
  "reclaim_fail_then_late_success_never_revives",
  "unguarded_success_would_revive_a_final_failure",
  "unguarded_success_would_revive_a_reclaim_failure",
  "reclaim_fail_leaves_the_run_live",
  "swept_failed_preview_ignores_a_late_success",
  "vanish_leaves_an_open_preview_orphaned",
  "sweep_settles_an_orphaned_preview",
  "activation_needs_a_succeeded_preview_at_current_config",
  "activation_after_success_is_active",
  "config_edit_blocks_activation",
  "disable_keeps_the_succeeded_preview",
  "disabled_source_can_be_reactivated",
]) {
  out.push(`def L.${name}():`);
  out.push("  {==}");
  out.push("");
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
