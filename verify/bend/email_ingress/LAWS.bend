import Base
import ./MODEL.bend as M

law and_left:
  for a: Bool
  for b: Bool
  {Bool.and(a, b) == True{} : Bool} -> {a == True{} : Bool}

law and_right:
  for a: Bool
  for b: Bool
  {Bool.and(a, b) == True{} : Bool} -> {b == True{} : Bool}

law implies_elim:
  for a: Bool
  for b: Bool
  {M.implies(a, b) == True{} : Bool} -> {a == True{} : Bool} -> {b == True{} : Bool}

law all_events_sound:
  for +w: M.World
  {M.all_events_sound(w) == True{} : Bool}

law retry_ingests:
  for +w: M.World
  {M.law_retry_ingests(w) == True{} : Bool}

law retry_keeps_single:
  for +w: M.World
  {M.law_retry_keeps_single(w) == True{} : Bool}

law fresh_world_ok:
  {M.single_live(M.fresh_world()) == True{} : Bool}
