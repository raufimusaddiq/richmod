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
  {M.all_ok(w) == True{} : Bool}

law event_checked:
  for +w: M.World
  for +e: M.GoEvent
  {M.event_ok(w, e) == True{} : Bool}

law db_event_checked:
  for +w: M.World
  for +e: M.DbEvent
  {M.db_event_ok(w, e) == True{} : Bool}

law step_preserves_invariant:
  for +w: M.World
  for +e: M.GoEvent
  {M.inv(w) == True{} : Bool} -> {M.inv(M.step(w, e)) == True{} : Bool}

law run_preserves_invariant:
  for +es: List<&2, M.GoEvent>
  for +w: M.World
  {M.inv(w) == True{} : Bool} -> {M.inv(M.run(es, w)) == True{} : Bool}

law db_step_preserves_invariant:
  for +w: M.World
  for +e: M.DbEvent
  {M.inv(w) == True{} : Bool} -> {M.inv(M.db_step(w, e)) == True{} : Bool}

law db_run_preserves_invariant:
  for +es: List<&2, M.DbEvent>
  for +w: M.World
  {M.inv(w) == True{} : Bool} -> {M.inv(M.db_run(es, w)) == True{} : Bool}

law fresh_world_ok:
  {M.inv(M.fresh_world()) == True{} : Bool}

law reachable_invariant:
  for +es: List<&2, M.GoEvent>
  {M.inv(M.run(es, M.fresh_world())) == True{} : Bool}

law db_reachable_invariant:
  for +es: List<&2, M.DbEvent>
  {M.inv(M.db_run(es, M.fresh_world())) == True{} : Bool}

law merged_event_keeps_live_transaction:
  for +es: List<&2, M.GoEvent>
  {M.chains_live_all(M.run(es, M.fresh_world())) == True{} : Bool}

law salary_event_follows_transaction:
  for +es: List<&2, M.GoEvent>
  {M.salary_all(M.run(es, M.fresh_world())) == True{} : Bool}

law active_merge_source_is_voided_and_acyclic:
  for +es: List<&2, M.GoEvent>
  {M.structure_ok(M.run(es, M.fresh_world())) == True{} : Bool}

law only_merge_reversal_revives:
  for +es: List<&2, M.GoEvent>
  for +e: M.GoEvent
  {M.no_revive(M.run(es, M.fresh_world()), e) == True{} : Bool}

law go_writes_pass_trigger:
  for +es: List<&2, M.GoEvent>
  for +e: M.GoEvent
  {M.go_legal(M.run(es, M.fresh_world()), e) == True{} : Bool}

law literal_target_never_voided_is_false_for_chains:
  {M.targets_never_voided(M.run([M.Merge{M.SlotA{}, M.Next{}}, M.Merge{M.SlotB{}, M.Next{}}], M.fresh_world())) == False{} : Bool}

law go_reaches_needs_review_to_confirmed:
  {M.status_at(M.run([M.Confirm{M.SlotA{}}], M.fresh_world()), M.SlotA{}) == M.CF{} : M.St}

law go_reaches_needs_review_to_voided:
  {M.status_at(M.run([M.ReviewVoid{M.SlotA{}}], M.fresh_world()), M.SlotA{}) == M.VD{} : M.St}

law go_reaches_confirmed_to_voided:
  {M.status_at(M.run([M.Confirm{M.SlotA{}}, M.WebVoid{M.SlotA{}}], M.fresh_world()), M.SlotA{}) == M.VD{} : M.St}

law go_reaches_confirmed_to_needs_review:
  {M.status_at(M.run([M.Confirm{M.SlotA{}}, M.Reopen{M.SlotA{}}], M.fresh_world()), M.SlotA{}) == M.NR{} : M.St}

law go_reaches_voided_to_needs_review:
  {M.status_at(M.run([M.Merge{M.SlotA{}, M.Next{}}, M.Unmerge{M.SlotA{}}], M.fresh_world()), M.SlotA{}) == M.NR{} : M.St}

law db_refuses_merge_cycle:
  {M.merge_insert_allowed(M.World{M.Tx{M.NR{}, M.ToNext{}, M.NoSalary{}}, M.fresh_tx(), M.fresh_tx()}, M.SlotB{}, M.Prev{}) == False{} : Bool}

law db_refuses_merge_into_voided_target:
  {M.linked_at(M.db_run([M.RawSet{M.SlotB{}, M.VD{}}, M.RawMerge{M.SlotA{}, M.Next{}}], M.fresh_world()), M.SlotA{}) == False{} : Bool}

law db_refuses_reopen_with_confirmed_salary:
  {M.status_at(M.db_run([M.RawSet{M.SlotA{}, M.CF{}}, M.RawSalary{M.SlotA{}}, M.RawSet{M.SlotA{}, M.NR{}}], M.fresh_world()), M.SlotA{}) == M.CF{} : M.St}

law db_refuses_revive_without_reversal:
  {M.status_at(M.db_run([M.RawSet{M.SlotA{}, M.VD{}}, M.RawSet{M.SlotA{}, M.NR{}}], M.fresh_world()), M.SlotA{}) == M.VD{} : M.St}

law db_refuses_salary_on_unconfirmed_transaction:
  {M.tx_sl(M.get(M.db_run([M.RawSalary{M.SlotA{}}], M.fresh_world()), M.SlotA{})) == M.NoSalary{} : M.Sal}

law db_revives_on_merge_reversal:
  {M.status_at(M.db_run([M.RawMerge{M.SlotA{}, M.Next{}}, M.RawUnmerge{M.SlotA{}}], M.fresh_world()), M.SlotA{}) == M.NR{} : M.St}

law db_refuses_reversal_without_revival:
  {M.linked_at(M.db_run([M.RawMerge{M.SlotA{}, M.Next{}}, M.RawMerge{M.SlotB{}, M.Next{}}, M.RawReverse{M.SlotB{}}], M.fresh_world()), M.SlotB{}) == True{} : Bool}

law db_refuses_salary_source_merge:
  {M.linked_at(M.db_run([M.RawSet{M.SlotA{}, M.CF{}}, M.RawSalary{M.SlotA{}}, M.RawMerge{M.SlotA{}, M.Next{}}], M.fresh_world()), M.SlotA{}) == False{} : Bool}
