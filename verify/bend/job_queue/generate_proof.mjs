import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const ind = (d) => "  ".repeat(d);

const sts = ["M.Pending{}", "M.Running{}", "M.Succeeded{}", "M.Failed{}"];
const attempts = ["M.A0{}", "M.A1{}", "M.A2{}", "M.A3{}"];
const owners = ["M.NoOwner{}", "M.W1{}", "M.W2{}"];
const leases = ["M.Dead{}", "M.Live{}"];
const hooks = ["M.H0{}", "M.H1{}"];
const rows = ["M.RowOpen{}", "M.RowSettled{}"];
const workers = ["M.Worker1{}", "M.Worker2{}"];

const fields = [
  ["st", sts],
  ["attempts", attempts],
  ["owner", owners],
  ["lease", leases],
  ["hook", hooks],
  ["row", rows],
];

function leaf(d) {
  return [`${ind(d)}{==}`];
}


function overEnum(name, values, d, inner) {
  const lines = [`${ind(d)}match ${name}:`];
  for (const value of values) {
    lines.push(`${ind(d + 1)}case ${value}:`);
    lines.push(...inner(d + 2));
  }
  return lines;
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

function overWhoEvents(d, inner) {
  const lines = [`${ind(d)}match e:`];
  const named = ["Claim", "Succeed", "FailJob", "DeferJob", "ReleaseJob", "RenewLease"];
  for (const name of named) {
    lines.push(`${ind(d + 1)}case M.${name}{who}:`);
    lines.push(`${ind(d + 2)}match who:`);
    for (const who of workers) {
      lines.push(`${ind(d + 3)}case ${who}:`);
      lines.push(...inner(d + 4));
    }
  }
  lines.push(`${ind(d + 1)}case M.ExpireLease{}:`);
  lines.push(...inner(d + 2));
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
      h => explode({b == True{} : Bool}, h)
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
out.push("    case M.World{st, attempts, owner, lease, hook, row}:");
out.push(...overFields(0, 3, (d) => overWhoEvents(d, leaf)));
out.push("");

out.push("def L.terminal_states_are_absorbing(w, e):");
out.push("  match w:");
out.push("    case M.World{st, attempts, owner, lease, hook, row}:");
out.push("      match st:");
out.push("        case M.Succeeded{}:");
out.push(...overFields(1, 5, (d) => overWhoEvents(d, leaf)));
out.push("        case M.Failed{}:");
out.push(...overFields(1, 5, (d) => overWhoEvents(d, leaf)));
out.push("        case M.Pending{}:");
out.push("          {==}");
out.push("        case M.Running{}:");
out.push("          {==}");
out.push("");

out.push("def L.stale_worker_settles_nothing(w, who):");
out.push("  match w:");
out.push("    case M.World{st, attempts, owner, lease, hook, row}:");
out.push(...overFields(0, 3, (d) => overEnum("who", workers, d, leaf)));
out.push("");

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

def L.reachable_attempts_ok(es):
  L.and_left(M.attempts_ok(M.run(es, M.fresh_world())), M.shape_ok(M.run(es, M.fresh_world())), L.reachable_invariant(es))

def L.reachable_shape_ok(es):
  L.and_right(M.attempts_ok(M.run(es, M.fresh_world())), M.shape_ok(M.run(es, M.fresh_world())), L.reachable_invariant(es))

def shape_failed_of_shape(+w: M.World, h: {M.shape_ok(w) == True{} : Bool}) -> {M.shape_failed(w) == True{} : Bool}:
  L.and_right(M.shape_succeeded(w), M.shape_failed(w), L.and_right(M.shape_running(w), Bool.and(M.shape_succeeded(w), M.shape_failed(w)), L.and_right(M.shape_pending(w), Bool.and(M.shape_running(w), Bool.and(M.shape_succeeded(w), M.shape_failed(w))), h)))

def L.reachable_failed_ran_final_failure(es):
  shape_failed_of_shape(M.run(es, M.fresh_world()), L.and_right(M.attempts_ok(M.run(es, M.fresh_world())), M.shape_ok(M.run(es, M.fresh_world())), L.reachable_invariant(es)))
`);

for (const name of [
  "reclaim_past_max_fails",
  "reclaim_past_max_runs_the_terminal_step",
  "stale_settle_after_reclaim_changes_nothing",
  "success_is_absorbing",
  "failure_is_absorbing",
  "defer_returns_the_attempt",
  "release_returns_the_attempt",
  "owner_can_renew_before_reclaim",
  "renewed_lease_blocks_reclaim",
]) {
  out.push(`def L.${name}():`);
  out.push("  {==}");
  out.push("");
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
