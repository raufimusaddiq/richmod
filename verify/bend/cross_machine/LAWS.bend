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

law voided_transaction_is_closed:
  for +es: List<&2, M.GoEvent>
  {M.law_void_closed(M.run(es, M.fresh_world())) == True{} : Bool}

law needs_review_has_a_path:
  for +es: List<&2, M.GoEvent>
  {M.law_needs_review_path(M.run(es, M.fresh_world())) == True{} : Bool}

law confirmed_transaction_is_clean:
  for +es: List<&2, M.GoEvent>
  {M.law_confirmed_clean(M.run(es, M.fresh_world())) == True{} : Bool}

law source_and_transaction_agree:
  for +es: List<&2, M.GoEvent>
  {M.law_source_agree(M.run(es, M.fresh_world())) == True{} : Bool}

law merge_source_is_closed:
  for +es: List<&2, M.GoEvent>
  {M.law_merge_source_closed(M.run(es, M.fresh_world())) == True{} : Bool}

law salary_follows_transaction:
  for +es: List<&2, M.GoEvent>
  {M.law_salary_follows(M.run(es, M.fresh_world())) == True{} : Bool}

law card_chain_holds:
  for +es: List<&2, M.GoEvent>
  {M.law_card_chain(M.run(es, M.fresh_world())) == True{} : Bool}

law item_request_conversation_agree:
  for +es: List<&2, M.GoEvent>
  {M.law_item_request(M.run(es, M.fresh_world())) == True{} : Bool}
