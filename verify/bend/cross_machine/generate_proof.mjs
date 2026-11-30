import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const fields = [
  ["tx", ["M.TxNR{}", "M.TxCF{}", "M.TxVD{}"]],
  ["item", ["M.ItemLive{}", "M.ItemRes{}", "M.ItemCanc{}", "M.ItemExp{}"]],
  ["req", ["M.ReqLive{}", "M.ReqRes{}", "M.ReqCanc{}", "M.ReqExp{}"]],
  ["conv", ["M.ConvNone{}", "M.ConvAwait{}", "M.ConvMerchant{}", "M.ConvRes{}"]],
  ["src", ["M.SrcRecv{}", "M.SrcDone{}", "M.SrcReview{}", "M.SrcFail{}", "M.SrcIgnore{}"]],
  ["merge", ["M.MergeNone{}", "M.MergeTarget{}", "M.MergeSource{}"]],
  ["sal", ["M.SalNone{}", "M.SalCF{}", "M.SalVD{}"]],
  ["card", ["M.CardNone{}", "M.CardQueued{}", "M.CardLive{}", "M.CardExp{}"]],
];

const events = [
  "ConfirmReview",
  "RejectReview",
  "MergeDuplicate",
  "Unmerge",
  "VoidWeb",
  "ReopenReview",
  "AskMerchant",
  "AnswerMerchant",
  "MarkSalary",
  "ResolveCycle",
  "ExpireRequest",
  "ReviveCard",
  "ReleaseCard",
  "ExpireCopy",
  "SourceFailure",
  "RefreshSource",
  "TransferIgnore",
  "SalaryIgnore",
  "EvidenceDispute",
];

const laws = [
  ["voided_transaction_is_closed", "M.law_void_closed"],
  ["needs_review_has_a_path", "M.law_needs_review_path"],
  ["confirmed_transaction_is_clean", "M.law_confirmed_clean"],
  ["source_and_transaction_agree", "M.law_source_agree"],
  ["merge_source_is_closed", "M.law_merge_source_closed"],
  ["salary_follows_transaction", "M.law_salary_follows"],
  ["card_chain_holds", "M.law_card_chain"],
  ["item_request_conversation_agree", "M.law_item_request"],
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

out.push("def L.all_states_checked(w):");
out.push(...bruteWorlds(1));
out.push("");

const terms = events.map((e) => `M.law_ok(w, M.${e}{})`);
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

const invTerms = laws.map(([, fn]) => `${fn}({W})`);
invTerms.forEach((term, index) => {
  const t = (w) => term.replace("{W}", w);
  const all = invTerms.map((x) => x.replace("{W}", "w"));
  out.push(`def inv_gives_${laws[index][0]}(+w: M.World, h: {M.inv(w) == True{} : Bool}) -> {${t("w")} == True{} : Bool}:
  ${pick(all, index, "h")}
`);
});

const after = "M.run(es, M.fresh_world())";
for (const [name] of laws) {
  out.push(`def L.${name}(es):
  inv_gives_${name}(${after}, L.reachable_invariant(es))
`);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
