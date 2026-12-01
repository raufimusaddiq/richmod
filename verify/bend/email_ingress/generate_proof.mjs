import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const ads = ["M.AdNone{}", "M.AdProv{}", "M.AdAct{}", "M.AdDis{}"];
const mbs = ["M.MbNone{}", "M.MbRecv{}", "M.MbIngest{}"];
const evs = ["M.EvZero{}", "M.EvOne{}", "M.EvTwo{}"];
const laws = ["all_events_sound", "retry_ingests", "retry_keeps_single"];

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

function bruteWorld(name) {
  out.push(`def L.${name}(w):`);
  emit(1, "match w:");
  emit(2, "case M.World{a, b, mb, ev}:");
  emit(3, "match a:");
  for (const a of ads) {
    emit(4, `case ${a}:`);
    emit(5, "match b:");
    for (const b of ads) {
      emit(6, `case ${b}:`);
      emit(7, "match mb:");
      for (const mb of mbs) {
        emit(8, `case ${mb}:`);
        emit(9, "match ev:");
        for (const ev of evs) {
          emit(10, `case ${ev}:`);
          emit(11, "{==}");
        }
      }
    }
  }
  out.push("");
}

for (const name of laws) {
  bruteWorld(name);
}

out.push(`def L.fresh_world_ok():
  {==}
`);

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
