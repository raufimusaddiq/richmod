import Base

def bool_same(a: Bool, b: Bool) -> Bool:
  match a b:
    case False{} False{}:
      True{}
    case True{} True{}:
      True{}
    case _ _:
      False{}

type InvSt is Data:
  InvPending{}
  InvConsumed{}
  InvRevoked{}
  InvExpired{}

type Invite is Data:
  Invite{st: InvSt, expired: Bool, member: Bool}

type InvEv is Data:
  InvConsume{}
  InvRevoke{}
  InvExpire{}
  InvDeactivate{}
  InvReactivate{}

def inv_st(i: Invite) -> InvSt:
  match i:
    case Invite{st, expired, member}:
      st

def inv_expired(i: Invite) -> Bool:
  match i:
    case Invite{st, expired, member}:
      expired

def inv_member(i: Invite) -> Bool:
  match i:
    case Invite{st, expired, member}:
      member


def inv_is_pending(i: Invite) -> Bool:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvPending{}:
          True{}
        case _:
          False{}

def inv_is_consumed(i: Invite) -> Bool:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvConsumed{}:
          True{}
        case _:
          False{}

def inv_is_revoked(i: Invite) -> Bool:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvRevoked{}:
          True{}
        case _:
          False{}

def inv_is_expired_status(i: Invite) -> Bool:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvExpired{}:
          True{}
        case _:
          False{}

def inv_linked(i: Invite) -> Bool:
  inv_is_consumed(i)

def inv_eligible(+i: Invite) -> Bool:
  Bool.and(inv_is_pending(i), Bool.and(Bool.not(inv_expired(i)), inv_member(i)))

def inv_consume(i: Invite) -> Invite:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvPending{}:
          match expired:
            case True{}:
              Invite{st, expired, member}
            case False{}:
              match member:
                case False{}:
                  Invite{InvPending{}, expired, member}
                case True{}:
                  Invite{InvConsumed{}, expired, member}
        case other:
          Invite{other, expired, member}

def inv_revoke(i: Invite) -> Invite:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvPending{}:
          Invite{InvRevoked{}, expired, member}
        case other:
          Invite{other, expired, member}

def inv_sweep(i: Invite) -> Invite:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvPending{}:
          Invite{InvExpired{}, True{}, member}
        case other:
          Invite{other, True{}, member}

def inv_deactivate(i: Invite) -> Invite:
  match i:
    case Invite{st, expired, member}:
      match st:
        case InvPending{}:
          Invite{InvRevoked{}, expired, False{}}
        case other:
          Invite{other, expired, False{}}

def inv_reactivate(i: Invite) -> Invite:
  match i:
    case Invite{st, expired, member}:
      Invite{st, expired, True{}}

def inv_step(e: InvEv, i: Invite) -> Invite:
  match e:
    case InvConsume{}:
      inv_consume(i)
    case InvRevoke{}:
      inv_revoke(i)
    case InvExpire{}:
      inv_sweep(i)
    case InvDeactivate{}:
      inv_deactivate(i)
    case InvReactivate{}:
      inv_reactivate(i)

def inv_st_same(a: InvSt, b: InvSt) -> Bool:
  match a b:
    case InvPending{} InvPending{}:
      True{}
    case InvConsumed{} InvConsumed{}:
      True{}
    case InvRevoked{} InvRevoked{}:
      True{}
    case InvExpired{} InvExpired{}:
      True{}
    case _ _:
      False{}

def inv_same_status(a: Invite, b: Invite) -> Bool:
  match a b:
    case Invite{st, expired, member} Invite{st2, expired2, member2}:
      inv_st_same(st, st2)

def inv_same(a: Invite, b: Invite) -> Bool:
  match a b:
    case Invite{st, expired, member} Invite{st2, expired2, member2}:
      Bool.and(Bool.and(inv_st_same(st, st2), bool_same(expired, expired2)), bool_same(member, member2))

type TxSt is Data:
  TxConfirmed{}
  TxVoided{}
  TxReview{}

type Amt is Data:
  AmtOne{}
  AmtTwo{}

type ActSt is Data:
  ActPending{}
  ActConfirmed{}
  ActCancelled{}
  ActExpired{}

type Action is Data:
  Action{st: ActSt, expired: Bool, tx: TxSt, cur: Amt, want: Amt}

type ActEv is Data:
  ActConfirm{}
  ActCancel{}
  ActExpire{}
  ActVoid{}

def amt_same(a: Amt, b: Amt) -> Bool:
  match a b:
    case AmtOne{} AmtOne{}:
      True{}
    case AmtTwo{} AmtTwo{}:
      True{}
    case _ _:
      False{}

def act_st(a: Action) -> ActSt:
  match a:
    case Action{st, expired, tx, cur, want}:
      st

def act_pending(a: Action) -> Bool:
  match a:
    case Action{st, expired, tx, cur, want}:
      match st:
        case ActPending{}:
          True{}
        case _:
          False{}

def act_confirmed(a: Action) -> Bool:
  match a:
    case Action{st, expired, tx, cur, want}:
      match st:
        case ActConfirmed{}:
          True{}
        case _:
          False{}

def act_cancelled(a: Action) -> Bool:
  match a:
    case Action{st, expired, tx, cur, want}:
      match st:
        case ActCancelled{}:
          True{}
        case _:
          False{}

def act_expired(a: Action) -> Bool:
  match a:
    case Action{st, expired, tx, cur, want}:
      expired

def act_voided(a: Action) -> Bool:
  match a:
    case Action{st, expired, tx, cur, want}:
      match tx:
        case TxVoided{}:
          True{}
        case _:
          False{}

def act_review(a: Action) -> Bool:
  match a:
    case Action{st, expired, tx, cur, want}:
      match tx:
        case TxReview{}:
          True{}
        case _:
          False{}

def act_tx_confirmed(a: Action) -> Bool:
  match a:
    case Action{st, expired, tx, cur, want}:
      match tx:
        case TxConfirmed{}:
          True{}
        case _:
          False{}

def act_cur(a: Action) -> Amt:
  match a:
    case Action{st, expired, tx, cur, want}:
      cur

def act_want(a: Action) -> Amt:
  match a:
    case Action{st, expired, tx, cur, want}:
      want

def act_eligible(+a: Action) -> Bool:
  Bool.and(act_pending(a), Bool.and(Bool.not(act_expired(a)), act_tx_confirmed(a)))

def act_confirm(a: Action) -> Action:
  match a:
    case Action{st, expired, tx, cur, +want}:
      match st:
        case ActPending{}:
          match expired:
            case True{}:
              Action{st, expired, tx, cur, want}
            case False{}:
              match tx:
                case TxConfirmed{}:
                  Action{ActConfirmed{}, expired, tx, want, want}
                case TxVoided{}:
                  Action{ActCancelled{}, expired, tx, cur, want}
                case TxReview{}:
                  Action{ActCancelled{}, expired, tx, cur, want}
        case other:
          Action{other, expired, tx, cur, want}

def act_changed(+a: Action) -> Bool:
  Bool.not(amt_same(act_cur(act_confirm(a)), act_cur(a)))

def act_cancel(a: Action) -> Action:
  match a:
    case Action{st, expired, tx, cur, want}:
      match st:
        case ActPending{}:
          match expired:
            case True{}:
              Action{st, expired, tx, cur, want}
            case False{}:
              Action{ActCancelled{}, expired, tx, cur, want}
        case other:
          Action{other, expired, tx, cur, want}

def act_expire(a: Action) -> Action:
  match a:
    case Action{st, expired, tx, cur, want}:
      Action{st, True{}, tx, cur, want}

def act_void(a: Action) -> Action:
  match a:
    case Action{st, expired, tx, cur, want}:
      Action{st, expired, TxVoided{}, cur, want}

def act_step(e: ActEv, a: Action) -> Action:
  match e:
    case ActConfirm{}:
      act_confirm(a)
    case ActCancel{}:
      act_cancel(a)
    case ActExpire{}:
      act_expire(a)
    case ActVoid{}:
      act_void(a)

def act_st_same(a: ActSt, b: ActSt) -> Bool:
  match a b:
    case ActPending{} ActPending{}:
      True{}
    case ActConfirmed{} ActConfirmed{}:
      True{}
    case ActCancelled{} ActCancelled{}:
      True{}
    case ActExpired{} ActExpired{}:
      True{}
    case _ _:
      False{}

def tx_same(a: TxSt, b: TxSt) -> Bool:
  match a b:
    case TxConfirmed{} TxConfirmed{}:
      True{}
    case TxVoided{} TxVoided{}:
      True{}
    case TxReview{} TxReview{}:
      True{}
    case _ _:
      False{}

def act_same_status(a: Action, b: Action) -> Bool:
  match a b:
    case Action{st, expired, tx, cur, want} Action{st2, expired2, tx2, cur2, want2}:
      act_st_same(st, st2)

def act_same(a: Action, b: Action) -> Bool:
  match a b:
    case Action{st, expired, tx, cur, want} Action{st2, expired2, tx2, cur2, want2}:
      Bool.and(Bool.and(act_st_same(st, st2), bool_same(expired, expired2)), Bool.and(tx_same(tx, tx2), Bool.and(amt_same(cur, cur2), amt_same(want, want2))))

def act_settled(+a: Action) -> Bool:
  Bool.or(Bool.not(act_pending(a)), act_expired(a))

def act_void_confirm_ok(+a: Action) -> Bool:
  Bool.or(Bool.not(Bool.and(act_pending(a), Bool.and(Bool.not(act_expired(a)), act_voided(a)))), Bool.and(act_cancelled(act_confirm(a)), Bool.not(act_changed(a))))

def act_review_confirm_ok(+a: Action) -> Bool:
  Bool.or(Bool.not(Bool.and(act_pending(a), Bool.and(Bool.not(act_expired(a)), act_review(a)))), Bool.and(act_cancelled(act_confirm(a)), Bool.not(act_changed(a))))

type CardSt is Data:
  CardPending{}
  CardClaimed{}
  CardResolved{}

type Card is Data:
  Card{st: CardSt, expired: Bool, applied: Bool}

type CardEv is Data:
  CardClaim{}
  CardFail{}
  CardCrash{}
  CardApply{}
  CardExpire{}

def card_status(c: Card) -> CardSt:
  match c:
    case Card{st, expired, applied}:
      st

def card_expired(c: Card) -> Bool:
  match c:
    case Card{st, expired, applied}:
      expired

def card_applied(c: Card) -> Bool:
  match c:
    case Card{st, expired, applied}:
      applied

def card_pending(c: Card) -> Bool:
  match c:
    case Card{st, expired, applied}:
      match st:
        case CardPending{}:
          True{}
        case _:
          False{}

def card_claimed(c: Card) -> Bool:
  match c:
    case Card{st, expired, applied}:
      match st:
        case CardClaimed{}:
          True{}
        case _:
          False{}

def card_resolved(c: Card) -> Bool:
  match c:
    case Card{st, expired, applied}:
      match st:
        case CardResolved{}:
          True{}
        case _:
          False{}

def card_claimable(+c: Card) -> Bool:
  Bool.and(card_pending(c), Bool.not(card_expired(c)))

def card_claim(c: Card) -> Card:
  match c:
    case Card{st, expired, applied}:
      match st:
        case CardPending{}:
          match expired:
            case True{}:
              Card{st, expired, applied}
            case False{}:
              Card{CardClaimed{}, expired, applied}
        case other:
          Card{other, expired, applied}

def card_fail(c: Card) -> Card:
  match c:
    case Card{st, expired, applied}:
      match st:
        case CardClaimed{}:
          Card{CardPending{}, expired, applied}
        case other:
          Card{other, expired, applied}

def card_apply(c: Card) -> Card:
  match c:
    case Card{st, expired, applied}:
      match st:
        case CardClaimed{}:
          match expired:
            case True{}:
              Card{CardPending{}, expired, applied}
            case False{}:
              Card{CardResolved{}, expired, True{}}
        case other:
          Card{other, expired, applied}

def card_crash(c: Card) -> Card:
  match c:
    case Card{st, expired, applied}:
      match st:
        case CardClaimed{}:
          Card{CardPending{}, expired, applied}
        case other:
          Card{other, expired, applied}

def card_attempt(c: Card) -> Card:
  card_apply(card_claim(c))

def card_expire(c: Card) -> Card:
  match c:
    case Card{st, expired, applied}:
      Card{st, True{}, applied}

def card_step(e: CardEv, c: Card) -> Card:
  match e:
    case CardClaim{}:
      card_claim(c)
    case CardFail{}:
      card_fail(c)
    case CardCrash{}:
      card_crash(c)
    case CardApply{}:
      card_apply(c)
    case CardExpire{}:
      card_expire(c)

def card_st_same(a: CardSt, b: CardSt) -> Bool:
  match a b:
    case CardPending{} CardPending{}:
      True{}
    case CardClaimed{} CardClaimed{}:
      True{}
    case CardResolved{} CardResolved{}:
      True{}
    case _ _:
      False{}

def card_same(a: Card, b: Card) -> Bool:
  match a b:
    case Card{st, expired, applied} Card{st2, expired2, applied2}:
      Bool.and(card_st_same(st, st2), Bool.and(bool_same(expired, expired2), bool_same(applied, applied2)))

def card_claim_then_fail(+a: Card) -> Bool:
  Bool.or(Bool.not(card_claimable(a)), card_pending(card_fail(card_claim(a))))

def card_apply_only_claimed(+c: Card) -> Bool:
  Bool.or(Bool.not(card_applied(card_apply(c))), card_claimed(c))

def card_expired_claim_noop(+a: Card) -> Bool:
  Bool.or(Bool.not(card_expired(a)), card_same(card_claim(a), a))
