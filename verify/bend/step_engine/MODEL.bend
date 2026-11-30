import Base

type QFlow is Data:
  FlowPayslip{}
  FlowBank{}
  FlowScreenshot{}
  FlowFacts{}
  FlowCycle{}
  FlowEvidence{}

type QPhase is Data:
  PhDetail{}
  PhAmount{}
  PhDate{}
  PhBankAcct{}
  PhConfirm{}
  PhMerchant{}
  PhCategory{}
  PhCycAcct{}
  PhCycAmt{}
  PhDone{}
  PhQueued{}

type QAsk is Data:
  AskNone{}
  AskChoice{}
  AskFact{}
  AskConfirm{}

def asked(a: QAsk) -> Bool:
  match a:
    case AskNone{}:
      False{}
    case AskChoice{}:
      True{}
    case AskFact{}:
      True{}
    case AskConfirm{}:
      True{}

def terminal_phase(p: QPhase) -> Bool:
  match p:
    case PhDone{}:
      True{}
    case PhQueued{}:
      True{}
    case PhDetail{}:
      False{}
    case PhAmount{}:
      False{}
    case PhDate{}:
      False{}
    case PhBankAcct{}:
      False{}
    case PhConfirm{}:
      False{}
    case PhMerchant{}:
      False{}
    case PhCategory{}:
      False{}
    case PhCycAcct{}:
      False{}
    case PhCycAmt{}:
      False{}

def binding(f: QFlow, +p : QPhase) -> QAsk:
  match f:
    case FlowPayslip{}:
      match p:
        case PhDetail{}:
          AskChoice{}
        case PhDate{}:
          AskFact{}
        case _:
          AskNone{}
    case FlowBank{}:
      match p:
        case PhAmount{}:
          AskFact{}
        case PhDate{}:
          AskFact{}
        case PhBankAcct{}:
          AskChoice{}
        case PhConfirm{}:
          AskChoice{}
        case _:
          AskNone{}
    case FlowScreenshot{}:
      match p:
        case PhConfirm{}:
          AskChoice{}
        case PhDone{}:
          AskNone{}
        case PhQueued{}:
          AskNone{}
        case _:
          AskFact{}
    case FlowFacts{}:
      match p:
        case PhDate{}:
          AskFact{}
        case PhMerchant{}:
          AskFact{}
        case PhCategory{}:
          AskChoice{}
        case PhDone{}:
          AskNone{}
        case PhQueued{}:
          AskNone{}
        case _:
          AskFact{}
    case FlowCycle{}:
      match p:
        case PhCycAcct{}:
          AskChoice{}
        case PhCycAmt{}:
          AskFact{}
        case PhDetail{}:
          AskChoice{}
        case _:
          AskNone{}
    case FlowEvidence{}:
      match p:
        case PhDetail{}:
          AskChoice{}
        case PhConfirm{}:
          AskChoice{}
        case _:
          AskNone{}

def step_defined(f: QFlow, +p: QPhase) -> Bool:
  Bool.or(terminal_phase(p), asked(binding(f, p)))

type Acct is Data:
  AcctA{}
  AcctB{}

type Amt is Data:
  Amt1{}
  Amt2{}
  Amt3{}

type Res is Data:
  Res1{}
  Res2{}
  Res3{}

type Slot is Data:
  SlotEmpty{}
  SlotHeld{a: Acct, m: Amt}

type CycPhase is Data:
  CycDetail{}
  CycAcct{}
  CycAmt{}
  CycDone{}

type Cyc is Data:
  Cyc{r: Res, s1: Slot, s2: Slot, ph: CycPhase, pnd: Maybe<&2, Acct>}

type CycEv is Data:
  Choose{a: Acct}
  Enter{m: Amt}
  All{}
  Back{}
  Cancel{}

def acct_val(a: Acct) -> U32:
  match a:
    case AcctA{}:
      (1 : U32)
    case AcctB{}:
      (2 : U32)

def amt_val(m: Amt) -> U32:
  match m:
    case Amt1{}:
      (1 : U32)
    case Amt2{}:
      (2 : U32)
    case Amt3{}:
      (3 : U32)

def res_val(r: Res) -> U32:
  match r:
    case Res1{}:
      (1 : U32)
    case Res2{}:
      (2 : U32)
    case Res3{}:
      (3 : U32)

def slot_amt(s: Slot) -> U32:
  match s:
    case SlotEmpty{}:
      (0 : U32)
    case SlotHeld{a, m}:
      amt_val(m)

def total_of(+s1: Slot, +s2: Slot) -> U32:
  U32.add(slot_amt(s1), slot_amt(s2))

def rem_of(r: Res, +s1: Slot, +s2: Slot) -> U32:
  U32.sub(res_val(r), total_of(s1, s2))

def slot_used(s: Slot, +a: Acct) -> Bool:
  match s:
    case SlotEmpty{}:
      False{}
    case SlotHeld{b, m}:
      U32.is_eq(acct_val(a), acct_val(b))

def used_of(s1: Slot, s2: Slot, +a: Acct) -> Bool:
  Bool.or(slot_used(s1, a), slot_used(s2, a))

def filled(s: Slot) -> Nat:
  match s:
    case SlotEmpty{}:
      0n
    case SlotHeld{a, m}:
      1n

def free_accounts(+s1 : Slot, +s2 : Slot,  pnd: Maybe<&2, Acct>) -> Nat:
  match pnd:
    case None{}:
      Nat.sub(2n, Nat.add(filled(s1), filled(s2)))
    case Some{a}:
      Nat.sub(2n, Nat.add(Nat.add(filled(s1), filled(s2)), 1n))

def enter_ok(+rm: U32, +amt: U32, fr: Nat) -> Bool:
  Bool.and(Bool.not(U32.is_eq(amt, (0 : U32))), Bool.and(U32.is_le(amt, rm), Bool.or(U32.is_eq(amt, rm), Nat.is_lt(0n, fr))))

def push1(s1: Slot, -s2: Slot, a: Acct, m: Amt) -> Slot:
  match s1:
    case SlotEmpty{}:
      SlotHeld{a, m}
    case SlotHeld{b, n}:
      SlotHeld{b, n}

def push2(+s1: Slot, +s2: Slot, a: Acct, m: Amt) -> Slot:
  match s1:
    case SlotEmpty{}:
      match s2:
        case SlotEmpty{}:
          SlotEmpty{}
        case SlotHeld{c, n}:
          SlotHeld{c, n}
    case SlotHeld{b, n}:
      match s2:
        case SlotEmpty{}:
          SlotHeld{a, m}
        case SlotHeld{c, k}:
          SlotHeld{c, k}

def choose_free(used: Bool, +r : Res, +s1 : Slot, +s2 : Slot,  a: Acct) -> Cyc:
  match used:
    case True{}:
      Cyc{r, s1, s2, CycAcct{}, None{}}
    case False{}:
      Cyc{r, s1, s2, CycAmt{}, Some{a}}

def enter_exact(exact: Bool, +r: Res, +s1: Slot, +s2: Slot, +a: Acct, +amt: Amt) -> Cyc:
  match exact:
    case True{}:
      Cyc{r, push1(s1, s2, a, amt), push2(s1, s2, a, amt), CycDone{}, None{}}
    case False{}:
      Cyc{r, push1(s1, s2, a, amt), push2(s1, s2, a, amt), CycAcct{}, None{}}

def enter_checked(ok: Bool, +r: Res, +s1: Slot, +s2: Slot, +a: Acct, +amt: Amt) -> Cyc:
  match ok:
    case False{}:
      Cyc{r, s1, s2, CycAmt{}, Some{a}}
    case True{}:
      enter_exact(U32.is_eq(amt_val(amt), rem_of(r, s1, s2)), r, s1, s2, a, amt)

def enter(ph: CycPhase, +r: Res, +s1: Slot, +s2: Slot, +pnd: Maybe<&2, Acct>, +amt: Amt) -> Cyc:
  match ph:
    case CycAmt{}:
      match pnd:
        case None{}:
          Cyc{r, s1, s2, CycAmt{}, None{}}
        case Some{+a}:
          enter_checked(enter_ok(rem_of(r, s1, s2), amt_val(amt), free_accounts(s1, s2, Some{a})), r, s1, s2, a, amt)
    case CycDetail{}:
      Cyc{r, s1, s2, CycDetail{}, pnd}
    case CycAcct{}:
      Cyc{r, s1, s2, CycAcct{}, pnd}
    case CycDone{}:
      Cyc{r, s1, s2, CycDone{}, pnd}

def pop(+r : Res,  s1: Slot, +s2 : Slot,  pnd: Maybe<&2, Acct>) -> Cyc:
  match s1:
    case SlotHeld{a, m}:
      match s2:
        case SlotHeld{b, n}:
          Cyc{r, SlotHeld{a, m}, SlotEmpty{}, CycAmt{}, Some{b}}
        case SlotEmpty{}:
          Cyc{r, SlotEmpty{}, SlotEmpty{}, CycAmt{}, Some{a}}
    case SlotEmpty{}:
      match s2:
        case SlotHeld{b, n}:
          Cyc{r, SlotEmpty{}, SlotEmpty{}, CycAmt{}, Some{b}}
        case SlotEmpty{}:
          Cyc{r, SlotEmpty{}, SlotEmpty{}, CycDetail{}, None{}}

def amt_of_three(is_three: Bool) -> Amt:
  match is_three:
    case True{}:
      Amt3{}
    case False{}:
      Amt2{}

def amt_of_rem(rm: U32) -> Amt:
  amt_of_three(U32.is_eq(rm, (3 : U32)))

def cyc_step(c: Cyc, +e : CycEv) -> Cyc:
  match c:
    case Cyc{+r, +s1, +s2, +ph, +pnd}:
      match ph:
        case CycDone{}:
          match e:
            case Choose{a}:
              Cyc{r, s1, s2, CycDone{}, pnd}
            case Enter{m}:
              Cyc{r, s1, s2, CycDone{}, pnd}
            case All{}:
              Cyc{r, s1, s2, CycDone{}, pnd}
            case Back{}:
              Cyc{r, s1, s2, CycDone{}, pnd}
            case Cancel{}:
              Cyc{r, s1, s2, CycDone{}, pnd}
        case CycDetail{}:
          match e:
            case Choose{a}:
              Cyc{r, s1, s2, CycDetail{}, pnd}
            case Enter{m}:
              Cyc{r, s1, s2, CycDetail{}, pnd}
            case All{}:
              Cyc{r, s1, s2, CycDetail{}, pnd}
            case Back{}:
              Cyc{r, s1, s2, CycDetail{}, pnd}
            case Cancel{}:
              Cyc{r, SlotEmpty{}, SlotEmpty{}, CycDetail{}, None{}}
        case CycAcct{}:
          match e:
            case Choose{+a}:
              choose_free(used_of(s1, s2, a), r, s1, s2, a)
            case Enter{m}:
              Cyc{r, s1, s2, CycAcct{}, pnd}
            case All{}:
              Cyc{r, s1, s2, CycAcct{}, pnd}
            case Back{}:
              pop(r, s1, s2, pnd)
            case Cancel{}:
              Cyc{r, SlotEmpty{}, SlotEmpty{}, CycDetail{}, None{}}
        case CycAmt{}:
          match e:
            case Choose{a}:
              Cyc{r, s1, s2, CycAmt{}, pnd}
            case Enter{m}:
              enter(CycAmt{}, r, s1, s2, pnd, m)
            case All{}:
              enter(CycAmt{}, r, s1, s2, pnd, amt_of_rem(rem_of(r, s1, s2)))
            case Back{}:
              pop(r, s1, s2, pnd)
            case Cancel{}:
              Cyc{r, SlotEmpty{}, SlotEmpty{}, CycDetail{}, None{}}

def slots_distinct(s1: Slot, s2: Slot) -> Bool:
  match s1:
    case SlotEmpty{}:
      True{}
    case SlotHeld{a, m}:
      match s2:
        case SlotEmpty{}:
          True{}
        case SlotHeld{b, n}:
          Bool.not(U32.is_eq(acct_val(a), acct_val(b)))

def no_pending_done(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      match ph:
        case CycDone{}:
          match pnd:
            case None{}:
              True{}
            case Some{a}:
              False{}
        case CycDetail{}:
          True{}
        case CycAcct{}:
          True{}
        case CycAmt{}:
          True{}

def within_total(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      U32.is_le(total_of(s1, s2), res_val(r))

def cyc_distinct(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      slots_distinct(s1, s2)

def done_is_exact(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      match ph:
        case CycDone{}:
          U32.is_eq(total_of(s1, s2), res_val(r))
        case CycDetail{}:
          True{}
        case CycAcct{}:
          True{}
        case CycAmt{}:
          True{}

def done_phase_q(ph: CycPhase) -> Bool:
  match ph:
    case CycDone{}:
      True{}
    case CycDetail{}:
      False{}
    case CycAcct{}:
      False{}
    case CycAmt{}:
      False{}

def rem_positive_if(done: Bool, rm: U32) -> Bool:
  match done:
    case True{}:
      True{}
    case False{}:
      U32.is_lt((0 : U32), rm)

def rem_positive(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      rem_positive_if(done_phase_q(ph), rem_of(r, s1, s2))

def pending_unused(s1: Slot, +s2: Slot, pnd: Maybe<&2, Acct>) -> Bool:
  match pnd:
    case None{}:
      True{}
    case Some{a}:
      Bool.not(used_of(s1, s2, a))

def pending_free(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      pending_unused(s1, s2, pnd)

def phase_is_acct(ph: CycPhase) -> Bool:
  match ph:
    case CycAcct{}:
      True{}
    case CycDetail{}:
      False{}
    case CycAmt{}:
      False{}
    case CycDone{}:
      False{}

def acct_ready_if(in_acct: Bool, fr: Nat) -> Bool:
  match in_acct:
    case False{}:
      True{}
    case True{}:
      Nat.is_lt(0n, fr)

def acct_ready(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      acct_ready_if(phase_is_acct(ph), free_accounts(s1, s2, None{}))

def inv(+c : Cyc) -> Bool:
  Bool.and(within_total(c), Bool.and(done_is_exact(c), Bool.and(no_pending_done(c), Bool.and(cyc_distinct(c), Bool.and(rem_positive(c), Bool.and(pending_free(c), acct_ready(c)))))))

type UbPhase is Data:
  UbBefore{}
  UbAt{}
  UbAfter{}

type TxState is Data:
  TxConfirmed{}
  TxVoided{}
  TxReview{}

type Count is Data:
  C0{}
  C1{}
  C2{}

type UbEv is Data:
  UbTap{}
  UbExpire{}
  UbAdvance{}

type Ub is Data:
  Ub{ph: UbPhase, closed: Bool, edits: Count, created: Count, st: TxState}

def at_or_after(ph: UbPhase, +closed : Bool, +edits: Count, +created: Count, +st : TxState) -> Ub:
  match ph:
    case UbBefore{}:
      Ub{UbAt{}, closed, edits, created, st}
    case UbAt{}:
      Ub{UbAfter{}, closed, edits, created, st}
    case UbAfter{}:
      Ub{UbAfter{}, closed, edits, created, st}

def expire(ph: UbPhase,  closed: Bool, +edits: Count, +created: Count, +st : TxState) -> Ub:
  match ph:
    case UbBefore{}:
      Ub{UbBefore{}, closed, edits, created, st}
    case UbAt{}:
      Ub{UbAfter{}, True{}, edits, created, st}
    case UbAfter{}:
      Ub{UbAfter{}, True{}, edits, created, st}

def next_count(k: Count) -> Count:
  match k:
    case C0{}:
      C1{}
    case C1{}:
      C2{}
    case C2{}:
      C2{}

def tap(ph: UbPhase, +closed : Bool, +edits: Count, +created: Count, +st : TxState) -> Ub:
  match ph:
    case UbBefore{}:
      match closed:
        case True{}:
          Ub{UbBefore{}, True{}, edits, created, st}
        case False{}:
          match st:
            case TxConfirmed{}:
              Ub{UbBefore{}, False{}, next_count(edits), created, TxConfirmed{}}
            case TxVoided{}:
              Ub{UbBefore{}, False{}, edits, created, TxVoided{}}
            case TxReview{}:
              Ub{UbBefore{}, False{}, edits, created, TxReview{}}
    case UbAt{}:
      match closed:
        case True{}:
          Ub{UbAt{}, True{}, edits, created, st}
        case False{}:
          Ub{UbAt{}, True{}, edits, created, st}
    case UbAfter{}:
      match closed:
        case True{}:
          Ub{UbAfter{}, True{}, edits, created, st}
        case False{}:
          Ub{UbAfter{}, True{}, edits, created, st}

def ub_step(u: Ub, e: UbEv) -> Ub:
  match u:
    case Ub{+ph, +closed, +edits, +created, +st}:
      match e:
        case UbAdvance{}:
          at_or_after(ph, closed, edits, created, st)
        case UbExpire{}:
          expire(ph, closed, edits, created, st)
        case UbTap{}:
          tap(ph, closed, edits, created, st)

def phase_rank(p: UbPhase) -> Nat:
  match p:
    case UbBefore{}:
      0n
    case UbAt{}:
      1n
    case UbAfter{}:
      2n

def phase_never_back(before: Ub, after: Ub) -> Bool:
  match before:
    case Ub{p, c, e, k, s}:
      match after:
        case Ub{p2, c2, e2, k2, s2}:
          Nat.is_le(phase_rank(p), phase_rank(p2))

def bool_and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def ub_phase(u: Ub) -> UbPhase:
  match u:
    case Ub{p, c, e, k, s}:
      p

def ub_closed(u: Ub) -> Bool:
  match u:
    case Ub{p, c, e, k, s}:
      c

def ub_edits(u: Ub) -> Count:
  match u:
    case Ub{p, c, e, k, s}:
      e

def ub_created(u: Ub) -> Count:
  match u:
    case Ub{p, c, e, k, s}:
      k

def ub_status(u: Ub) -> TxState:
  match u:
    case Ub{p, c, e, k, s}:
      s

def nat_eq(a: Nat, b: Nat) -> Bool:
  Nat.is_eq(a, b)

def tx_state_eq(a: TxState, +b : TxState) -> Bool:
  match a:
    case TxConfirmed{}:
      match b:
        case TxConfirmed{}:
          True{}
        case TxVoided{}:
          False{}
        case TxReview{}:
          False{}
    case TxVoided{}:
      match b:
        case TxConfirmed{}:
          False{}
        case TxVoided{}:
          True{}
        case TxReview{}:
          False{}
    case TxReview{}:
      match b:
        case TxConfirmed{}:
          False{}
        case TxVoided{}:
          False{}
        case TxReview{}:
          True{}

def count_zero(k: Count) -> Bool:
  match k:
    case C0{}:
      True{}
    case C1{}:
      False{}
    case C2{}:
      False{}

def ub_inv(u: Ub) -> Bool:
  count_zero(ub_created(u))

def fresh_ub() -> Ub:
  Ub{UbBefore{}, False{}, C0{}, C0{}, TxConfirmed{}}

def count_one(k: Count) -> Bool:
  match k:
    case C0{}:
      False{}
    case C1{}:
      True{}
    case C2{}:
      False{}

def count_two(k: Count) -> Bool:
  match k:
    case C0{}:
      False{}
    case C1{}:
      False{}
    case C2{}:
      True{}

def count_eq(a: Count, b: Count) -> Bool:
  match a:
    case C0{}:
      count_zero(b)
    case C1{}:
      count_one(b)
    case C2{}:
      count_two(b)

def deadline_guard(p: UbPhase, +u: Ub, +e: UbEv) -> Bool:
  match p:
    case UbBefore{}:
      True{}
    case UbAt{}:
      bool_and3(count_eq(ub_edits(ub_step(u, e)), ub_edits(u)), count_zero(ub_created(ub_step(u, e))), tx_state_eq(ub_status(ub_step(u, e)), ub_status(u)))
    case UbAfter{}:
      bool_and3(count_eq(ub_edits(ub_step(u, e)), ub_edits(u)), count_zero(ub_created(ub_step(u, e))), tx_state_eq(ub_status(ub_step(u, e)), ub_status(u)))

def no_edit_after_deadline(+u: Ub, +e: UbEv) -> Bool:
  match e:
    case UbTap{}:
      deadline_guard(ub_phase(u), u, e)
    case UbExpire{}:
      True{}
    case UbAdvance{}:
      True{}

def keeps_confirmed(unchanged: Bool, +u: Ub, +e: UbEv) -> Bool:
  match unchanged:
    case True{}:
      True{}
    case False{}:
      Bool.and(tx_state_eq(ub_status(ub_step(u, e)), TxConfirmed{}), count_zero(ub_created(ub_step(u, e))))

def edits_keep_confirmed(+u: Ub, +e: UbEv) -> Bool:
  match e:
    case UbTap{}:
      keeps_confirmed(count_eq(ub_edits(ub_step(u, e)), ub_edits(u)), u, e)
    case UbExpire{}:
      True{}
    case UbAdvance{}:
      True{}
    case UbExpire{}:
      True{}
    case UbAdvance{}:
      True{}

def absorbing_if_closed(closed: Bool, +u: Ub, +e: UbEv) -> Bool:
  match closed:
    case False{}:
      True{}
    case True{}:
      bool_and3(count_eq(ub_edits(ub_step(u, e)), ub_edits(u)), Bool.and(count_zero(ub_created(ub_step(u, e))), tx_state_eq(ub_status(ub_step(u, e)), ub_status(u))), ub_closed(ub_step(u, e)))

def closed_absorbing(+u: Ub, +e: UbEv) -> Bool:
  absorbing_if_closed(ub_closed(u), u, e)

def ub_step_ok(+u: Ub, +e: UbEv) -> Bool:
  Bool.and(ub_inv(ub_step(u, e)), Bool.and(phase_never_back(u, ub_step(u, e)), Bool.and(no_edit_after_deadline(u, e), Bool.and(edits_keep_confirmed(u, e), closed_absorbing(u, e)))))

def ub_window_safe(+u : Ub, +e : UbEv) -> Bool:
  Bool.or(Bool.not(ub_inv(u)), ub_step_ok(u, e))

def ub_all_events_ok(+u : Ub) -> Bool:
  Bool.and(ub_step_ok(u, UbTap{}), Bool.and(ub_step_ok(u, UbExpire{}), ub_step_ok(u, UbAdvance{})))

def ub_run(es: List<&2, UbEv>, +u : Ub) -> Ub:
  match es:
    case Nil{}:
      u
    case Con{e, rest}:
      ub_run(rest, ub_step(u, e))

def is_done(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      match ph:
        case CycDone{}:
          True{}
        case CycDetail{}:
          False{}
        case CycAcct{}:
          False{}
        case CycAmt{}:
          False{}

def is_amt_phase(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      match ph:
        case CycAmt{}:
          True{}
        case CycDetail{}:
          False{}
        case CycAcct{}:
          False{}
        case CycDone{}:
          False{}

def is_live(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      match ph:
        case CycAcct{}:
          True{}
        case CycAmt{}:
          True{}
        case CycDetail{}:
          False{}
        case CycDone{}:
          False{}

def dup_cyc(c: Cyc) -> Cyc:
  c

def can_choose(+c: Cyc) -> Bool:
  match c:
    case Cyc{+r, +s1, +s2, +ph, +pnd}:
      a = dup_cyc(c)
      b = dup_cyc(c)
      d = dup_cyc(c)
      Bool.or(is_amt_phase(cyc_step(a, Choose{AcctA{}})), is_amt_phase(cyc_step(b, Choose{AcctB{}})))

def finishes_with_all(+c: Cyc) -> Bool:
  is_done(cyc_step(c, All{}))

def progresses(+c: Cyc) -> Bool:
  match c:
    case Cyc{+r, +s1, +s2, +ph, +pnd}:
      a = dup_cyc(c)
      b = dup_cyc(c)
      d = dup_cyc(c)
      e = dup_cyc(c)
      Bool.or(is_done(cyc_step(a, All{})), Bool.or(is_amt_phase(cyc_step(b, Choose{AcctA{}})), is_amt_phase(cyc_step(e, Choose{AcctB{}}))))

def not_done_phase(p: CycPhase) -> Bool:
  match p:
    case CycDetail{}:
      True{}
    case CycAcct{}:
      False{}
    case CycAmt{}:
      False{}
    case CycDone{}:
      False{}

def within_total_zero(c: Cyc) -> Bool:
  match c:
    case Cyc{r, s1, s2, ph, pnd}:
      Bool.and(U32.is_eq(total_of(s1, s2), (0 : U32)), not_done_phase(ph))

def cancel_clears_if(done: Bool, +c: Cyc) -> Bool:
  match done:
    case True{}:
      True{}
    case False{}:
      within_total_zero(cyc_step(c, Cancel{}))

def cancel_clears(+c: Cyc) -> Bool:
  cancel_clears_if(is_done(c), c)

def done_total_same(a: Cyc, b: Cyc) -> Bool:
  match a:
    case Cyc{r, s1, s2, ph, pnd}:
      match b:
        case Cyc{r2, t1, t2, ph2, pnd2}:
          U32.is_eq(total_of(s1, s2), total_of(t1, t2))

def absorbs_if_done(done: Bool, +c: Cyc, +e: CycEv) -> Bool:
  match done:
    case False{}:
      True{}
    case True{}:
      Bool.and(is_done(cyc_step(c, e)), done_total_same(c, cyc_step(c, e)))

def done_absorbing(+c: Cyc, +e: CycEv) -> Bool:
  absorbs_if_done(is_done(c), c, e)

def cancel_authored(+c: Cyc, +e: CycEv) -> Bool:
  match e:
    case Cancel{}:
      cancel_clears(c)
    case Choose{a}:
      True{}
    case Enter{m}:
      True{}
    case All{}:
      True{}
    case Back{}:
      True{}

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def cyc_event_ok(+c: Cyc, +e: CycEv) -> Bool:
  implies(inv(c), Bool.and(inv(cyc_step(c, e)), Bool.and(done_absorbing(c, e), cancel_authored(c, e))))

def cyc_all_events_ok(+c: Cyc) -> Bool:
  Bool.and(cyc_event_ok(c, Choose{AcctA{}}), Bool.and(cyc_event_ok(c, Choose{AcctB{}}), Bool.and(cyc_event_ok(c, Enter{Amt1{}}), Bool.and(cyc_event_ok(c, Enter{Amt2{}}), Bool.and(cyc_event_ok(c, Enter{Amt3{}}), Bool.and(cyc_event_ok(c, All{}), Bool.and(cyc_event_ok(c, Back{}), cyc_event_ok(c, Cancel{}))))))))

def cyc_run(es: List<&2, CycEv>, +c : Cyc) -> Cyc:
  match es:
    case Nil{}:
      c
    case Con{e, rest}:
      cyc_run(rest, cyc_step(c, e))

def fresh_cyc(r: Res) -> Cyc:
  Cyc{r, SlotEmpty{}, SlotEmpty{}, CycAcct{}, None{}}

def cyc_events_ok(c: Cyc) -> Bool:
  cyc_all_events_ok(c)

def progress_guarded(+c: Cyc) -> Bool:
  Bool.or(Bool.not(inv(c)), Bool.or(Bool.not(is_live(c)), progresses(c)))

def done_absorbs_all(+c: Cyc) -> Bool:
  Bool.and(done_absorbing(c, Choose{AcctA{}}), Bool.and(done_absorbing(c, Choose{AcctB{}}), Bool.and(done_absorbing(c, Enter{Amt1{}}), Bool.and(done_absorbing(c, Enter{Amt2{}}), Bool.and(done_absorbing(c, Enter{Amt3{}}), Bool.and(done_absorbing(c, All{}), Bool.and(done_absorbing(c, Back{}), done_absorbing(c, Cancel{}))))))))

def cyc_state_ok(+c: Cyc) -> Bool:
  Bool.and(cyc_all_events_ok(c), Bool.and(done_absorbs_all(c), Bool.and(progress_guarded(c), cancel_clears(c))))

def payslip_state(p: QPhase) -> Bool:
  match p:
    case PhDetail{}:
      True{}
    case PhDate{}:
      True{}
    case PhDone{}:
      True{}
    case _:
      False{}

def bank_state(p: QPhase) -> Bool:
  match p:
    case PhAmount{}:
      True{}
    case PhDate{}:
      True{}
    case PhBankAcct{}:
      True{}
    case PhConfirm{}:
      True{}
    case PhQueued{}:
      True{}
    case PhDone{}:
      True{}
    case _:
      False{}

def screenshot_state(p: QPhase) -> Bool:
  match p:
    case PhAmount{}:
      True{}
    case PhConfirm{}:
      True{}
    case PhDone{}:
      True{}
    case _:
      False{}

def facts_state(p: QPhase) -> Bool:
  match p:
    case PhDate{}:
      True{}
    case PhMerchant{}:
      True{}
    case PhCategory{}:
      True{}
    case PhDone{}:
      True{}
    case _:
      False{}

def cycle_state(p: QPhase) -> Bool:
  match p:
    case PhDetail{}:
      True{}
    case PhCycAcct{}:
      True{}
    case PhCycAmt{}:
      True{}
    case PhDone{}:
      True{}
    case _:
      False{}

def evidence_state(p: QPhase) -> Bool:
  match p:
    case PhDetail{}:
      True{}
    case PhConfirm{}:
      True{}
    case PhDone{}:
      True{}
    case _:
      False{}

def reachable(f: QFlow, +p: QPhase) -> Bool:
  match f:
    case FlowPayslip{}:
      payslip_state(p)
    case FlowBank{}:
      bank_state(p)
    case FlowScreenshot{}:
      screenshot_state(p)
    case FlowFacts{}:
      facts_state(p)
    case FlowCycle{}:
      cycle_state(p)
    case FlowEvidence{}:
      evidence_state(p)

def reachable_step(+f: QFlow, +p: QPhase) -> Bool:
  implies(reachable(f, p), step_defined(f, p))

def phase_rank_q(p: QPhase) -> Nat:
  match p:
    case PhDetail{}:
      0n
    case PhAmount{}:
      0n
    case PhDate{}:
      1n
    case PhCycAcct{}:
      1n
    case PhMerchant{}:
      2n
    case PhBankAcct{}:
      2n
    case PhConfirm{}:
      2n
    case PhCycAmt{}:
      2n
    case PhCategory{}:
      3n
    case PhDone{}:
      4n
    case PhQueued{}:
      4n

def flow_next(f: QFlow, +p: QPhase) -> QPhase:
  match f:
    case FlowPayslip{}:
      match p:
        case PhDetail{}:
          PhDate{}
        case PhDate{}:
          PhDone{}
        case _:
          p
    case FlowBank{}:
      match p:
        case PhAmount{}:
          PhDate{}
        case PhDate{}:
          PhBankAcct{}
        case PhBankAcct{}:
          PhQueued{}
        case PhConfirm{}:
          PhQueued{}
        case _:
          p
    case FlowScreenshot{}:
      match p:
        case PhAmount{}:
          PhConfirm{}
        case PhConfirm{}:
          PhDone{}
        case _:
          p
    case FlowFacts{}:
      match p:
        case PhDate{}:
          PhMerchant{}
        case PhMerchant{}:
          PhCategory{}
        case PhCategory{}:
          PhDone{}
        case _:
          p
    case FlowCycle{}:
      match p:
        case PhDetail{}:
          PhCycAcct{}
        case PhCycAcct{}:
          PhCycAmt{}
        case PhCycAmt{}:
          PhDone{}
        case _:
          p
    case FlowEvidence{}:
      match p:
        case PhDetail{}:
          PhConfirm{}
        case PhConfirm{}:
          PhDone{}
        case _:
          p

def reach0(+f: QFlow, +p: QPhase) -> Bool:
  terminal_phase(p)

def reach1(+f: QFlow, +p: QPhase) -> Bool:
  match p:
    case PhDone{}:
      True{}
    case PhQueued{}:
      True{}
    case _:
      reach0(f, flow_next(f, p))

def reach2(+f: QFlow, +p: QPhase) -> Bool:
  match p:
    case PhDone{}:
      True{}
    case PhQueued{}:
      True{}
    case _:
      reach1(f, flow_next(f, p))

def reach3(+f: QFlow, +p: QPhase) -> Bool:
  match p:
    case PhDone{}:
      True{}
    case PhQueued{}:
      True{}
    case _:
      reach2(f, flow_next(f, p))

def reach4(+f: QFlow, +p: QPhase) -> Bool:
  match p:
    case PhDone{}:
      True{}
    case PhQueued{}:
      True{}
    case _:
      reach3(f, flow_next(f, p))

def every_state_reaches_terminal(+f: QFlow, +p: QPhase) -> Bool:
  implies(reachable(f, p), reach4(f, p))

def flow_step_progresses(+f: QFlow, +p: QPhase) -> Bool:
  implies(reachable(f, p), Bool.or(terminal_phase(p), Nat.is_lt(phase_rank_q(p), phase_rank_q(flow_next(f, p)))))

def flow_stays_reachable(+f: QFlow, +p: QPhase) -> Bool:
  implies(reachable(f, p), reachable(f, flow_next(f, p)))

type GRes is Data:
  GRes1{}
  GRes2{}
  GRes3{}
  GRes4{}

type GHeld is Data:
  GHeld0{}
  GHeld1{}
  GHeld2{}
  GHeld3{}
  GHeld4{}

type GPhase is Data:
  GOpen{}
  GClosed{}

type GAl is Data:
  GAl{r: GRes, n: GHeld, ph: GPhase}

type GEv is Data:
  GTake{}
  GFill{}

def gres_nat(r: GRes) -> Nat:
  match r:
    case GRes1{}:
      1n
    case GRes2{}:
      2n
    case GRes3{}:
      3n
    case GRes4{}:
      4n

def gheld_nat(n: GHeld) -> Nat:
  match n:
    case GHeld0{}:
      0n
    case GHeld1{}:
      1n
    case GHeld2{}:
      2n
    case GHeld3{}:
      3n
    case GHeld4{}:
      4n

def gheld_add1(n: GHeld) -> GHeld:
  match n:
    case GHeld0{}:
      GHeld1{}
    case GHeld1{}:
      GHeld2{}
    case GHeld2{}:
      GHeld3{}
    case GHeld3{}:
      GHeld4{}
    case GHeld4{}:
      GHeld4{}

def gtotal(+al: GAl) -> Nat:
  match al:
    case GAl{r, n, ph}:
      gheld_nat(n)

def grem(+al: GAl) -> Nat:
  match al:
    case GAl{r, n, ph}:
      Nat.sub(gres_nat(r), gheld_nat(n))

def gis_open(+al: GAl) -> Bool:
  match al:
    case GAl{r, n, ph}:
      match ph:
        case GOpen{}:
          True{}
        case GClosed{}:
          False{}

def gtake_ok(+al: GAl) -> Bool:
  match al:
    case GAl{r, n, ph}:
      match ph:
        case GOpen{}:
          Nat.is_lt(gheld_nat(n), gres_nat(r))
        case GClosed{}:
          False{}

def gfill_ok(+al: GAl) -> Bool:
  match al:
    case GAl{r, n, ph}:
      match ph:
        case GOpen{}:
          Nat.is_eq(Nat.sub(gres_nat(r), gheld_nat(n)), 1n)
        case GClosed{}:
          False{}

def gtake_phase(eq: Bool, r: GRes, n: GHeld, ph: GPhase) -> GAl:
  match eq:
    case True{}:
      GAl{r, n, GClosed{}}
    case False{}:
      GAl{r, n, GOpen{}}

def gtake_if(ok: Bool, al: GAl) -> GAl:
  match ok:
    case False{}:
      al
    case True{}:
      match al:
        case GAl{+r, +n, +ph}:
          gtake_phase(Nat.is_eq(gheld_nat(gheld_add1(n)), gres_nat(r)), r, gheld_add1(n), ph)

def gtake(+al: GAl) -> GAl:
  gtake_if(gtake_ok(al), al)

def gfill_if(ok: Bool, al: GAl) -> GAl:
  match ok:
    case False{}:
      al
    case True{}:
      match al:
        case GAl{r, n, ph}:
          GAl{r, gheld_add1(n), GClosed{}}

def gfill(+al: GAl) -> GAl:
  gfill_if(gfill_ok(al), al)

def gstep(+al: GAl, +e: GEv) -> GAl:
  match e:
    case GTake{}:
      gtake(al)
    case GFill{}:
      gfill(al)

def gclosed_exact(+al: GAl) -> Bool:
  match al:
    case GAl{r, n, ph}:
      match ph:
        case GClosed{}:
          Nat.is_eq(gheld_nat(n), gres_nat(r))
        case GOpen{}:
          True{}

def gwithin(+al: GAl) -> Bool:
  match al:
    case GAl{r, n, ph}:
      Nat.is_le(gheld_nat(n), gres_nat(r))

def gprogress(+al: GAl) -> Bool:
  match al:
    case GAl{r, n, ph}:
      match ph:
        case GClosed{}:
          True{}
        case GOpen{}:
          Nat.is_lt(gheld_nat(n), gres_nat(r))

def ginv(+al: GAl) -> Bool:
  Bool.and(gwithin(al), Bool.and(gclosed_exact(al), gprogress(al)))

def gtake_keeps_inv(+al: GAl) -> Bool:
  implies(ginv(al), ginv(gstep(al, GTake{})))

def gfill_keeps_inv(+al: GAl) -> Bool:
  implies(ginv(al), ginv(gstep(al, GFill{})))

def gtake_positive(+al: GAl) -> Bool:
  implies(Bool.and(ginv(al), gtake_ok(al)), Nat.is_lt(gtotal(al), gtotal(gstep(al, GTake{}))))

def gfill_exact(+al: GAl) -> Bool:
  implies(Bool.and(ginv(al), gfill_ok(al)), gclosed_exact(gstep(al, GFill{})))

def glive_progress(+al: GAl) -> Bool:
  implies(ginv(al), Bool.or(Bool.not(gis_open(al)), Bool.or(gtake_ok(al), gfill_ok(al))))

def gclosed_absorbs(+al: GAl) -> Bool:
  match al:
    case GAl{r, n, ph}:
      match ph:
        case GClosed{}:
          Bool.and(Nat.is_eq(gtotal(gstep(al, GTake{})), gtotal(al)), Nat.is_eq(gtotal(gstep(al, GFill{})), gtotal(al)))
        case GOpen{}:
          True{}

def gs0(+al: GAl) -> GAl:
  al

def gs1(+al: GAl) -> GAl:
  gstep(gs0(al), GTake{})

def gs2(+al: GAl) -> GAl:
  gstep(gs1(al), GTake{})

def gs3(+al: GAl) -> GAl:
  gstep(gs2(al), GTake{})

def gs4(+al: GAl) -> GAl:
  gstep(gs3(al), GTake{})

def gsettles(+al: GAl) -> Bool:
  implies(ginv(al), gclosed_exact(gs4(al)))

def gall_states_ok(+al: GAl) -> Bool:
  Bool.and(gtake_keeps_inv(al), Bool.and(gfill_keeps_inv(al), Bool.and(gtake_positive(al), Bool.and(gfill_exact(al), Bool.and(glive_progress(al), Bool.and(gclosed_absorbs(al), gsettles(al)))))))
