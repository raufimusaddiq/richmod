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
  {M.event_ok(w, e) == True{} : Bool}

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

law live_conversation_has_live_request:
  for +es: List<&2, M.GoEvent>
  {M.conv_ok(M.run(es, M.fresh_world())) == True{} : Bool}

law item_and_request_agree:
  for +es: List<&2, M.GoEvent>
  {M.agree(M.run(es, M.fresh_world())) == True{} : Bool}

law live_item_has_decision:
  for +es: List<&2, M.GoEvent>
  {M.decision_ok(M.run(es, M.fresh_world())) == True{} : Bool}

law expired_request_has_live_item:
  for +es: List<&2, M.GoEvent>
  {M.expired_item_live(M.run(es, M.fresh_world())) == True{} : Bool}

law no_dead_item_status:
  for +es: List<&2, M.GoEvent>
  {M.dead_free(M.run(es, M.fresh_world())) == True{} : Bool}

law transaction_is_confirmed_or_voided:
  for +es: List<&2, M.GoEvent>
  {M.tx_state_ok(M.run(es, M.fresh_world())) == True{} : Bool}

law only_reopen_revives_an_item:
  for +es: List<&2, M.GoEvent>
  for +e: M.GoEvent
  {M.no_item_revival(M.run(es, M.fresh_world()), e) == True{} : Bool}

law merchant_question_is_asked_after_resolution:
  {M.reaches_merchant_exception(M.run([M.AskMerchant{}], M.fresh_world())) == True{} : Bool}

law merchant_question_never_outlives_its_transaction:
  for +es: List<&2, M.GoEvent>
  {M.orphan_free(M.run(es, M.fresh_world())) == True{} : Bool}

law void_after_merchant_question_resolves_it:
  {M.void_after_merchant_question_resolves_it(M.run([M.AskMerchant{}, M.VoidTransaction{}], M.fresh_world())) == True{} : Bool}

law answer_after_void_stays_resolved:
  {M.answer_after_void_stays_resolved(M.run([M.AskMerchant{}, M.VoidTransaction{}, M.AnswerMerchant{}], M.fresh_world())) == True{} : Bool}

law revival_never_touches_closed:
  for +w: M.World
  {M.revival_keeps_closed(w) == True{} : Bool}

law revival_extends_live_request:
  for +w: M.World
  {M.revival_extends_live(w) == True{} : Bool}

law db_revive_keeps_invariant:
  for +w: M.World
  {M.db_event_ok(w) == True{} : Bool}
