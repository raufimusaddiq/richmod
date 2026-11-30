import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const statuses = ["M.NR{}", "M.CF{}", "M.VD{}"];
const links = ["M.Unlinked{}", "M.ToNext{}", "M.ToPrev{}"];
const salaries = ["M.NoSalary{}", "M.SalaryConfirmed{}", "M.SalaryVoided{}"];
const slots = ["M.SlotA{}", "M.SlotB{}", "M.SlotC{}"];
const dirs = ["M.Next{}", "M.Prev{}"];

const and = (a, b) => `Bool.and(${a}, ${b})`;
const chain = (terms) => terms.length === 1 ? terms[0] : and(terms[0], chain(terms.slice(1)));

function pick(terms, index, proof) {
  let current = proof;
  for (let i = 0; i < index; i++) {
    current = `L.and_right(${terms[i]}, ${chain(terms.slice(i + 1))}, ${current})`;
  }
  if (index === terms.length - 1) return current;
  return `L.and_left(${terms[index]}, ${chain(terms.slice(index + 1))}, ${current})`;
}

const slotEvents = (x) => [
  `M.Confirm{${x}}`,
  `M.ReviewVoid{${x}}`,
  `M.WebVoid{${x}}`,
  `M.Reopen{${x}}`,
  `M.Merge{${x}, M.Next{}}`,
  `M.Merge{${x}, M.Prev{}}`,
  `M.Unmerge{${x}}`,
  `M.MarkSalary{${x}}`,
  `M.RepointSalary{${x}, M.Next{}}`,
  `M.RepointSalary{${x}, M.Prev{}}`,
];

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

out.push("def L.all_states_checked(w):");
emit(1, "match w:");
emit(2, "case M.World{a, b, c}:");
const fields = [];
for (const p of ["a", "b", "c"]) {
  fields.push([p, [`M.Tx{${p}st, ${p}ln, ${p}sl}`]]);
  fields.push([`${p}st`, statuses], [`${p}ln`, links], [`${p}sl`, salaries]);
}
function brute(level, depth) {
  if (level === fields.length) {
    emit(depth, "{==}");
    return;
  }
  const [name, values] = fields[level];
  emit(depth, `match ${name}:`);
  for (const value of values) {
    emit(depth + 1, `case ${value}:`);
    brute(level + 1, depth + 2);
  }
}
if (process.env.SKIP_BRUTE) emit(3, "?TODO"); else brute(0, 3);
out.push("");

const goAll = "M.all_events_ok(w)";
const dbAll = "M.all_db_events_ok(w)";
const goChecked = `L.and_left(${goAll}, ${dbAll}, L.all_states_checked(w))`;
const dbChecked = `L.and_right(${goAll}, ${dbAll}, L.all_states_checked(w))`;
const seo = (x) => `M.slot_events_ok(w, ${x})`;
const slotTerms = slots.map(seo);
out.push("def L.event_checked(w, e):");
const cases = [
  ["M.Confirm{x}", 0, false],
  ["M.ReviewVoid{x}", 1, false],
  ["M.WebVoid{x}", 2, false],
  ["M.Reopen{x}", 3, false],
  ["M.Merge{x, d}", 4, true],
  ["M.Unmerge{x}", 6, false],
  ["M.MarkSalary{x}", 7, false],
  ["M.RepointSalary{x, d}", 8, true],
];
emit(1, "match e:");
for (const [pattern, base, hasDir] of cases) {
  emit(2, `case ${pattern}:`);
  emit(3, "match x:");
  slots.forEach((slot, si) => {
    emit(4, `case ${slot}:`);
    const slotProof = pick(slotTerms, si, goChecked);
    const events = slotEvents(slot).map((ev) => `M.event_ok(w, ${ev})`);
    if (hasDir) {
      emit(5, "match d:");
      dirs.forEach((dir, di) => {
        emit(6, `case ${dir}:`);
        emit(7, pick(events, base + di, slotProof));
      });
    } else {
      emit(5, pick(events, base, slotProof));
    }
  });
}
out.push("");

const dbSlotTerms = slots.map((x) => `M.slot_db_events_ok(w, ${x})`);
const dbSlotEvents = (x) => [
  `M.RawSet{${x}, M.NR{}}`,
  `M.RawSet{${x}, M.CF{}}`,
  `M.RawSet{${x}, M.VD{}}`,
  `M.RawMerge{${x}, M.Next{}}`,
  `M.RawMerge{${x}, M.Prev{}}`,
  `M.RawReverse{${x}}`,
  `M.RawUnmerge{${x}}`,
  `M.RawSalary{${x}}`,
];
const dbCases = [
  ["M.RawSet{x, to}", 0, "to", statuses],
  ["M.RawMerge{x, d}", 3, "d", dirs],
  ["M.RawReverse{x}", 5, null, null],
  ["M.RawUnmerge{x}", 6, null, null],
  ["M.RawSalary{x}", 7, null, null],
];
out.push("def L.db_event_checked(w, e):");
emit(1, "match e:");
for (const [pattern, base, field, values] of dbCases) {
  emit(2, `case ${pattern}:`);
  emit(3, "match x:");
  slots.forEach((slot, si) => {
    emit(4, `case ${slot}:`);
    const slotProof = pick(dbSlotTerms, si, dbChecked);
    const events = dbSlotEvents(slot).map((ev) => `M.db_event_ok(w, ${ev})`);
    if (field) {
      emit(5, `match ${field}:`);
      values.forEach((value, vi) => {
        emit(6, `case ${value}:`);
        emit(7, pick(events, base + vi, slotProof));
      });
    } else {
      emit(5, pick(events, base, slotProof));
    }
  });
}
out.push("");
out.push(`def L.db_step_preserves_invariant(w, e):
  h => L.implies_elim(M.inv(w), M.inv(M.db_step(w, e)), L.db_event_checked(w, e), h)

def L.db_run_preserves_invariant(es, w):
  match es:
    case Nil{}:
      h => h
    case Con{e, rest}:
      h => L.db_run_preserves_invariant(rest, M.db_step(w, e), L.db_step_preserves_invariant(w, e, h))
`);

const after = "M.step(w, e)";
const triple = `M.and3(M.inv(${after}), M.no_revive(w, e), M.go_legal(w, e))`;
const unpacked = `L.implies_elim(M.inv(w), ${triple}, L.event_checked(w, e), h)`;
const tail = and("M.no_revive(w, e)", "M.go_legal(w, e)");
out.push(`def L.step_preserves_invariant(w, e):
  h => L.and_left(M.inv(${after}), ${tail}, ${unpacked})

def step_keeps_no_revive(+w: M.World, +e: M.GoEvent, h: {M.inv(w) == True{} : Bool}) -> {M.no_revive(w, e) == True{} : Bool}:
  L.and_left(M.no_revive(w, e), M.go_legal(w, e), L.and_right(M.inv(${after}), ${tail}, ${unpacked}))

def step_keeps_go_legal(+w: M.World, +e: M.GoEvent, h: {M.inv(w) == True{} : Bool}) -> {M.go_legal(w, e) == True{} : Bool}:
  L.and_right(M.no_revive(w, e), M.go_legal(w, e), L.and_right(M.inv(${after}), ${tail}, ${unpacked}))

def L.run_preserves_invariant(es, w):
  match es:
    case Nil{}:
      h => h
    case Con{e, rest}:
      h => L.run_preserves_invariant(rest, M.step(w, e), L.step_preserves_invariant(w, e, h))

def L.fresh_world_ok():
  {==}

def L.reachable_invariant(es):
  L.run_preserves_invariant(es, M.fresh_world(), L.fresh_world_ok())

def L.db_reachable_invariant(es):
  L.db_run_preserves_invariant(es, M.fresh_world(), L.fresh_world_ok())

def inv_gives_chains(+w: M.World, h: {M.inv(w) == True{} : Bool}) -> {M.chains_live_all(w) == True{} : Bool}:
  L.and_left(M.chains_live_all(w), Bool.and(M.salary_all(w), M.structure_ok(w)), h)

def inv_gives_salary(+w: M.World, h: {M.inv(w) == True{} : Bool}) -> {M.salary_all(w) == True{} : Bool}:
  L.and_left(M.salary_all(w), M.structure_ok(w), L.and_right(M.chains_live_all(w), Bool.and(M.salary_all(w), M.structure_ok(w)), h))

def inv_gives_structure(+w: M.World, h: {M.inv(w) == True{} : Bool}) -> {M.structure_ok(w) == True{} : Bool}:
  L.and_right(M.salary_all(w), M.structure_ok(w), L.and_right(M.chains_live_all(w), Bool.and(M.salary_all(w), M.structure_ok(w)), h))

def L.merged_event_keeps_live_transaction(es):
  inv_gives_chains(M.run(es, M.fresh_world()), L.reachable_invariant(es))

def L.salary_event_follows_transaction(es):
  inv_gives_salary(M.run(es, M.fresh_world()), L.reachable_invariant(es))

def L.active_merge_source_is_voided_and_acyclic(es):
  inv_gives_structure(M.run(es, M.fresh_world()), L.reachable_invariant(es))

def L.only_merge_reversal_revives(es, e):
  step_keeps_no_revive(M.run(es, M.fresh_world()), e, L.reachable_invariant(es))

def L.go_writes_pass_trigger(es, e):
  step_keeps_go_legal(M.run(es, M.fresh_world()), e, L.reachable_invariant(es))
`);

for (const name of [
  "literal_target_never_voided_is_false_for_chains",
  "go_reaches_needs_review_to_confirmed",
  "go_reaches_needs_review_to_voided",
  "go_reaches_confirmed_to_voided",
  "go_reaches_confirmed_to_needs_review",
  "go_reaches_voided_to_needs_review",
  "db_refuses_merge_cycle",
  "db_refuses_merge_into_voided_target",
  "db_refuses_reopen_with_confirmed_salary",
  "db_refuses_revive_without_reversal",
  "db_refuses_salary_on_unconfirmed_transaction",
  "db_revives_on_merge_reversal",
  "db_refuses_reversal_without_revival",
  "db_refuses_salary_source_merge",
]) {
  out.push(`def L.${name}():\n  {==}\n`);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
