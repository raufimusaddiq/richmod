import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];

const cards = [
  "QueuedActive", "QueuedExpired", "PendingActive", "Sending", "PendingClosed", "SentActive",
  "SentClosed", "ExpiredOpen", "ExpiredRevivable", "ExpiredUnsent", "ExpiredClosed", "Gone",
].map((c) => `M.${c}{}`);
const ops = ["ODeliver", "OFail", "OClose", "OExpire", "OExpireCopy", "OClaim", "ORevive", "ODrop", "ODemote"].map((o) => `M.${o}{}`);
const touches = ["TDeliver", "TFail", "TClose", "TExpire", "TExpireCopy", "TClaim"].map((t) => `M.${t}{}`);
const classes = ["CIdle", "CWait", "CPend", "CFly", "CSent"].map((c) => `M.${c}{}`);
const loads = ["LoadZero", "LoadOne", "LoadMany"].map((l) => `M.${l}{}`);
const bools = ["False{}", "True{}"];
const liveCards = { "M.PendingActive{}": "pend", "M.Sending{}": "fly", "M.SentActive{}": "sent" };
const waitCards = new Set(["M.QueuedActive{}", "M.QueuedExpired{}"]);

const ind = (d) => "  ".repeat(d);

function finite(name, params, goal, outer) {
  out.push(`def ${name}(${params}) -> {${goal} == True{} : Bool}:`);
  out.push(...outer(1));
  out.push("");
}

function overCards(varName, depth, inner) {
  const lines = [`${ind(depth)}match ${varName}:`];
  for (const c of cards) {
    lines.push(`${ind(depth + 1)}case ${c}:`);
    lines.push(...inner(depth + 2, c));
  }
  return lines;
}

function overList(varName, values, depth, inner) {
  const lines = [`${ind(depth)}match ${varName}:`];
  for (const v of values) {
    lines.push(`${ind(depth + 1)}case ${v}:`);
    lines.push(...inner(depth + 2, v));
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

def bool_disc_true(b: Bool) -> Type:
  match b:
    case False{}:
      Empty
    case True{}:
      Unit

def false_is_not_true(h: {False{} == True{} : Bool}) -> Empty:
  %h : bool_disc(_)
  Unit{}

def true_is_not_false(h: {True{} == False{} : Bool}) -> Empty:
  %h : bool_disc_true(_)
  Unit{}

def absurd(-P: Type, e: Empty) -> P:
  match e:

def implies_elim(a: Bool, b: Bool, hi: {M.implies(a, b) == True{} : Bool}, ha: {a == True{} : Bool}) -> {b == True{} : Bool}:
  match a:
    case False{}:
      absurd({b == True{} : Bool}, false_is_not_true(ha))
    case True{}:
      hi

def implies_true(a: Bool, b: Bool, hb: {b == True{} : Bool}) -> {M.implies(a, b) == True{} : Bool}:
  match a:
    case False{}:
      {==}
    case True{}:
      hb

def negate_false(b: Bool, h: {b == False{} : Bool}) -> {M.negate(b) == True{} : Bool}:
  match b:
    case False{}:
      {==}
    case True{}:
      absurd({M.negate(True{}) == True{} : Bool}, true_is_not_false(h))

def apply_gone(o: M.Op, b: Bool) -> {M.apply(o, M.Gone{}, b) == M.Gone{} : M.Card}:
  match o:
${ops.map((o) => `    case ${o}:\n      {==}`).join("\n")}

def add_comm(c1: M.Cls, c2: M.Cls, x: M.Sum) -> {M.add(c1, M.add(c2, x)) == M.add(c2, M.add(c1, x)) : M.Sum}:
  match c1 c2:
${classes.flatMap((a) => classes.map((b) => `    case ${a} ${b}:\n      match x:\n        case M.Sum{p, f, s, w}:\n          {==}`)).join("\n")}
`);

function sumSplitEq(depth) {
  const lines = [`${ind(depth)}match x:`, `${ind(depth + 1)}case M.Sum{p, f, s, w}:`, `${ind(depth + 2)}match p f s w:`];
  for (const p of loads) for (const f of loads) for (const s of loads) for (const w of bools) {
    lines.push(`${ind(depth + 3)}case ${p} ${f} ${s} ${w}:`);
    lines.push(`${ind(depth + 4)}{==}`);
  }
  return lines;
}

out.push(`def dem_add(c: M.Card, x: M.Sum) -> {M.dem(M.add(M.cls(c), x)) == M.add(M.cls(M.apply(M.ODemote{}, c, False{})), M.dem(x)) : M.Sum}:`);
out.push(...overCards("c", 1, (d) => sumSplitEq(d)));
out.push("");

finite("act_safe", "k: M.Touch, c: M.Card, x: M.Sum",
  "M.implies(M.ok(M.add(M.cls(c), x)), M.safe(M.add(M.cls(M.apply(M.op_of(k), c, M.live_any(x))), x)))",
  (d) => overList("k", touches, d, (d2) => overCards("c", d2, (d3) => sumSplitEq(d3))));
finite("release_live", "x: M.Sum", "M.implies(M.live_any(x), M.implies(M.safe(x), M.ok(x)))", (d) => sumSplitEq(d));
finite("promote_wait", "x: M.Sum", "M.implies(M.negate(M.live_any(M.add(M.CWait{}, x))), M.ok(M.add(M.CPend{}, x)))", (d) => sumSplitEq(d));
for (const [card, label] of Object.entries(liveCards)) {
  finite(`promote_live_${label}`, "x: M.Sum, y: M.Sum", `M.implies(M.negate(M.live_any(M.add(M.cls(${card}), x))), M.ok(M.add(M.cls(${card}), y)))`, (d) => sumSplitEq(d));
}
finite("continue_ok", "c: M.Card, x: M.Sum", "M.implies(M.ok(M.add(M.cls(c), x)), M.ok(M.add(M.CSent{}, M.dem(x))))",
  (d) => overCards("c", d, (d2) => sumSplitEq(d2)));
finite("renew_ok_finite", "c: M.Card, x: M.Sum", "M.implies(M.renewable(c), M.implies(M.ok(M.add(M.cls(c), x)), M.ok(M.add(M.cls(M.apply(M.ORevive{}, c, False{})), M.dem(x)))))",
  (d) => overCards("c", d, (d2) => sumSplitEq(d2)));
finite("admit_ok_finite", "x: M.Sum", "M.implies(M.ok(x), M.ok(M.add(M.cls(M.admitted(x)), x)))", (d) => sumSplitEq(d));
finite("ok_safe", "x: M.Sum", "M.implies(M.ok(x), M.safe(x))", (d) => sumSplitEq(d));
finite("ok_view", "x: M.Sum", "M.implies(M.ok(x), M.view(x))", (d) => sumSplitEq(d));

out.push(`def close_not_waiting(c: M.Card, b: Bool, h: {M.request_active(c) == True{} : Bool}) -> {M.is_waiting(M.apply(M.OClose{}, c, b)) == False{} : Bool}:`);
out.push(...overCards("c", 1, (d, c) => c === "M.QueuedExpired{}"
  ? [`${ind(d)}absurd({M.is_waiting(M.apply(M.OClose{}, ${c}, b)) == False{} : Bool}, false_is_not_true(h))`]
  : [`${ind(d)}{==}`]));
out.push("");
out.push(`def close_not_live(c: M.Card, b: Bool) -> {M.is_live(M.apply(M.OClose{}, c, b)) == False{} : Bool}:`);
out.push(...overCards("c", 1, (d) => [`${ind(d)}{==}`]));
out.push("");

out.push(`def promote_prefix(+p: List<&2, M.Card>, +r: List<&2, M.Card>, hw: {M.waiting(p) == False{} : Bool}) -> {M.promote_first(List.append(&2, M.Card, p, r)) == List.append(&2, M.Card, p, M.promote_first(r)) : List<&2, M.Card>}:
  match p:
    case Nil{}:
      {==}
    case h <> t:
      match h:`);
for (const c of cards) {
  out.push(`        case ${c}:`);
  if (waitCards.has(c)) {
    out.push(`          absurd({M.promote_first(List.append(&2, M.Card, ${c} <> t, r)) == List.append(&2, M.Card, ${c} <> t, M.promote_first(r)) : List<&2, M.Card>}, true_is_not_false(hw))`);
  } else {
    out.push(`          %promote_prefix(t, r, hw) : {${c} <> M.promote_first(List.append(&2, M.Card, t, r)) == ${c} <> _ : List<&2, M.Card>}`);
    out.push(`          {==}`);
  }
}
out.push("");

out.push(`def promote_keeps(+x: List<&2, M.Card>, +i: Nat, hw: {M.is_waiting(M.card_at(x, i)) == False{} : Bool}) -> {M.card_at(M.promote_first(x), i) == M.card_at(x, i) : M.Card}:
  match x i:
    case Nil{} _:
      {==}`);
for (const c of cards) {
  out.push(`    case ${c} <> t 0n:`);
  out.push(waitCards.has(c)
    ? `      absurd({M.card_at(M.promote_first(${c} <> t), 0n) == ${c} : M.Card}, true_is_not_false(hw))`
    : `      {==}`);
  out.push(`    case ${c} <> t 1n+p:`);
  out.push(waitCards.has(c) ? `      {==}` : `      promote_keeps(t, p, hw)`);
}
out.push("");

out.push(`def promote_ok(+s: List<&2, M.Card>) -> {M.implies(M.negate(M.live_any(M.sum(s))), M.ok(M.sum(M.promote_first(s)))) == True{} : Bool}:
  match s:
    case Nil{}:
      {==}
    case h <> t:
      match h:`);
for (const c of cards) {
  out.push(`        case ${c}:`);
  if (waitCards.has(c)) out.push(`          promote_wait(M.sum(t))`);
  else if (liveCards[c]) out.push(`          promote_live_${liveCards[c]}(M.sum(t), M.sum(M.promote_first(t)))`);
  else out.push(`          promote_ok(t)`);
}
out.push("");

out.push(`def extract(+s: List<&2, M.Card>, +i: Nat) -> {M.sum(s) == M.add(M.cls(M.card_at(s, i)), M.sum(M.clear_at(s, i))) : M.Sum}:
  match s i:
    case Nil{} _:
      {==}
    case h <> t 0n:
      {==}
    case h <> t 1n+p:
      %Equal.sym(M.Sum, M.sum(t), M.add(M.cls(M.card_at(t, p)), M.sum(M.clear_at(t, p))), extract(t, p)) : {M.add(M.cls(h), _) == M.add(M.cls(M.card_at(t, p)), M.add(M.cls(h), M.sum(M.clear_at(t, p)))) : M.Sum}
      add_comm(M.cls(h), M.cls(M.card_at(t, p)), M.sum(M.clear_at(t, p)))

def upd_sum(+o: M.Op, +b: Bool, +s: List<&2, M.Card>, +i: Nat) -> {M.sum(M.upd_at(o, b, s, i)) == M.add(M.cls(M.apply(o, M.card_at(s, i), b)), M.sum(M.clear_at(s, i))) : M.Sum}:
  match s i:
    case Nil{} _:
      %Equal.sym(M.Card, M.apply(o, M.Gone{}, b), M.Gone{}, apply_gone(o, b)) : {M.sum(Nil{}) == M.add(M.cls(_), M.sum(Nil{})) : M.Sum}
      {==}
    case h <> t 0n:
      {==}
    case h <> t 1n+p:
      %Equal.sym(M.Sum, M.sum(M.upd_at(o, b, t, p)), M.add(M.cls(M.apply(o, M.card_at(t, p), b)), M.sum(M.clear_at(t, p))), upd_sum(o, b, t, p)) : {M.add(M.cls(h), _) == M.add(M.cls(M.apply(o, M.card_at(t, p), b)), M.add(M.cls(h), M.sum(M.clear_at(t, p)))) : M.Sum}
      add_comm(M.cls(h), M.cls(M.apply(o, M.card_at(t, p), b)), M.sum(M.clear_at(t, p)))

def card_upd(+o: M.Op, +b: Bool, +s: List<&2, M.Card>, +i: Nat) -> {M.card_at(M.upd_at(o, b, s, i), i) == M.apply(o, M.card_at(s, i), b) : M.Card}:
  match s i:
    case Nil{} _:
      Equal.sym(M.Card, M.apply(o, M.Gone{}, b), M.Gone{}, apply_gone(o, b))
    case h <> t 0n:
      {==}
    case h <> t 1n+p:
      card_upd(o, b, t, p)

def demote_all_sum(+s: List<&2, M.Card>) -> {M.sum(M.demote_all(s)) == M.dem(M.sum(s)) : M.Sum}:
  match s:
    case Nil{}:
      {==}
    case h <> t:
      %Equal.sym(M.Sum, M.sum(M.demote_all(t)), M.dem(M.sum(t)), demote_all_sum(t)) : {M.add(M.cls(M.apply(M.ODemote{}, h, False{})), _) == M.dem(M.add(M.cls(h), M.sum(t))) : M.Sum}
      Equal.sym(M.Sum, M.dem(M.add(M.cls(h), M.sum(t))), M.add(M.cls(M.apply(M.ODemote{}, h, False{})), M.dem(M.sum(t))), dem_add(h, M.sum(t)))

def demote_except_sum(+o: M.Op, +b: Bool, +s: List<&2, M.Card>, +i: Nat) -> {M.sum(M.demote_except(M.upd_at(o, b, s, i), i)) == M.add(M.cls(M.apply(o, M.card_at(s, i), b)), M.dem(M.sum(M.clear_at(s, i)))) : M.Sum}:
  match s i:
    case Nil{} _:
      %Equal.sym(M.Card, M.apply(o, M.Gone{}, b), M.Gone{}, apply_gone(o, b)) : {M.sum(Nil{}) == M.add(M.cls(_), M.dem(M.sum(Nil{}))) : M.Sum}
      {==}
    case h <> t 0n:
      %Equal.sym(M.Sum, M.sum(M.demote_all(t)), M.dem(M.sum(t)), demote_all_sum(t)) : {M.add(M.cls(M.apply(o, h, b)), _) == M.add(M.cls(M.apply(o, h, b)), M.dem(M.sum(t))) : M.Sum}
      {==}
    case h <> t 1n+p:
      %Equal.sym(M.Sum, M.sum(M.demote_except(M.upd_at(o, b, t, p), p)), M.add(M.cls(M.apply(o, M.card_at(t, p), b)), M.dem(M.sum(M.clear_at(t, p)))), demote_except_sum(o, b, t, p)) : {M.add(M.cls(M.apply(M.ODemote{}, h, False{})), _) == M.add(M.cls(M.apply(o, M.card_at(t, p), b)), M.dem(M.add(M.cls(h), M.sum(M.clear_at(t, p))))) : M.Sum}
      %Equal.sym(M.Sum, M.dem(M.add(M.cls(h), M.sum(M.clear_at(t, p)))), M.add(M.cls(M.apply(M.ODemote{}, h, False{})), M.dem(M.sum(M.clear_at(t, p)))), dem_add(h, M.sum(M.clear_at(t, p)))) : {M.add(M.cls(M.apply(M.ODemote{}, h, False{})), M.add(M.cls(M.apply(o, M.card_at(t, p), b)), M.dem(M.sum(M.clear_at(t, p))))) == M.add(M.cls(M.apply(o, M.card_at(t, p), b)), _) : M.Sum}
      add_comm(M.cls(M.apply(M.ODemote{}, h, False{})), M.cls(M.apply(o, M.card_at(t, p), b)), M.dem(M.sum(M.clear_at(t, p))))

def append_sum(+s: List<&2, M.Card>, +c: M.Card) -> {M.sum(List.append(&2, M.Card, s, [c])) == M.add(M.cls(c), M.sum(s)) : M.Sum}:
  match s:
    case Nil{}:
      {==}
    case h <> t:
      %Equal.sym(M.Sum, M.sum(List.append(&2, M.Card, t, [c])), M.add(M.cls(c), M.sum(t)), append_sum(t, c)) : {M.add(M.cls(h), _) == M.add(M.cls(c), M.add(M.cls(h), M.sum(t))) : M.Sum}
      add_comm(M.cls(h), M.cls(c), M.sum(t))

def release_at_ok(b: Bool, +s: List<&2, M.Card>, e: {M.live_any(M.sum(s)) == b : Bool}) -> {M.implies(M.safe(M.sum(s)), M.ok(M.sum(M.release_at(b, s)))) == True{} : Bool}:
  match b:
    case True{}:
      implies_elim(M.live_any(M.sum(s)), M.implies(M.safe(M.sum(s)), M.ok(M.sum(s))), release_live(M.sum(s)), e)
    case False{}:
      implies_true(M.safe(M.sum(s)), M.ok(M.sum(M.promote_first(s))), implies_elim(M.negate(M.live_any(M.sum(s))), M.ok(M.sum(M.promote_first(s))), promote_ok(s), negate_false(M.live_any(M.sum(s)), e)))

def release_ok(+s: List<&2, M.Card>) -> {M.implies(M.safe(M.sum(s)), M.ok(M.sum(M.release(s)))) == True{} : Bool}:
  release_at_ok(M.live_any(M.sum(s)), s, {==})

def ok_split(+s: List<&2, M.Card>, +i: Nat, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.ok(M.add(M.cls(M.card_at(s, i)), M.sum(M.clear_at(s, i)))) == True{} : Bool}:
  %extract(s, i) : {M.ok(_) == True{} : Bool}
  h

def act_safe_list(+k: M.Touch, +s: List<&2, M.Card>, +i: Nat, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.safe(M.sum(M.upd_at(M.op_of(k), M.busy(s, i), s, i))) == True{} : Bool}:
  %Equal.sym(M.Sum, M.sum(M.upd_at(M.op_of(k), M.busy(s, i), s, i)), M.add(M.cls(M.apply(M.op_of(k), M.card_at(s, i), M.busy(s, i))), M.sum(M.clear_at(s, i))), upd_sum(M.op_of(k), M.busy(s, i), s, i)) : {M.safe(_) == True{} : Bool}
  implies_elim(M.ok(M.add(M.cls(M.card_at(s, i)), M.sum(M.clear_at(s, i)))), M.safe(M.add(M.cls(M.apply(M.op_of(k), M.card_at(s, i), M.live_any(M.sum(M.clear_at(s, i))))), M.sum(M.clear_at(s, i)))), act_safe(k, M.card_at(s, i), M.sum(M.clear_at(s, i))), ok_split(s, i, h))

def act_ok(+k: M.Touch, +s: List<&2, M.Card>, +i: Nat, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.ok(M.sum(M.act(k, s, i))) == True{} : Bool}:
  implies_elim(M.safe(M.sum(M.upd_at(M.op_of(k), M.busy(s, i), s, i))), M.ok(M.sum(M.release(M.upd_at(M.op_of(k), M.busy(s, i), s, i)))), release_ok(M.upd_at(M.op_of(k), M.busy(s, i), s, i)), act_safe_list(k, s, i, h))

def renew_ok(r: Bool, +s: List<&2, M.Card>, +i: Nat, e: {M.renewable(M.card_at(s, i)) == r : Bool}, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.ok(M.sum(M.renew_with(r, s, i))) == True{} : Bool}:
  match r:
    case False{}:
      h
    case True{}:
      %Equal.sym(M.Sum, M.sum(M.demote_except(M.upd_at(M.ORevive{}, False{}, s, i), i)), M.add(M.cls(M.apply(M.ORevive{}, M.card_at(s, i), False{})), M.dem(M.sum(M.clear_at(s, i)))), demote_except_sum(M.ORevive{}, False{}, s, i)) : {M.ok(_) == True{} : Bool}
      implies_elim(M.ok(M.add(M.cls(M.card_at(s, i)), M.sum(M.clear_at(s, i)))), M.ok(M.add(M.cls(M.apply(M.ORevive{}, M.card_at(s, i), False{})), M.dem(M.sum(M.clear_at(s, i))))), implies_elim(M.renewable(M.card_at(s, i)), M.implies(M.ok(M.add(M.cls(M.card_at(s, i)), M.sum(M.clear_at(s, i)))), M.ok(M.add(M.cls(M.apply(M.ORevive{}, M.card_at(s, i), False{})), M.dem(M.sum(M.clear_at(s, i)))))), renew_ok_finite(M.card_at(s, i), M.sum(M.clear_at(s, i))), e), ok_split(s, i, h))

def continue_ok_list(r: Bool, +s: List<&2, M.Card>, +i: Nat, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.ok(M.sum(M.continue_with(r, s, i))) == True{} : Bool}:
  match r:
    case False{}:
      h
    case True{}:
      %Equal.sym(M.Sum, M.sum(List.append(&2, M.Card, M.demote_all(M.upd_at(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i)), [M.SentActive{}])), M.add(M.cls(M.SentActive{}), M.sum(M.demote_all(M.upd_at(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i)))), append_sum(M.demote_all(M.upd_at(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i)), M.SentActive{})) : {M.ok(_) == True{} : Bool}
      %Equal.sym(M.Sum, M.sum(M.demote_all(M.upd_at(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i))), M.dem(M.sum(M.upd_at(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i))), demote_all_sum(M.upd_at(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i))) : {M.ok(M.add(M.cls(M.SentActive{}), _)) == True{} : Bool}
      %Equal.sym(M.Sum, M.sum(M.upd_at(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i)), M.add(M.cls(M.apply(M.ODrop{}, M.card_at(M.act(M.TClose{}, s, i), i), False{})), M.sum(M.clear_at(M.act(M.TClose{}, s, i), i))), upd_sum(M.ODrop{}, False{}, M.act(M.TClose{}, s, i), i)) : {M.ok(M.add(M.cls(M.SentActive{}), M.dem(_))) == True{} : Bool}
      implies_elim(M.ok(M.add(M.cls(M.card_at(M.act(M.TClose{}, s, i), i)), M.sum(M.clear_at(M.act(M.TClose{}, s, i), i)))), M.ok(M.add(M.CSent{}, M.dem(M.sum(M.clear_at(M.act(M.TClose{}, s, i), i))))), continue_ok(M.card_at(M.act(M.TClose{}, s, i), i), M.sum(M.clear_at(M.act(M.TClose{}, s, i), i))), ok_split(M.act(M.TClose{}, s, i), i, act_ok(M.TClose{}, s, i, h)))

def admit_ok(+s: List<&2, M.Card>, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.ok(M.sum(M.admit(s))) == True{} : Bool}:
  %Equal.sym(M.Sum, M.sum(List.append(&2, M.Card, s, [M.admitted(M.sum(s))])), M.add(M.cls(M.admitted(M.sum(s))), M.sum(s)), append_sum(s, M.admitted(M.sum(s)))) : {M.ok(_) == True{} : Bool}
  implies_elim(M.ok(M.sum(s)), M.ok(M.add(M.cls(M.admitted(M.sum(s))), M.sum(s))), admit_ok_finite(M.sum(s)), h)

def step_ok(e: M.CardEvent, +s: List<&2, M.Card>, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.ok(M.sum(M.step(e, s))) == True{} : Bool}:
  match e:
    case M.Admit{}:
      admit_ok(s, h)
    case M.Act{+k, +i}:
      act_ok(k, s, i, h)
    case M.Sweep{}:
      implies_elim(M.safe(M.sum(s)), M.ok(M.sum(M.release(s))), release_ok(s), implies_elim(M.ok(M.sum(s)), M.safe(M.sum(s)), ok_safe(M.sum(s)), h))
    case M.Renew{+i}:
      renew_ok(M.renewable(M.card_at(s, i)), s, i, {==}, h)
    case M.Continue{+i}:
      continue_ok_list(M.sent_active(M.card_at(s, i)), s, i, h)

def run_ok(+es: List<&2, M.CardEvent>, +s: List<&2, M.Card>, h: {M.ok(M.sum(s)) == True{} : Bool}) -> {M.ok(M.sum(M.run(es, s))) == True{} : Bool}:
  match es:
    case Nil{}:
      h
    case e <> rest:
      run_ok(rest, M.step(e, s), step_ok(e, s, h))

def L.reachable_ok(es):
  run_ok(es, Nil{}, {==})

def L.one_live_card(es):
  implies_elim(M.ok(M.sum(M.run(es, Nil{}))), M.view(M.sum(M.run(es, Nil{}))), ok_view(M.sum(M.run(es, Nil{}))), L.reachable_ok(es))

def L.release_sends_oldest_active(p, t, hw, hl):
  %Equal.sym(Bool, M.live_any(M.sum(List.append(&2, M.Card, p, M.QueuedActive{} <> t))), False{}, hl) : {M.release_at(_, List.append(&2, M.Card, p, M.QueuedActive{} <> t)) == List.append(&2, M.Card, p, M.PendingActive{} <> t) : List<&2, M.Card>}
  %promote_prefix(p, M.QueuedActive{} <> t, hw) : {M.promote_first(List.append(&2, M.Card, p, M.QueuedActive{} <> t)) == _ : List<&2, M.Card>}
  {==}

def L.release_sends_oldest_expired(p, t, hw, hl):
  %Equal.sym(Bool, M.live_any(M.sum(List.append(&2, M.Card, p, M.QueuedExpired{} <> t))), False{}, hl) : {M.release_at(_, List.append(&2, M.Card, p, M.QueuedExpired{} <> t)) == List.append(&2, M.Card, p, M.PendingActive{} <> t) : List<&2, M.Card>}
  %promote_prefix(p, M.QueuedExpired{} <> t, hw) : {M.promote_first(List.append(&2, M.Card, p, M.QueuedExpired{} <> t)) == _ : List<&2, M.Card>}
  {==}

def release_keeps_at(b: Bool, +x: List<&2, M.Card>, +i: Nat, hw: {M.is_waiting(M.card_at(x, i)) == False{} : Bool}) -> {M.card_at(M.release_at(b, x), i) == M.card_at(x, i) : M.Card}:
  match b:
    case True{}:
      {==}
    case False{}:
      promote_keeps(x, i, hw)

def closed_card_not_waiting(+s: List<&2, M.Card>, +i: Nat, h: {M.request_active(M.card_at(s, i)) == True{} : Bool}) -> {M.is_waiting(M.card_at(M.upd_at(M.OClose{}, M.busy(s, i), s, i), i)) == False{} : Bool}:
  %Equal.sym(M.Card, M.card_at(M.upd_at(M.OClose{}, M.busy(s, i), s, i), i), M.apply(M.OClose{}, M.card_at(s, i), M.busy(s, i)), card_upd(M.OClose{}, M.busy(s, i), s, i)) : {M.is_waiting(_) == False{} : Bool}
  close_not_waiting(M.card_at(s, i), M.busy(s, i), h)

def L.closed_request_card_not_live(s, i, h):
  %Equal.sym(M.Card, M.card_at(M.release_at(M.live_any(M.sum(M.upd_at(M.OClose{}, M.busy(s, i), s, i))), M.upd_at(M.OClose{}, M.busy(s, i), s, i)), i), M.card_at(M.upd_at(M.OClose{}, M.busy(s, i), s, i), i), release_keeps_at(M.live_any(M.sum(M.upd_at(M.OClose{}, M.busy(s, i), s, i))), M.upd_at(M.OClose{}, M.busy(s, i), s, i), i, closed_card_not_waiting(s, i, h))) : {M.is_live(_) == False{} : Bool}
  %Equal.sym(M.Card, M.card_at(M.upd_at(M.OClose{}, M.busy(s, i), s, i), i), M.apply(M.OClose{}, M.card_at(s, i), M.busy(s, i)), card_upd(M.OClose{}, M.busy(s, i), s, i)) : {M.is_live(_) == False{} : Bool}
  close_not_live(M.card_at(s, i), M.busy(s, i))
`);

for (const name of [
  "renew_beside_live_card_keeps_one_live_card",
  "renew_after_request_expiry_keeps_one_live_card",
  "continue_in_place_keeps_one_live_card",
  "late_bind_yields_to_revived_card",
]) {
  out.push(`def L.${name}():\n  {==}\n`);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
