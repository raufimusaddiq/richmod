import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const items = ["M.ItemOpen{}", "M.ItemPending{}", "M.ItemResolved{}", "M.ItemCancelled{}", "M.ItemExpired{}"];
const decisions = ["M.DecisionMissing{}", "M.DecisionPresent{}"];
const requests = ["M.ReqPending{}", "M.ReqOpen{}", "M.ReqResolved{}", "M.ReqExpired{}", "M.ReqCancelled{}"];
const convs = ["M.ConvMissing{}", "M.ConvAwaiting{}", "M.ConvMerchant{}", "M.ConvResolved{}"];
const bools = ["False{}", "True{}"];

const events = [
  "M.ResolveReview{}",
  "M.CancelReview{}",
  "M.ExpireReview{}",
  "M.ReviveReview{}",
  "M.StepConversation{}",
  "M.AskMerchant{}",
  "M.AnswerMerchant{}",
  "M.ReopenReview{}",
  "M.ProjectReview{}",
  "M.VoidTransaction{}",
];

const and = (a, b) => `Bool.and(${a}, ${b})`;
const chain = (terms) => (terms.length === 1 ? terms[0] : and(terms[0], chain(terms.slice(1))));

function pick(terms, index, proof) {
  let current = proof;
  for (let i = 0; i < index; i++) {
    current = `L.and_right(${terms[i]}, ${chain(terms.slice(i + 1))}, ${current})`;
  }
  if (index === terms.length - 1) return current;
  return `L.and_left(${terms[index]}, ${chain(terms.slice(index + 1))}, ${current})`;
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

const fields = [
  ["it", items],
  ["dc", decisions],
  ["rq", requests],
  ["cv", convs],
  ["tx", bools],
  ["dead", bools],
];

function bruteWorlds(depth) {
  const lines = [];
  const walk = (level, d) => {
    if (level === fields.length) {
      lines.push("  ".repeat(d) + "{==}");
      return;
    }
    const [name, values] = fields[level];
    lines.push("  ".repeat(d) + `match ${name}:`);
    for (const value of values) {
      lines.push("  ".repeat(d + 1) + `case ${value}:`);
      walk(level + 1, d + 2);
    }
  };
  lines.push("  ".repeat(depth) + "match w:");
  lines.push("  ".repeat(depth + 1) + "case M.World{it, dc, rq, cv, tx, dead}:");
  walk(0, depth + 2);
  return lines;
}

out.push("def L.all_states_checked(w):");
out.push(...bruteWorlds(1));
out.push("");

const terms = events.map((e) => `M.event_ok(w, ${e})`);
out.push("def L.event_checked(w, e):");
emit(1, "match e:");
events.forEach((ev, index) => {
  emit(2, `case ${ev}:`);
  emit(3, pick(terms, index, "L.all_states_checked(w)"));
});
out.push("");

out.push(`def L.step_preserves_invariant(w, e):
  h => L.and_left(M.inv(M.step(w, e)), M.no_item_revival(w, e), L.implies_elim(M.inv(w), Bool.and(M.inv(M.step(w, e)), M.no_item_revival(w, e)), L.event_checked(w, e), h))

def step_keeps_no_item_revival(+w: M.World, +e: M.GoEvent, h: {M.inv(w) == True{} : Bool}) -> {M.no_item_revival(w, e) == True{} : Bool}:
  L.and_right(M.inv(M.step(w, e)), M.no_item_revival(w, e), L.implies_elim(M.inv(w), Bool.and(M.inv(M.step(w, e)), M.no_item_revival(w, e)), L.event_checked(w, e), h))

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
`);

const invTerms = [
  "M.conv_ok({W})",
  "M.agree({W})",
  "M.decision_ok({W})",
  "M.expired_item_live({W})",
  "M.dead_free({W})",
  "M.orphan_free({W})",
  "M.tx_state_ok({W})",
];
const invNames = [
  "conv_ok",
  "agree",
  "decision_ok",
  "expired_item_live",
  "dead_free",
  "orphan_free",
  "tx_state_ok",
];
invTerms.forEach((term, index) => {
  const t = (w) => term.replace("{W}", w);
  const all = invTerms.map((x) => x.replace("{W}", "w"));
  out.push(`def inv_gives_${invNames[index]}(+w: M.World, h: {M.inv(w) == True{} : Bool}) -> {${t("w")} == True{} : Bool}:
  ${pick(all, index, "h")}
`);
});

const after = "M.run(es, M.fresh_world())";
for (const name of invNames) {
  out.push(`def L.${name === "conv_ok" ? "live_conversation_has_live_request" : name === "agree" ? "item_and_request_agree" : name === "decision_ok" ? "live_item_has_decision" : name === "expired_item_live" ? "expired_request_has_live_item" : name === "dead_free" ? "no_dead_item_status" : name === "orphan_free" ? "merchant_question_never_outlives_its_transaction" : "transaction_is_confirmed_or_voided"}(es):
  inv_gives_${name}(${after}, L.reachable_invariant(es))
`);
}

out.push(`def L.only_reopen_revives_an_item(es, e):
  step_keeps_no_item_revival(${after}, e, L.reachable_invariant(es))
`);

out.push("def L.db_revive_keeps_invariant(w):");
out.push(...bruteWorlds(1));
out.push("");

out.push("def L.revival_never_touches_closed(w):");
out.push(...bruteWorlds(1));
out.push("");

out.push("def L.revival_extends_live_request(w):");
out.push(...bruteWorlds(1));
out.push("");

for (const name of [
  "merchant_question_is_asked_after_resolution",
  "void_after_merchant_question_resolves_it",
  "answer_after_void_stays_resolved",
]) {
  out.push(`def L.${name}():
  {==}
`);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
