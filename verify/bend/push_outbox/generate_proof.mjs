import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const obs = ["M.ObNew{}", "M.ObLeased{}", "M.ObSent{}", "M.ObAband{}"];
const dvs = ["M.DvNone{}", "M.DvPend{}", "M.DvSent{}", "M.DvDead{}", "M.DvFail{}"];
const subs = ["M.SubLive{}", "M.SubOff{}"];
const events = ["Claim{}", "InsertRow{}", "SendOk{}", "SendDead{}", "SendFail{}", "SendExhaust{}", "Finalize{}", "Crash{}", "Expire{}", "Unsub{}", "Sweep{}"];
const sound = ["sent_absorbing", "dead_absorbing", "fail_absorbing", "off_never_sends", "off_never_pends", "inv_preserved"];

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

const eventTerms = events.map((e) => `M.event_sound(w, M.${e})`);

function bruteEvents(depth, law) {
  emit(depth, "match e:");
  for (const e of events) {
    emit(depth + 1, `case M.${e}:`);
    const terms = sound.map((n) => `M.law_${n}(w, M.${e})`);
    const inner = { name: null };
    const idx = sound.indexOf(law);
    emit(depth + 2, pick(terms, idx, pick(eventTerms, events.indexOf(e), "{==}")));
  }
}

function bruteWorlds(depth, law) {
  emit(depth, "match w:");
  emit(depth + 1, "case M.World{ob, dv, sub}:");
  emit(depth + 2, "match ob:");
  for (const ob of obs) {
    emit(depth + 3, `case ${ob}:`);
    emit(depth + 4, "match dv:");
    for (const dv of dvs) {
      emit(depth + 5, `case ${dv}:`);
      emit(depth + 6, "match sub:");
      for (const sub of subs) {
        emit(depth + 7, `case ${sub}:`);
        if (law === "__all__") {
          emit(depth + 8, "{==}");
        } else {
          bruteEvents(depth + 8, law);
        }
      }
    }
  }
}

out.push("def L.all_events_sound(w):");
bruteWorlds(1, "__all__");
out.push("");

for (const name of sound) {
  out.push(`def L.${name}(w, e):`);
  bruteWorlds(1, name);
  out.push("");
}

out.push("def L.repair_retires(w):");
bruteWorlds(1, "__all__");
out.push("");

out.push(`def L.fresh_world_ok():
  {==}
`);

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
