import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const fields = [
  ["prop", ["M.PropNone{}", "M.PropPending{}", "M.PropReview{}", "M.PropAccepted{}", "M.PropRejected{}", "M.PropMerged{}"]],
  ["ev", ["M.EvNone{}", "M.EvActive{}", "M.EvReversed{}"]],
  ["a", ["M.TxNone{}", "M.TxNR{}", "M.TxCF{}", "M.TxVD{}"]],
  ["b", ["M.TxNone{}", "M.TxNR{}", "M.TxCF{}", "M.TxVD{}"]],
  ["link", ["M.LinkNone{}", "M.LinkA{}", "M.LinkB{}"]],
  ["copy", ["M.CopyNone{}", "M.CopyMerged{}", "M.CopyAccepted{}", "M.CopyReversed{}"]],
];

const events = [
  "ProcessCreate",
  "ProcessMerge",
  "ProcessReview",
  "ProcessAmbiguous",
  "ConfirmA",
  "ConfirmB",
  "RejectA",
  "RejectB",
  "AcceptProposal",
  "RejectProposal",
  "ReopenRejected",
  "MergeA",
  "MergeB",
  "UnmergeA",
  "UnmergeB",
  "Reprocess",
];

const invTerms = [
  "M.law_none_flat(w)",
  "M.law_evidence_tracks(w)",
  "M.law_accepted_has_transaction(w)",
  "M.law_rejected_not_merged(w)",
  "M.law_merged_shape(w)",
  "M.law_link_implies_merged(w)",
  "M.law_copy_needs_link(w)",
  "M.law_copy_reversed_unlinked(w)",
  "M.law_review_target_waits(w)",
  "M.law_merge_one_live(w)",
];

const laws = [
  ["none_stays_flat", "M.law_none_flat", 0],
  ["evidence_tracks_status", "M.law_evidence_tracks", 1],
  ["accepted_has_transaction", "M.law_accepted_has_transaction", 2],
  ["merged_shape", "M.law_merged_shape", 4],
  ["merge_one_live", "M.law_merge_one_live", 9],
];

const standalone = [
  ["matching_verdicts", "M.all_verdicts_ok"],
  ["process_idempotent", "M.all_idempotent_ok"],
  ["mirror_symmetry", "M.law_mirror"],
  ["merge_target_actions_keep_source", "M.law_target_actions_keep_source"],
  ["unmerge_after_confirm_reopens_source", "M.law_unmerge_reopens_source"],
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
  lines.push("  ".repeat(depth + 1) + `case M.World{${fields.map((f) => f[0]).join(", ")}}:`);
  walk(0, depth + 2);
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

out.push("def L.all_states_checked(w):");
out.push(...bruteWorlds(1));
out.push("");

for (const [name, fn] of standalone) {
  out.push(`def L.${name}(w):`);
  out.push(...bruteWorlds(1));
  out.push("");
}

const terms = events.map((ev) => `M.law_ok(w, M.${ev}{})`);
out.push("def L.event_checked(w, e):");
emit(1, "match e:");
events.forEach((ev, index) => {
  emit(2, `case M.${ev}{}:`);
  emit(3, pick(terms, index, "L.all_states_checked(w)"));
});
out.push("");

out.push(`def L.step_preserves_invariant(w, e):
  h => L.implies_elim(M.inv(w), M.inv(M.step(w, e)), L.event_checked(w, e), h)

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

laws.forEach(([name, fn, invIndex]) => {
  out.push(`def inv_gives_${name}(+w: M.World, h: {M.inv(w) == True{} : Bool}) -> {${fn}(w) == True{} : Bool}:
  ${pick(invTerms, invIndex, "h")}
`);
});

const after = "M.run(es, M.fresh_world())";
for (const [name] of laws) {
  out.push(`def L.${name}(es):
  inv_gives_${name}(${after}, L.reachable_invariant(es))
`);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
