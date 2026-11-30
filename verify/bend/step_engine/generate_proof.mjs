import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const and = (a, b) => `Bool.and(${a}, ${b})`;
const chain = (terms) => (terms.length === 1 ? terms[0] : and(terms[0], chain(terms.slice(1))));

function pick(terms, index, proof) {
  let current = proof;
  for (let i = 0; i < index; i++) {
    current = `and_right(${terms[i]}, ${chain(terms.slice(i + 1))}, ${current})`;
  }
  if (index === terms.length - 1) return current;
  return `and_left(${terms[index]}, ${chain(terms.slice(index + 1))}, ${current})`;
}

const flows = ["M.FlowPayslip{}", "M.FlowBank{}", "M.FlowScreenshot{}", "M.FlowFacts{}", "M.FlowCycle{}", "M.FlowEvidence{}"];
const phases = ["M.PhDetail{}", "M.PhAmount{}", "M.PhDate{}", "M.PhBankAcct{}", "M.PhConfirm{}", "M.PhMerchant{}", "M.PhCategory{}", "M.PhCycAcct{}", "M.PhCycAmt{}", "M.PhDone{}", "M.PhQueued{}"];

const accounts = ["M.AcctA{}", "M.AcctB{}"];
const amounts = ["M.Amt1{}", "M.Amt2{}", "M.Amt3{}"];
const resolutions = ["M.Res1{}", "M.Res2{}", "M.Res3{}"];
const slots = ["M.SlotEmpty{}", ...accounts.flatMap((a) => amounts.map((m) => `M.SlotHeld{${a}, ${m}}`))];
const cycPhases = ["M.CycDetail{}", "M.CycAcct{}", "M.CycAmt{}", "M.CycDone{}"];
const pendings = ["None{}", ...accounts.map((a) => `Some{${a}}`)];

const cycEvents = [
  ["M.Choose{a}", "a", accounts.map((a) => [`${a}`, `M.Choose{${a}}`])],
  ["M.Enter{m}", "m", amounts.map((m) => [`${m}`, `M.Enter{${m}}`])],
  ["M.All{}", null, [[null, "M.All{}"]]],
  ["M.Back{}", null, [[null, "M.Back{}"]]],
  ["M.Cancel{}", null, [[null, "M.Cancel{}"]]],
];
const cycEventList = cycEvents.flatMap(([, , events]) => events.map(([, ev]) => ev));

const ubPhases = ["M.UbBefore{}", "M.UbAt{}", "M.UbAfter{}"];
const ubCounts = ["M.C0{}", "M.C1{}", "M.C2{}"];
const txStates = ["M.TxConfirmed{}", "M.TxVoided{}", "M.TxReview{}"];
const ubEvents = ["M.UbTap{}", "M.UbExpire{}", "M.UbAdvance{}"];

out.push(`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L

def bool_disc(b: Bool) -> Type:
  match b:
    case False{}:
      Unit
    case True{}:
      Empty

def false_is_not_true(h: {False{} == True{} : Bool}) -> Empty:
  %h : bool_disc(_)
  Unit{}

def absurd(-P: Type, e: Empty) -> P:
  match e:

def and_left(a: Bool, b: Bool, h: {Bool.and(a, b) == True{} : Bool}) -> {a == True{} : Bool}:
  match a:
    case False{}:
      absurd({a == True{} : Bool}, false_is_not_true(h))
    case True{}:
      {==}

def and_right(a: Bool, b: Bool, h: {Bool.and(a, b) == True{} : Bool}) -> {b == True{} : Bool}:
  match a:
    case False{}:
      absurd({b == True{} : Bool}, false_is_not_true(h))
    case True{}:
      h

def implies_elim(a: Bool, b: Bool, hi: {M.implies(a, b) == True{} : Bool}, ha: {a == True{} : Bool}) -> {b == True{} : Bool}:
  match a:
    case False{}:
      absurd({b == True{} : Bool}, false_is_not_true(ha))
    case True{}:
      hi
`);

out.push("def L.every_reachable_step_defined(f, p):");
emit(1, "match f:");
for (const flow of flows) {
  emit(2, `case ${flow}:`);
  emit(3, "match p:");
  for (const phase of phases) {
    emit(4, `case ${phase}:`);
    emit(5, "{==}");
  }
}
out.push("");

out.push("def L.fresh_cycles_start_well(r):");
emit(1, "match r:");
for (const r of resolutions) {
  emit(2, `case ${r}:`);
  emit(3, "{==}");
}
out.push("");

out.push("def L.cycle_states_safe(c):");
emit(1, "match c:");
emit(2, "case M.Cyc{r, s1, s2, ph, pnd}:");
function brute(level, depth) {
  const levels = [["r", resolutions], ["s1", slots], ["s2", slots], ["ph", cycPhases], ["pnd", pendings]];
  if (level === levels.length) {
    emit(depth, "{==}");
    return;
  }
  const [name, values] = levels[level];
  emit(depth, `match ${name}:`);
  for (const value of values) {
    emit(depth + 1, `case ${value}:`);
    brute(level + 1, depth + 2);
  }
}
if (process.env.SKIP_BRUTE) emit(3, "?TODO");
else brute(0, 3);
out.push("");

const stateOkTerms = ["M.cyc_all_events_ok(c)", "M.done_absorbs_all(c)", "M.progress_guarded(c)", "M.cancel_clears(c)"];
const allEventsProof = `and_left(${stateOkTerms[0]}, ${chain(stateOkTerms.slice(1))}, L.cycle_states_safe(c))`;
const eventCheck = (index) => pick(cycEventList.map((ev) => `M.cyc_event_ok(c, ${ev})`), index, allEventsProof);
const eventOkTerms = (ev) => [`M.inv(M.cyc_step(c, ${ev}))`, `M.done_absorbing(c, ${ev})`, `M.cancel_authored(c, ${ev})`];
const preservesLeaf = (ev, index) => `h => and_left(M.inv(M.cyc_step(c, ${ev})), ${chain(eventOkTerms(ev).slice(1))}, implies_elim(M.inv(c), ${chain(eventOkTerms(ev))}, ${eventCheck(index)}, h))`;

const invTerms = (w) => [`M.within_total(${w})`, `M.done_is_exact(${w})`, `M.no_pending_done(${w})`, and(`M.cyc_distinct(${w})`, and(`M.rem_positive(${w})`, and(`M.pending_free(${w})`, `M.acct_ready(${w})`)))];

out.push("def L.cyc_step_preserves_invariant(c, e):");
emit(1, "match e:");
let eventIndex = 0;
for (const [pattern, field, events] of cycEvents) {
  emit(2, `case ${pattern}:`);
  if (field) {
    emit(3, `match ${field}:`);
    events.forEach(([pattern, ev], offset) => {
      const index = eventIndex + offset;
      emit(4, `case ${pattern}:`);
      emit(5, preservesLeaf(ev, index));
    });
    eventIndex += events.length;
  } else {
    const ev = events[0][1];
    emit(3, preservesLeaf(ev, eventIndex));
    eventIndex += 1;
  }
}
out.push("");

out.push(`def settled_exact(+w: M.Cyc, h: {M.inv(w) == True{} : Bool}) -> {M.done_is_exact(w) == True{} : Bool}:
  ${pick(invTerms("w"), 1, "h")}

def L.cyc_run_preserves_invariant(es, c):
  match es:
    case Nil{}:
      h => h
    case Con{e, rest}:
      h => L.cyc_run_preserves_invariant(rest, M.cyc_step(c, e), L.cyc_step_preserves_invariant(c, e, h))

def L.reachable_cycles_stay_within_residual(es, r):
  match r:
    case M.Res1{}:
      L.cyc_run_preserves_invariant(es, M.fresh_cyc(M.Res1{}), L.fresh_cycles_start_well(M.Res1{}))
    case M.Res2{}:
      L.cyc_run_preserves_invariant(es, M.fresh_cyc(M.Res2{}), L.fresh_cycles_start_well(M.Res2{}))
    case M.Res3{}:
      L.cyc_run_preserves_invariant(es, M.fresh_cyc(M.Res3{}), L.fresh_cycles_start_well(M.Res3{}))

def L.reachable_settlements_are_exact(es, r):
  match r:
    case M.Res1{}:
      settled_exact(M.cyc_run(es, M.fresh_cyc(M.Res1{})), L.reachable_cycles_stay_within_residual(es, M.Res1{}))
    case M.Res2{}:
      settled_exact(M.cyc_run(es, M.fresh_cyc(M.Res2{})), L.reachable_cycles_stay_within_residual(es, M.Res2{}))
    case M.Res3{}:
      settled_exact(M.cyc_run(es, M.fresh_cyc(M.Res3{})), L.reachable_cycles_stay_within_residual(es, M.Res3{}))

def L.settled_splits_absorb_later_events(c):
  ${pick(stateOkTerms, 1, "L.cycle_states_safe(c)")}

def L.cancel_writes_nothing(c):
  ${pick(stateOkTerms, 3, "L.cycle_states_safe(c)")}

def L.live_states_progress(c):
  ${pick(stateOkTerms, 2, "L.cycle_states_safe(c)")}
`);

out.push("def L.ub_window_safe(u, e):");
emit(1, "match u:");
emit(2, "case M.Ub{ph, closed, edits, created, st}:");
emit(3, "match ph:");
for (const phase of ubPhases) {
  emit(4, `case ${phase}:`);
  emit(5, "match closed:");
  for (const closed of ["False{}", "True{}"]) {
    emit(6, `case ${closed}:`);
    emit(7, "match edits:");
    for (const edit of ubCounts) {
      emit(8, `case ${edit}:`);
      emit(9, "match created:");
      for (const created of ubCounts) {
        emit(10, `case ${created}:`);
        emit(11, "match st:");
        for (const st of txStates) {
          emit(12, `case ${st}:`);
          emit(13, "match e:");
          for (const ev of ubEvents) {
            emit(14, `case ${ev}:`);
            emit(15, "{==}");
          }
        }
      }
    }
  }
}
out.push("");

out.push("def L.ub_phase_never_back(u, e):");
{
  const levels = [["ph", ubPhases], ["closed", ["False{}", "True{}"]], ["edits", ubCounts], ["created", ubCounts], ["st", txStates]];
  const tree = (depth, level) => {
    if (level === levels.length) {
      emit(depth, "match e:");
      for (const ev of ubEvents) {
        emit(depth + 1, `case ${ev}:`);
        emit(depth + 2, "{==}");
      }
      return;
    }
    const [name, values] = levels[level];
    emit(depth, `match ${name}:`);
    for (const value of values) {
      emit(depth + 1, `case ${value}:`);
      tree(depth + 2, level + 1);
    }
  };
  emit(1, "match u:");
  emit(2, "case M.Ub{ph, closed, edits, created, st}:");
  tree(3, 0);
}
out.push("");

out.push("def L.ub_inv_step(u, e, h):");
{
  const levels = [["ph", ubPhases], ["closed", ["False{}", "True{}"]], ["edits", ubCounts], ["created", ubCounts], ["st", txStates]];
  const tree = (depth, level, chosen) => {
    if (level === levels.length) {
      emit(depth, "match e:");
      for (const ev of ubEvents) {
        emit(depth + 1, `case ${ev}:`);
        emit(depth + 2, chosen === "M.C0{}"
          ? "{==}"
          : "absurd({M.ub_inv(M.ub_step(u, e)) == True{} : Bool}, false_is_not_true(h))");
      }
      return;
    }
    const [name, values] = levels[level];
    emit(depth, `match ${name}:`);
    for (const value of values) {
      emit(depth + 1, `case ${value}:`);
      tree(depth + 2, level + 1, name === "created" ? value : chosen);
    }
  };
  emit(1, "match u:");
  emit(2, "case M.Ub{ph, closed, edits, created, st}:");
  tree(3, 0, null);
}
out.push("");

out.push(`def ub_keep(+es: List<&2, M.UbEv>, +u: M.Ub, h: {M.ub_inv(u) == True{} : Bool}) -> {M.ub_inv(M.ub_run(es, u)) == True{} : Bool}:
  match es:
    case Nil{}:
      h
    case Con{e, rest}:
      ub_keep(rest, M.ub_step(u, e), L.ub_inv_step(u, e, h))

def L.ub_run_creates_no_transaction(es):
  ub_keep(es, M.fresh_ub(), {==})
`);

out.push("def L.every_reachable_flow_ends(f, p):");
emit(1, "match f:");
for (const flow of flows) {
  emit(2, `case ${flow}:`);
  emit(3, "match p:");
  for (const phase of phases) {
    emit(4, `case ${phase}:`);
    emit(5, "{==}");
  }
}
out.push("");

out.push("def L.flow_rank_progresses(f, p):");
emit(1, "match f:");
for (const flow of flows) {
  emit(2, `case ${flow}:`);
  emit(3, "match p:");
  for (const phase of phases) {
    emit(4, `case ${phase}:`);
    emit(5, "{==}");
  }
}
out.push("");

out.push("def L.flow_next_stays_reachable(f, p):");
emit(1, "match f:");
for (const flow of flows) {
  emit(2, `case ${flow}:`);
  emit(3, "match p:");
  for (const phase of phases) {
    emit(4, `case ${phase}:`);
    emit(5, "{==}");
  }
}
out.push("");

out.push("def L.four_slot_allocation_safe(al):");
{
  const gr = ["M.GRes1{}", "M.GRes2{}", "M.GRes3{}", "M.GRes4{}"];
  const gn = ["M.GHeld0{}", "M.GHeld1{}", "M.GHeld2{}", "M.GHeld3{}", "M.GHeld4{}"];
  const gp = ["M.GOpen{}", "M.GClosed{}"];
  const levels = [["r", gr], ["n", gn], ["ph", gp]];
  const tree = (depth, level) => {
    if (level === levels.length) {
      emit(depth, "{==}");
      return;
    }
    const [name, values] = levels[level];
    emit(depth, `match ${name}:`);
    for (const value of values) {
      emit(depth + 1, `case ${value}:`);
      tree(depth + 2, level + 1);
    }
  };
  emit(1, "match al:");
  emit(2, "case M.GAl{r, n, ph}:");
  tree(3, 0);
}
out.push("");

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
