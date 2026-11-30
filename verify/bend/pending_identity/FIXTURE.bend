import Base
import ./MODEL.bend as M

def bshow(b: Bool) -> String:
  match b:
    case False{}:
      "false"
    case True{}:
      "true"

def inv_name(s: M.InvSt) -> String:
  match s:
    case M.InvPending{}:
      "PENDING"
    case M.InvConsumed{}:
      "CONSUMED"
    case M.InvRevoked{}:
      "REVOKED"
    case M.InvExpired{}:
      "EXPIRED"

def act_name(s: M.ActSt) -> String:
  match s:
    case M.ActPending{}:
      "PENDING"
    case M.ActConfirmed{}:
      "CONFIRMED"
    case M.ActCancelled{}:
      "CANCELLED"
    case M.ActExpired{}:
      "EXPIRED"

def tx_name(s: M.TxSt) -> String:
  match s:
    case M.TxConfirmed{}:
      "CONFIRMED"
    case M.TxVoided{}:
      "VOIDED"
    case M.TxReview{}:
      "NEEDS_REVIEW"

def amt_name(a: M.Amt) -> String:
  match a:
    case M.AmtOne{}:
      "ONE"
    case M.AmtTwo{}:
      "TWO"

def card_name(s: M.CardSt) -> String:
  match s:
    case M.CardPending{}:
      "PENDING"
    case M.CardClaimed{}:
      "CLAIMED"
    case M.CardResolved{}:
      "RESOLVED"

def inv_row(+s: M.InvSt, +e: Bool, +m: Bool) -> String:
  +i : M.Invite = M.Invite{s, e, m}
  +c : M.Invite = M.inv_step(M.InvConsume{}, i)
  +r : M.Invite = M.inv_step(M.InvRevoke{}, i)
  +x : M.Invite = M.inv_step(M.InvExpire{}, i)
  +d : M.Invite = M.inv_step(M.InvDeactivate{}, i)
  +a : M.Invite = M.inv_step(M.InvReactivate{}, i)
  "invite " ++ inv_name(s) ++ " " ++ bshow(e) ++ " " ++ bshow(m)
    ++ " consume=" ++ inv_name(M.inv_st(c)) ++ " link=" ++ bshow(Bool.and(M.inv_linked(c), Bool.not(M.inv_linked(i))))
    ++ " revoke=" ++ inv_name(M.inv_st(r))
    ++ " expire=" ++ inv_name(M.inv_st(x))
    ++ " deactivate=" ++ inv_name(M.inv_st(d)) ++ " deactivatedMember=" ++ bshow(M.inv_member(d))
    ++ " reactivate=" ++ inv_name(M.inv_st(a))
    ++ "\n"

def inv_rows(+s: M.InvSt, +e: Bool) -> String:
  inv_row(s, e, False{}) ++ inv_row(s, e, True{})

def inv_expired(+s: M.InvSt) -> String:
  inv_rows(s, False{}) ++ inv_rows(s, True{})

def inv_table() -> String:
  inv_expired(M.InvPending{}) ++ inv_expired(M.InvConsumed{}) ++ inv_expired(M.InvRevoked{}) ++ inv_expired(M.InvExpired{})

def act_row(+s: M.ActSt, +e: Bool, +t: M.TxSt, +c: M.Amt, +w: M.Amt) -> String:
  +a : M.Action = M.Action{s, e, t, c, w}
  +cf : M.Action = M.act_confirm(a)
  +cx : M.Action = M.act_cancel(a)
  +cf2 : M.Action = M.act_confirm(cf)
  "action " ++ act_name(s) ++ " " ++ bshow(e) ++ " " ++ tx_name(t) ++ " " ++ amt_name(c) ++ " " ++ amt_name(w)
    ++ " confirm=" ++ act_name(M.act_st(cf)) ++ " confirmCur=" ++ amt_name(M.act_cur(cf))
    ++ " cancel=" ++ act_name(M.act_st(cx))
    ++ " confirmAgain=" ++ act_name(M.act_st(cf2))
    ++ "\n"

def act_wants(+s: M.ActSt, +e: Bool, +t: M.TxSt, +c: M.Amt) -> String:
  act_row(s, e, t, c, M.AmtOne{}) ++ act_row(s, e, t, c, M.AmtTwo{})

def act_cur_values(+s: M.ActSt, +e: Bool, +t: M.TxSt) -> String:
  act_wants(s, e, t, M.AmtOne{}) ++ act_wants(s, e, t, M.AmtTwo{})

def act_tx_values(+s: M.ActSt, +e: Bool) -> String:
  act_cur_values(s, e, M.TxConfirmed{}) ++ act_cur_values(s, e, M.TxVoided{}) ++ act_cur_values(s, e, M.TxReview{})

def act_expired(+s: M.ActSt) -> String:
  act_tx_values(s, False{}) ++ act_tx_values(s, True{})

def act_table() -> String:
  act_expired(M.ActPending{}) ++ act_expired(M.ActConfirmed{}) ++ act_expired(M.ActCancelled{}) ++ act_expired(M.ActExpired{})

def card_row(+s: M.CardSt, +e: Bool, +p: Bool) -> String:
  +c : M.Card = M.Card{s, e, p}
  +cl : M.Card = M.card_step(M.CardClaim{}, c)
  +fl : M.Card = M.card_step(M.CardFail{}, cl)
  +ap : M.Card = M.card_step(M.CardApply{}, cl)
  +cl2 : M.Card = M.card_step(M.CardClaim{}, cl)
  "card " ++ card_name(s) ++ " " ++ bshow(e) ++ " " ++ bshow(p)
    ++ " claim=" ++ card_name(M.card_status(cl)) ++ " claimApplied=" ++ bshow(M.card_applied(cl))
    ++ " failAfterClaim=" ++ card_name(M.card_status(fl)) ++ " failApplied=" ++ bshow(M.card_applied(fl))
    ++ " applyAfterClaim=" ++ card_name(M.card_status(ap)) ++ " applyApplied=" ++ bshow(M.card_applied(ap))
    ++ " claimTwice=" ++ card_name(M.card_status(cl2)) ++ " claimTwiceApplied=" ++ bshow(M.card_applied(cl2))
    ++ "\n"

def card_applied(+s: M.CardSt, +e: Bool) -> String:
  card_row(s, e, False{}) ++ card_row(s, e, True{})

def card_expired(+s: M.CardSt) -> String:
  card_applied(s, False{}) ++ card_applied(s, True{})

def card_table() -> String:
  card_expired(M.CardPending{}) ++ card_expired(M.CardClaimed{}) ++ card_expired(M.CardResolved{})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(inv_table() ++ act_table() ++ card_table())
