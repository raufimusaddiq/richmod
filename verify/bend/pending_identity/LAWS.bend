import Base
import ./MODEL.bend as M

law invite_consumed_exactly_when_eligible:
  for +i: M.Invite
  {Bool.and(M.inv_linked(M.inv_step(M.InvConsume{}, i)), Bool.not(M.inv_linked(i))) == M.inv_eligible(i) : Bool}

law invite_consumed_at_most_once:
  for +i: M.Invite
  {M.inv_linked(M.inv_step(M.InvConsume{}, M.inv_step(M.InvConsume{}, i))) == M.inv_linked(M.inv_step(M.InvConsume{}, i)) : Bool}

law expired_invite_never_consumed:
  for +i: M.Invite
  {Bool.and(M.inv_expired(i), Bool.and(Bool.not(M.inv_is_consumed(i)), M.inv_is_consumed(M.inv_step(M.InvConsume{}, i)))) == False{} : Bool}

law deactivated_invite_never_consumed:
  for +i: M.Invite
  {Bool.and(Bool.not(M.inv_member(i)), Bool.and(Bool.not(M.inv_is_consumed(i)), M.inv_is_consumed(M.inv_step(M.InvConsume{}, i)))) == False{} : Bool}

law invite_expiry_monotonic:
  for +i: M.Invite
  for +e: M.InvEv
  {Bool.and(M.inv_expired(i), Bool.not(M.inv_expired(M.inv_step(e, i)))) == False{} : Bool}

law consumed_invite_status_absorbing:
  for +i: M.Invite
  for +e: M.InvEv
  {Bool.and(M.inv_is_consumed(i), Bool.not(M.inv_same_status(M.inv_step(e, i), i))) == False{} : Bool}

law revoked_invite_status_absorbing:
  for +i: M.Invite
  for +e: M.InvEv
  {Bool.and(M.inv_is_revoked(i), Bool.not(M.inv_same_status(M.inv_step(e, i), i))) == False{} : Bool}

law expired_invite_status_absorbing:
  for +i: M.Invite
  for +e: M.InvEv
  {Bool.and(M.inv_is_expired_status(i), Bool.not(M.inv_same_status(M.inv_step(e, i), i))) == False{} : Bool}

law invite_expiry_never_leaves_pending:
  for +i: M.Invite
  {Bool.or(Bool.not(M.inv_is_pending(M.inv_step(M.InvExpire{}, i))), M.inv_expired(M.inv_step(M.InvExpire{}, i))) == True{} : Bool}

law deactivation_revokes_pending_invite:
  for +i: M.Invite
  {Bool.or(Bool.not(M.inv_is_pending(i)), M.inv_is_revoked(M.inv_step(M.InvDeactivate{}, i))) == True{} : Bool}

law reactivation_never_revives_invite:
  for +i: M.Invite
  {M.inv_same_status(M.inv_step(M.InvReactivate{}, i), i) == True{} : Bool}

law confirm_never_applies_when_ineligible:
  for +a: M.Action
  {Bool.and(M.act_changed(a), Bool.not(M.act_eligible(a))) == False{} : Bool}

law confirm_sets_proposed_when_eligible:
  for +a: M.Action
  {Bool.and(M.act_eligible(a), Bool.not(M.amt_same(M.act_cur(M.act_confirm(a)), M.act_want(a)))) == False{} : Bool}

law confirm_at_most_once:
  for +a: M.Action
  {M.act_same(M.act_confirm(M.act_confirm(a)), M.act_confirm(a)) == True{} : Bool}

law cancel_after_confirm_noop:
  for +a: M.Action
  {M.act_same(M.act_cancel(M.act_confirm(a)), M.act_confirm(a)) == True{} : Bool}

law expired_action_never_applies:
  for +a: M.Action
  {Bool.and(M.act_expired(a), M.act_changed(a)) == False{} : Bool}

law voided_target_cancels_not_applies:
  for +a: M.Action
  {M.act_void_confirm_ok(a) == True{} : Bool}

law review_target_cancels_not_applies:
  for +a: M.Action
  {M.act_review_confirm_ok(a) == True{} : Bool}

law stale_target_status_never_applies:
  for +a: M.Action
  {Bool.and(Bool.not(M.act_tx_confirmed(a)), M.act_changed(a)) == False{} : Bool}

law action_status_absorbing:
  for +a: M.Action
  for +e: M.ActEv
  {Bool.and(Bool.not(M.act_pending(a)), Bool.not(M.act_same_status(M.act_step(e, a), a))) == False{} : Bool}

law action_expiry_settles:
  for +a: M.Action
  {M.act_settled(M.act_step(M.ActExpire{}, a)) == True{} : Bool}

law card_failed_finalization_returns_pending:
  for +c: M.Card
  {Bool.and(M.card_claimable(c), Bool.not(M.card_pending(M.card_fail(M.card_claim(c))))) == False{} : Bool}

law card_no_choice_claimed_forever:
  for +c: M.Card
  {M.card_claimed(M.card_fail(c)) == False{} : Bool}

law card_claim_twice_resolves_once:
  for +c: M.Card
  {M.card_same(M.card_claim(M.card_claim(c)), M.card_claim(c)) == True{} : Bool}

law card_expired_choice_never_claimed:
  for +c: M.Card
  {M.card_expired_claim_noop(c) == True{} : Bool}

law card_apply_only_from_claimed:
  for +c: M.Card
  {Bool.and(Bool.not(M.card_applied(c)), Bool.and(M.card_applied(M.card_step(M.CardApply{}, c)), Bool.not(M.card_claimed(c)))) == False{} : Bool}

law card_applied_monotonic:
  for +c: M.Card
  for +e: M.CardEv
  {Bool.and(M.card_applied(c), Bool.not(M.card_applied(M.card_step(e, c)))) == False{} : Bool}

law card_handback_preserves_applied:
  for +c: M.Card
  {Bool.and(M.card_applied(M.card_claim(c)), Bool.not(M.card_applied(M.card_fail(M.card_claim(c))))) == False{} : Bool}

law card_claimed_choice_never_lost:
  for +c: M.Card
  {Bool.and(M.card_claimed(c), Bool.or(Bool.not(Bool.or(M.card_pending(M.card_apply(c)), M.card_applied(M.card_apply(c)))), Bool.or(Bool.not(Bool.or(M.card_pending(M.card_fail(c)), M.card_applied(M.card_fail(c)))), Bool.not(Bool.or(M.card_pending(M.card_crash(c)), M.card_applied(M.card_crash(c))))))) == False{} : Bool}

law card_crash_preserves_applied:
  for +c: M.Card
  {Bool.and(M.card_applied(c), Bool.not(M.card_applied(M.card_crash(c)))) == False{} : Bool}
