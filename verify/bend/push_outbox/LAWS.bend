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

law sent_absorbing:
  for +w: M.World
  for +e: M.GoEvent
  {M.law_sent_absorbing(w, e) == True{} : Bool}

law dead_absorbing:
  for +w: M.World
  for +e: M.GoEvent
  {M.law_dead_absorbing(w, e) == True{} : Bool}

law fail_absorbing:
  for +w: M.World
  for +e: M.GoEvent
  {M.law_fail_absorbing(w, e) == True{} : Bool}

law off_never_sends:
  for +w: M.World
  for +e: M.GoEvent
  {M.law_off_never_sends(w, e) == True{} : Bool}

law off_never_pends:
  for +w: M.World
  for +e: M.GoEvent
  {M.law_off_never_pends(w, e) == True{} : Bool}

law all_events_sound:
  for +w: M.World
  {M.all_events_sound(w) == True{} : Bool}

law inv_preserved:
  for +w: M.World
  for +e: M.GoEvent
  {M.law_inv_preserved(w, e) == True{} : Bool}

law repair_retires:
  for +w: M.World
  {M.law_repair_retires(w) == True{} : Bool}

law fresh_world_ok:
  {M.inv(M.fresh_world()) == True{} : Bool}
