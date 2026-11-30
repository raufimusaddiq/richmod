import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const bools = ["False{}", "True{}"];
const invStates = ["M.InvPending{}", "M.InvConsumed{}", "M.InvRevoked{}", "M.InvExpired{}"];
const invEvents = ["M.InvConsume{}", "M.InvRevoke{}", "M.InvExpire{}", "M.InvDeactivate{}", "M.InvReactivate{}"];
const actStates = ["M.ActPending{}", "M.ActConfirmed{}", "M.ActCancelled{}", "M.ActExpired{}"];
const txStates = ["M.TxConfirmed{}", "M.TxVoided{}", "M.TxReview{}"];
const amts = ["M.AmtOne{}", "M.AmtTwo{}"];
const actEvents = ["M.ActConfirm{}", "M.ActCancel{}", "M.ActExpire{}", "M.ActVoid{}"];
const cardStates = ["M.CardPending{}", "M.CardClaimed{}", "M.CardResolved{}"];
const cardEvents = ["M.CardClaim{}", "M.CardFail{}", "M.CardCrash{}", "M.CardApply{}", "M.CardExpire{}"];

function invBranches(depth) {
  emit(depth, "match i:");
  emit(depth + 1, "case M.Invite{st, expired, member}:");
  emit(depth + 2, "match st:");
  for (const st of invStates) {
    emit(depth + 3, `case ${st}:`);
    emit(depth + 4, "match expired:");
    for (const expired of bools) {
      emit(depth + 5, `case ${expired}:`);
      emit(depth + 6, "match member:");
      for (const member of bools) {
        emit(depth + 7, `case ${member}:`);
        emit(depth + 8, "{==}");
      }
    }
  }
}

function actBranches(depth) {
  emit(depth, "match a:");
  emit(depth + 1, "case M.Action{st, expired, tx, cur, want}:");
  emit(depth + 2, "match st:");
  for (const st of actStates) {
    emit(depth + 3, `case ${st}:`);
    emit(depth + 4, "match expired:");
    for (const expired of bools) {
      emit(depth + 5, `case ${expired}:`);
      emit(depth + 6, "match tx:");
      for (const tx of txStates) {
        emit(depth + 7, `case ${tx}:`);
        emit(depth + 8, "match cur:");
        for (const cur of amts) {
          emit(depth + 9, `case ${cur}:`);
          emit(depth + 10, "match want:");
          for (const want of amts) {
            emit(depth + 11, `case ${want}:`);
            emit(depth + 12, "{==}");
          }
        }
      }
    }
  }
}

function cardBranches(depth) {
  emit(depth, "match c:");
  emit(depth + 1, "case M.Card{st, expired, applied}:");
  emit(depth + 2, "match st:");
  for (const st of cardStates) {
    emit(depth + 3, `case ${st}:`);
    emit(depth + 4, "match expired:");
    for (const expired of bools) {
      emit(depth + 5, `case ${expired}:`);
      emit(depth + 6, "match applied:");
      for (const applied of bools) {
        emit(depth + 7, `case ${applied}:`);
        emit(depth + 8, "{==}");
      }
    }
  }
}

function law(name, params, branches, events) {
  out.push(`def L.${name}(${params.join(", ")}):`);
  branches(1);
  if (events) {
    out.push("");
  }
  out.push("");
}

out.push(`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L
`);

law("invite_consumed_exactly_when_eligible", ["i"], invBranches);
law("invite_consumed_at_most_once", ["i"], invBranches);
law("expired_invite_never_consumed", ["i"], invBranches);
law("deactivated_invite_never_consumed", ["i"], invBranches);
law("reactivation_never_revives_invite", ["i"], invBranches);

function invEventLaw(name) {
  out.push(`def L.${name}(i, e):`);
  emit(1, "match i:");
  emit(2, "case M.Invite{st, expired, member}:");
  emit(3, "match st:");
  for (const st of invStates) {
    emit(4, `case ${st}:`);
    emit(5, "match expired:");
    for (const expired of bools) {
      emit(6, `case ${expired}:`);
      emit(7, "match member:");
      for (const member of bools) {
        emit(8, `case ${member}:`);
        emit(9, "match e:");
        for (const e of invEvents) {
          emit(10, `case ${e}:`);
          emit(11, "{==}");
        }
      }
    }
  }
  out.push("");
}

invEventLaw("invite_expiry_monotonic");
invEventLaw("consumed_invite_status_absorbing");
invEventLaw("revoked_invite_status_absorbing");
invEventLaw("expired_invite_status_absorbing");

law("invite_expiry_never_leaves_pending", ["i"], invBranches);
law("deactivation_revokes_pending_invite", ["i"], invBranches);

law("confirm_never_applies_when_ineligible", ["a"], actBranches);
law("confirm_sets_proposed_when_eligible", ["a"], actBranches);
law("confirm_at_most_once", ["a"], actBranches);
law("cancel_after_confirm_noop", ["a"], actBranches);
law("expired_action_never_applies", ["a"], actBranches);
law("voided_target_cancels_not_applies", ["a"], actBranches);
law("review_target_cancels_not_applies", ["a"], actBranches);
law("stale_target_status_never_applies", ["a"], actBranches);
law("action_expiry_settles", ["a"], actBranches);

out.push("def L.action_status_absorbing(a, e):");
emit(1, "match a:");
emit(2, "case M.Action{st, expired, tx, cur, want}:");
emit(3, "match st:");
for (const st of actStates) {
  emit(4, `case ${st}:`);
  emit(5, "match expired:");
  for (const expired of bools) {
    emit(6, `case ${expired}:`);
    emit(7, "match tx:");
    for (const tx of txStates) {
      emit(8, `case ${tx}:`);
      emit(9, "match cur:");
      for (const cur of amts) {
        emit(10, `case ${cur}:`);
        emit(11, "match want:");
        for (const want of amts) {
          emit(12, `case ${want}:`);
          emit(13, "match e:");
          for (const e of actEvents) {
            emit(14, `case ${e}:`);
            emit(15, "{==}");
          }
        }
      }
    }
  }
}
out.push("");

law("card_failed_finalization_returns_pending", ["c"], cardBranches);
law("card_no_choice_claimed_forever", ["c"], cardBranches);
law("card_claim_twice_resolves_once", ["c"], cardBranches);
law("card_expired_choice_never_claimed", ["c"], cardBranches);
law("card_apply_only_from_claimed", ["c"], cardBranches);
law("card_handback_preserves_applied", ["c"], cardBranches);
law("card_claimed_choice_never_lost", ["c"], cardBranches);
law("card_crash_preserves_applied", ["c"], cardBranches);

out.push("def L.card_applied_monotonic(c, e):");
emit(1, "match c:");
emit(2, "case M.Card{st, expired, applied}:");
emit(3, "match st:");
for (const st of cardStates) {
  emit(4, `case ${st}:`);
  emit(5, "match expired:");
  for (const expired of bools) {
    emit(6, `case ${expired}:`);
    emit(7, "match applied:");
    for (const applied of bools) {
      emit(8, `case ${applied}:`);
      emit(9, "match e:");
      for (const e of cardEvents) {
        emit(10, `case ${e}:`);
        emit(11, "{==}");
      }
    }
  }
}
out.push("");

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
