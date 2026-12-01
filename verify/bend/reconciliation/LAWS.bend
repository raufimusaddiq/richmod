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

law all_states_checked:
  for +w: M.World
  {M.all_events_ok(w) == True{} : Bool}

law event_checked:
  for +w: M.World
  for +e: M.GoEvent
  {M.law_ok(w, e) == True{} : Bool}

law fresh_world_ok:
  {M.inv(M.fresh_world()) == True{} : Bool}

law step_preserves_invariant:
  for +w: M.World
  for +e: M.GoEvent
  {M.inv(w) == True{} : Bool} -> {M.inv(M.step(w, e)) == True{} : Bool}

law run_preserves_invariant:
  for +es: List<&2, M.GoEvent>
  for +w: M.World
  {M.inv(w) == True{} : Bool} -> {M.inv(M.run(es, w)) == True{} : Bool}

law reachable_invariant:
  for +es: List<&2, M.GoEvent>
  {M.inv(M.run(es, M.fresh_world())) == True{} : Bool}

law none_stays_flat:
  for +es: List<&2, M.GoEvent>
  {M.law_none_flat(M.run(es, M.fresh_world())) == True{} : Bool}

law evidence_tracks_status:
  for +es: List<&2, M.GoEvent>
  {M.law_evidence_tracks(M.run(es, M.fresh_world())) == True{} : Bool}

law accepted_has_transaction:
  for +es: List<&2, M.GoEvent>
  {M.law_accepted_has_transaction(M.run(es, M.fresh_world())) == True{} : Bool}

law merged_shape:
  for +es: List<&2, M.GoEvent>
  {M.law_merged_shape(M.run(es, M.fresh_world())) == True{} : Bool}

law merge_one_live:
  for +es: List<&2, M.GoEvent>
  {M.law_merge_one_live(M.run(es, M.fresh_world())) == True{} : Bool}

law matching_verdicts:
  for +w: M.World
  {M.all_verdicts_ok(w) == True{} : Bool}

law process_idempotent:
  for +w: M.World
  {M.all_idempotent_ok(w) == True{} : Bool}

law mirror_symmetry:
  for +w: M.World
  {M.law_mirror(w) == True{} : Bool}

law merge_target_actions_keep_source:
  for +w: M.World
  {M.law_target_actions_keep_source(w) == True{} : Bool}

law unmerge_after_confirm_reopens_source:
  for +w: M.World
  {M.law_unmerge_reopens_source(w) == True{} : Bool}
