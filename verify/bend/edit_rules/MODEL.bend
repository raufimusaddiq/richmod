import Base

type St is Data:
  StConfirmed{}
  StReview{}
  StVoided{}

type TKind is Data:
  KKIncome{}
  KKExpense{}
  KKTransfer{}
  KKRefund{}
  KKUnclassified{}

type Flag is Data:
  FNo{}
  FYes{}

type Evidence is Data:
  EvHand{}
  EvForeign{}

type Reason is Data:
  RNone{}
  RNotConfirmed{}
  RTransfer{}
  RType{}
  RSalary{}
  RMerged{}
  RSource{}

type Tx is Data:
  Tx{st: St, kind: TKind, wealth: Flag, salary: Flag, merge: Flag, ev: Evidence}

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def is_reason(r: Reason) -> Bool:
  match r:
    case RNone{}:
      True{}
    case RNotConfirmed{}:
      True{}
    case RTransfer{}:
      True{}
    case RType{}:
      True{}
    case RSalary{}:
      True{}
    case RMerged{}:
      True{}
    case RSource{}:
      True{}

def flag_no(f: Flag) -> Bool:
  match f:
    case FNo{}:
      True{}
    case FYes{}:
      False{}

def flag_yes(f: Flag) -> Bool:
  match f:
    case FNo{}:
      False{}
    case FYes{}:
      True{}

def n_flag(f: Flag) -> Nat:
  match f:
    case FNo{}:
      0n
    case FYes{}:
      1n

def n_st(s: St) -> Nat:
  match s:
    case StConfirmed{}:
      0n
    case StReview{}:
      1n
    case StVoided{}:
      2n

def n_kind(k: TKind) -> Nat:
  match k:
    case KKIncome{}:
      0n
    case KKExpense{}:
      1n
    case KKTransfer{}:
      2n
    case KKRefund{}:
      3n
    case KKUnclassified{}:
      4n

def n_reason(r: Reason) -> Nat:
  match r:
    case RNone{}:
      0n
    case RNotConfirmed{}:
      1n
    case RTransfer{}:
      2n
    case RType{}:
      3n
    case RSalary{}:
      4n
    case RMerged{}:
      5n
    case RSource{}:
      6n

def reason_eq(a: Reason, b: Reason) -> Bool:
  Nat.is_eq(n_reason(a), n_reason(b))

def after_kind(salary: Flag, merge: Flag, ev: Evidence) -> Reason:
  match salary:
    case FYes{}:
      RSalary{}
    case FNo{}:
      match merge:
        case FYes{}:
          RMerged{}
        case FNo{}:
          match ev:
            case EvHand{}:
              RNone{}
            case EvForeign{}:
              RSource{}

def lock(t: Tx) -> Reason:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      match st:
        case StConfirmed{}:
          match kind:
            case KKTransfer{}:
              RTransfer{}
            case KKIncome{}:
              match wealth:
                case FYes{}:
                  RTransfer{}
                case FNo{}:
                  after_kind(salary, merge, ev)
            case KKExpense{}:
              match wealth:
                case FYes{}:
                  RTransfer{}
                case FNo{}:
                  after_kind(salary, merge, ev)
            case KKRefund{}:
              match wealth:
                case FYes{}:
                  RTransfer{}
                case FNo{}:
                  RType{}
            case KKUnclassified{}:
              match wealth:
                case FYes{}:
                  RTransfer{}
                case FNo{}:
                  RType{}
        case StReview{}:
          RNotConfirmed{}
        case StVoided{}:
          RNotConfirmed{}

def editable(t: Tx) -> Bool:
  reason_eq(lock(t), RNone{})

def kind_editable(k: TKind) -> Bool:
  match k:
    case KKIncome{}:
      True{}
    case KKExpense{}:
      True{}
    case KKTransfer{}:
      False{}
    case KKRefund{}:
      False{}
    case KKUnclassified{}:
      False{}

def ev_hand(e: Evidence) -> Bool:
  match e:
    case EvHand{}:
      True{}
    case EvForeign{}:
      False{}

def all_ok(t: Tx) -> Bool:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      match st:
        case StConfirmed{}:
          Bool.and(kind_editable(kind), Bool.and(flag_no(wealth), Bool.and(flag_no(salary), Bool.and(flag_no(merge), ev_hand(ev)))))
        case StReview{}:
          False{}
        case StVoided{}:
          False{}

type Ago is Data:
  Ag401{}
  Ag400{}
  Ag399{}
  Ag2{}
  Ag1{}
  Ag0{}

def ago_days(a: Ago) -> Nat:
  match a:
    case Ag401{}:
      401n
    case Ag400{}:
      400n
    case Ag399{}:
      399n
    case Ag2{}:
      2n
    case Ag1{}:
      1n
    case Ag0{}:
      0n

def domain_accept(a: Ago, f: Flag) -> Bool:
  Bool.and(flag_no(f), Nat.is_le(ago_days(a), 400n))

def web_refuses(a: Ago, f: Flag) -> Bool:
  Bool.or(flag_yes(f), Nat.is_lt(400n, ago_days(a)))

def web_accept(a: Ago, f: Flag) -> Bool:
  Bool.not(web_refuses(a, f))

def ubah_refuses(a: Ago, f: Flag) -> Bool:
  Bool.or(flag_yes(f), Nat.is_lt(400n, ago_days(a)))

def ubah_accept(a: Ago, f: Flag) -> Bool:
  Bool.not(ubah_refuses(a, f))

def assistant_accept(a: Ago, f: Flag) -> Bool:
  domain_accept(a, f)

type Amt is Data:
  Am5{}
  Am9{}

type DayV is Data:
  DvToday{}
  DvYesterday{}

type DescV is Data:
  DeA{}
  DeB{}

type MerV is Data:
  MeA{}
  MeB{}

type CatV is Data:
  CaA{}
  CaB{}

type AcctV is Data:
  AcA{}
  AcB{}

type CpV is Data:
  CpA{}
  CpB{}

type Facts is Data:
  Facts{amt: Amt, day: DayV, desc: DescV, mer: MerV, cat: CatV, acct: AcctV, cp: CpV}

type Lock is Data:
  LFree{}
  LLocked{}

type Tok is Data:
  T0{}

type Ver is Data:
  V0{}
  VStale{}

type Cnt is Data:
  C0{}
  C1{}
  C2{}

type Wtx is Data:
  Wtx{st: St, kind: TKind, lock: Lock, f: Facts}

type World is Data:
  World{tx: Wtx, ver: Ver, audits: Cnt, created: Cnt}

type EditEv is Data:
  EAmount{n: Amt, t: Tok}
  EDate{d: DayV, t: Tok}
  EDesc{d: DescV, t: Tok}
  EMerchant{m: MerV, t: Tok}
  ECategory{c: CatV, t: Tok}
  EAccount{a: AcctV, t: Tok}

def n_amt(a: Amt) -> Nat:
  match a:
    case Am5{}:
      5n
    case Am9{}:
      9n

def n_day(d: DayV) -> Nat:
  match d:
    case DvToday{}:
      0n
    case DvYesterday{}:
      1n

def n_desc(d: DescV) -> Nat:
  match d:
    case DeA{}:
      0n
    case DeB{}:
      1n

def n_mer(m: MerV) -> Nat:
  match m:
    case MeA{}:
      0n
    case MeB{}:
      1n

def n_cat(c: CatV) -> Nat:
  match c:
    case CaA{}:
      0n
    case CaB{}:
      1n

def n_acct(a: AcctV) -> Nat:
  match a:
    case AcA{}:
      0n
    case AcB{}:
      1n

def n_cp(c: CpV) -> Nat:
  match c:
    case CpA{}:
      0n
    case CpB{}:
      1n

def n_tok(t: Tok) -> Nat:
  match t:
    case T0{}:
      0n

def n_ver(v: Ver) -> Nat:
  match v:
    case V0{}:
      0n
    case VStale{}:
      1n

def n_cnt(c: Cnt) -> Nat:
  match c:
    case C0{}:
      0n
    case C1{}:
      1n
    case C2{}:
      2n

def next_cnt(c: Cnt) -> Cnt:
  match c:
    case C0{}:
      C1{}
    case C1{}:
      C2{}
    case C2{}:
      C2{}

def next_ver(v: Ver) -> Ver:
  match v:
    case V0{}:
      VStale{}
    case VStale{}:
      VStale{}

def tok_ok(t: Tok, v: Ver) -> Bool:
  match t:
    case T0{}:
      match v:
        case V0{}:
          True{}
        case VStale{}:
          False{}

def status_conf(s: St) -> Bool:
  match s:
    case StConfirmed{}:
      True{}
    case StReview{}:
      False{}
    case StVoided{}:
      False{}

def kind_ie(k: TKind) -> Bool:
  match k:
    case KKIncome{}:
      True{}
    case KKExpense{}:
      True{}
    case KKTransfer{}:
      False{}
    case KKRefund{}:
      False{}
    case KKUnclassified{}:
      False{}

def kind_transfer(k: TKind) -> Bool:
  match k:
    case KKIncome{}:
      False{}
    case KKExpense{}:
      False{}
    case KKTransfer{}:
      True{}
    case KKRefund{}:
      False{}
    case KKUnclassified{}:
      False{}

def lock_free(l: Lock) -> Bool:
  match l:
    case LFree{}:
      True{}
    case LLocked{}:
      False{}

def f_amt(f: Facts) -> Amt:
  match f:
    case Facts{a, d, s, m, c, t, p}:
      a

def f_day(f: Facts) -> DayV:
  match f:
    case Facts{a, d, s, m, c, t, p}:
      d

def f_desc(f: Facts) -> DescV:
  match f:
    case Facts{a, d, s, m, c, t, p}:
      s

def f_mer(f: Facts) -> MerV:
  match f:
    case Facts{a, d, s, m, c, t, p}:
      m

def f_cat(f: Facts) -> CatV:
  match f:
    case Facts{a, d, s, m, c, t, p}:
      c

def f_acct(f: Facts) -> AcctV:
  match f:
    case Facts{a, d, s, m, c, t, p}:
      t

def f_cp(f: Facts) -> CpV:
  match f:
    case Facts{a, d, s, m, c, t, p}:
      p

def wrote_amt(st: St, kind: TKind, lock: Lock, v: Ver, t: Tok, n: Amt, cur: Amt) -> Bool:
  Bool.and(Bool.and(status_conf(st), Bool.and(kind_ie(kind), Bool.and(lock_free(lock), tok_ok(t, v)))), Bool.not(Nat.is_eq(n_amt(n), n_amt(cur))))

def wrote_day(st: St, kind: TKind, lock: Lock, v: Ver, t: Tok, d: DayV, cur: DayV) -> Bool:
  Bool.and(Bool.and(status_conf(st), Bool.and(kind_ie(kind), Bool.and(lock_free(lock), tok_ok(t, v)))), Bool.not(Nat.is_eq(n_day(d), n_day(cur))))

def wrote_desc(st: St, v: Ver, t: Tok, d: DescV, cur: DescV) -> Bool:
  Bool.and(Bool.and(status_conf(st), tok_ok(t, v)), Bool.not(Nat.is_eq(n_desc(d), n_desc(cur))))

def wrote_mer(st: St, kind: TKind, v: Ver, t: Tok, m: MerV, cur: MerV) -> Bool:
  Bool.and(Bool.and(status_conf(st), Bool.and(Bool.not(kind_transfer(kind)), tok_ok(t, v))), Bool.not(Nat.is_eq(n_mer(m), n_mer(cur))))

def wrote_cat(st: St, kind: TKind, v: Ver, t: Tok, c: CatV, cur: CatV) -> Bool:
  Bool.and(Bool.and(status_conf(st), Bool.and(Bool.not(kind_transfer(kind)), tok_ok(t, v))), Bool.not(Nat.is_eq(n_cat(c), n_cat(cur))))

def wrote_acct(st: St, kind: TKind, v: Ver, t: Tok, a: AcctV, cur: AcctV) -> Bool:
  Bool.and(Bool.and(status_conf(st), Bool.and(Bool.not(kind_transfer(kind)), tok_ok(t, v))), Bool.not(Nat.is_eq(n_acct(a), n_acct(cur))))

def ev_wrote(st: St, kind: TKind, lock: Lock, v: Ver, f: Facts, e: EditEv) -> Bool:
  match e:
    case EAmount{+n, +t}:
      wrote_amt(st, kind, lock, v, t, n, f_amt(f))
    case EDate{+d, +t}:
      wrote_day(st, kind, lock, v, t, d, f_day(f))
    case EDesc{+d, +t}:
      wrote_desc(st, v, t, d, f_desc(f))
    case EMerchant{+m, +t}:
      wrote_mer(st, kind, v, t, m, f_mer(f))
    case ECategory{+c, +t}:
      wrote_cat(st, kind, v, t, c, f_cat(f))
    case EAccount{+a, +t}:
      wrote_acct(st, kind, v, t, a, f_acct(f))

def wrote(w: World, e: EditEv) -> Bool:
  match w:
    case World{tx, ver, audits, created}:
      match tx:
        case Wtx{st, kind, lock, f}:
          ev_wrote(st, kind, lock, ver, f, e)

def changed(w: World, e: EditEv) -> Bool:
  match w:
    case World{tx, ver, audits, created}:
      match tx:
        case Wtx{st, kind, lock, f}:
          match e:
            case EAmount{+n, +t}:
              Bool.not(Nat.is_eq(n_amt(n), n_amt(f_amt(f))))
            case EDate{+d, +t}:
              Bool.not(Nat.is_eq(n_day(d), n_day(f_day(f))))
            case EDesc{+d, +t}:
              Bool.not(Nat.is_eq(n_desc(d), n_desc(f_desc(f))))
            case EMerchant{+m, +t}:
              Bool.not(Nat.is_eq(n_mer(m), n_mer(f_mer(f))))
            case ECategory{+c, +t}:
              Bool.not(Nat.is_eq(n_cat(c), n_cat(f_cat(f))))
            case EAccount{+a, +t}:
              Bool.not(Nat.is_eq(n_acct(a), n_acct(f_acct(f))))

def branch_w(+on: World, b: Bool, off: World) -> World:
  match b:
    case True{}:
      on
    case False{}:
      off

def pick_amt(b: Bool, n: Amt, cur: Amt) -> Amt:
  match b:
    case True{}:
      n
    case False{}:
      cur

def pick_day(b: Bool, d: DayV, cur: DayV) -> DayV:
  match b:
    case True{}:
      d
    case False{}:
      cur

def pick_desc(b: Bool, d: DescV, cur: DescV) -> DescV:
  match b:
    case True{}:
      d
    case False{}:
      cur

def pick_mer(b: Bool, m: MerV, cur: MerV) -> MerV:
  match b:
    case True{}:
      m
    case False{}:
      cur

def pick_cat(b: Bool, c: CatV, cur: CatV) -> CatV:
  match b:
    case True{}:
      c
    case False{}:
      cur

def pick_acct(b: Bool, a: AcctV, cur: AcctV) -> AcctV:
  match b:
    case True{}:
      a
    case False{}:
      cur

def bump_ver(b: Bool, v: Ver) -> Ver:
  match b:
    case True{}:
      next_ver(v)
    case False{}:
      v

def bump_audit(b: Bool, c: Cnt) -> Cnt:
  match b:
    case True{}:
      next_cnt(c)
    case False{}:
      c

def step(w: World, e: EditEv) -> World:
  match w:
    case World{+tx, +ver, +audits, +created}:
      match tx:
        case Wtx{+st, +kind, +lock, +f}:
          match f:
            case Facts{+amt, +day, +desc, +mer, +cat, +acct, +cp}:
              match e:
                case EAmount{+n, +t}:
                  branch_w(World{Wtx{st, kind, lock, Facts{pick_amt(wrote_amt(st, kind, lock, ver, t, n, amt), n, amt), day, desc, mer, cat, acct, cp}}, bump_ver(wrote_amt(st, kind, lock, ver, t, n, amt), ver), bump_audit(wrote_amt(st, kind, lock, ver, t, n, amt), audits), created}, wrote_amt(st, kind, lock, ver, t, n, amt), World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, cat, acct, cp}}, ver, audits, created})
                case EDate{+d, +t}:
                  branch_w(World{Wtx{st, kind, lock, Facts{amt, pick_day(wrote_day(st, kind, lock, ver, t, d, day), d, day), desc, mer, cat, acct, cp}}, bump_ver(wrote_day(st, kind, lock, ver, t, d, day), ver), bump_audit(wrote_day(st, kind, lock, ver, t, d, day), audits), created}, wrote_day(st, kind, lock, ver, t, d, day), World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, cat, acct, cp}}, ver, audits, created})
                case EDesc{+d, +t}:
                  branch_w(World{Wtx{st, kind, lock, Facts{amt, day, pick_desc(wrote_desc(st, ver, t, d, desc), d, desc), mer, cat, acct, cp}}, bump_ver(wrote_desc(st, ver, t, d, desc), ver), bump_audit(wrote_desc(st, ver, t, d, desc), audits), created}, wrote_desc(st, ver, t, d, desc), World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, cat, acct, cp}}, ver, audits, created})
                case EMerchant{+m, +t}:
                  branch_w(World{Wtx{st, kind, lock, Facts{amt, day, desc, pick_mer(wrote_mer(st, kind, ver, t, m, mer), m, mer), cat, acct, cp}}, bump_ver(wrote_mer(st, kind, ver, t, m, mer), ver), bump_audit(wrote_mer(st, kind, ver, t, m, mer), audits), created}, wrote_mer(st, kind, ver, t, m, mer), World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, cat, acct, cp}}, ver, audits, created})
                case ECategory{+c, +t}:
                  branch_w(World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, pick_cat(wrote_cat(st, kind, ver, t, c, cat), c, cat), acct, cp}}, bump_ver(wrote_cat(st, kind, ver, t, c, cat), ver), bump_audit(wrote_cat(st, kind, ver, t, c, cat), audits), created}, wrote_cat(st, kind, ver, t, c, cat), World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, cat, acct, cp}}, ver, audits, created})
                case EAccount{+a, +t}:
                  branch_w(World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, cat, pick_acct(wrote_acct(st, kind, ver, t, a, acct), a, acct), cp}}, bump_ver(wrote_acct(st, kind, ver, t, a, acct), ver), bump_audit(wrote_acct(st, kind, ver, t, a, acct), audits), created}, wrote_acct(st, kind, ver, t, a, acct), World{Wtx{st, kind, lock, Facts{amt, day, desc, mer, cat, acct, cp}}, ver, audits, created})

def reissue(e: EditEv) -> EditEv:
  match e:
    case EAmount{+n, +t}:
      EAmount{n, t}
    case EDate{+d, +t}:
      EDate{d, t}
    case EDesc{+d, +t}:
      EDesc{d, t}
    case EMerchant{+m, +t}:
      EMerchant{m, t}
    case ECategory{+c, +t}:
      ECategory{c, t}
    case EAccount{+a, +t}:
      EAccount{a, t}

def w_st(w: World) -> St:
  match w:
    case World{tx, ver, audits, created}:
      match tx:
        case Wtx{st, kind, lock, f}:
          st

def w_kind(w: World) -> TKind:
  match w:
    case World{tx, ver, audits, created}:
      match tx:
        case Wtx{st, kind, lock, f}:
          kind

def w_facts(w: World) -> Facts:
  match w:
    case World{tx, ver, audits, created}:
      match tx:
        case Wtx{st, kind, lock, f}:
          f

def w_ver(w: World) -> Ver:
  match w:
    case World{tx, ver, audits, created}:
      ver

def w_audits(w: World) -> Cnt:
  match w:
    case World{tx, ver, audits, created}:
      audits

def w_created(w: World) -> Cnt:
  match w:
    case World{tx, ver, audits, created}:
      created

def fact_amount_kept(+w: World, +e: EditEv) -> Bool:
  Nat.is_eq(n_amt(f_amt(w_facts(step(w, e)))), n_amt(f_amt(w_facts(w))))

def fact_day_kept(+w: World, +e: EditEv) -> Bool:
  Nat.is_eq(n_day(f_day(w_facts(step(w, e)))), n_day(f_day(w_facts(w))))

def fact_account_kept(+w: World, +e: EditEv) -> Bool:
  Nat.is_eq(n_acct(f_acct(w_facts(step(w, e)))), n_acct(f_acct(w_facts(w))))

def fact_category_kept(+w: World, +e: EditEv) -> Bool:
  Nat.is_eq(n_cat(f_cat(w_facts(step(w, e)))), n_cat(f_cat(w_facts(w))))

def fact_merchant_kept(+w: World, +e: EditEv) -> Bool:
  Nat.is_eq(n_mer(f_mer(w_facts(step(w, e)))), n_mer(f_mer(w_facts(w))))

def fact_counterparty_kept(+w: World, +e: EditEv) -> Bool:
  Nat.is_eq(n_cp(f_cp(w_facts(step(w, e)))), n_cp(f_cp(w_facts(w))))

def transfer_untouched(+w: World, +e: EditEv) -> Bool:
  Bool.or(Bool.not(kind_transfer(w_kind(w))), Bool.and(fact_account_kept(w, e), Bool.and(fact_category_kept(w, e), fact_merchant_kept(w, e))))

def merchant_sets_name(+w: World, +e: EditEv) -> Bool:
  match e:
    case EMerchant{+m, +t}:
      Bool.or(Bool.not(wrote(w, e)), Nat.is_eq(n_mer(f_mer(w_facts(step(w, e)))), n_mer(m)))
    case EAmount{+n, +t}:
      True{}
    case EDate{+d, +t}:
      True{}
    case EDesc{+d, +t}:
      True{}
    case ECategory{+c, +t}:
      True{}
    case EAccount{+a, +t}:
      True{}

type UbPh is Data:
  UbBefore{}
  UbAt{}
  UbAfter{}

type UbEv is Data:
  UbTap{}
  UbText{}
  UbExpire{}
  UbAdvance{}

type Ub is Data:
  Ub{ph: UbPh, closed: Flag, edits: Cnt, until: Cnt}

def phase_rank(p: UbPh) -> Nat:
  match p:
    case UbBefore{}:
      0n
    case UbAt{}:
      1n
    case UbAfter{}:
      2n

def advance_ph(p: UbPh) -> UbPh:
  match p:
    case UbBefore{}:
      UbAt{}
    case UbAt{}:
      UbAfter{}
    case UbAfter{}:
      UbAfter{}

def ub_tap(ph: UbPh, closed: Flag, edits: Cnt, until: Cnt) -> Ub:
  match ph:
    case UbBefore{}:
      match closed:
        case FYes{}:
          Ub{ph, closed, edits, until}
        case FNo{}:
          Ub{ph, closed, next_cnt(edits), until}
    case UbAt{}:
      Ub{ph, FYes{}, edits, until}
    case UbAfter{}:
      Ub{ph, FYes{}, edits, until}

def ub_text(ph: UbPh, closed: Flag, edits: Cnt, until: Cnt) -> Ub:
  match ph:
    case UbBefore{}:
      match closed:
        case FYes{}:
          Ub{ph, closed, edits, until}
        case FNo{}:
          Ub{ph, closed, next_cnt(edits), until}
    case UbAt{}:
      Ub{ph, closed, edits, until}
    case UbAfter{}:
      Ub{ph, closed, edits, until}

def ub_step(u: Ub, e: UbEv) -> Ub:
  match u:
    case Ub{ph, closed, edits, until}:
      match e:
        case UbAdvance{}:
          Ub{advance_ph(ph), closed, edits, until}
        case UbExpire{}:
          Ub{ph, FYes{}, edits, until}
        case UbTap{}:
          ub_tap(ph, closed, edits, until)
        case UbText{}:
          ub_text(ph, closed, edits, until)

def ub_phase(u: Ub) -> UbPh:
  match u:
    case Ub{ph, closed, edits, until}:
      ph

def ub_closed(u: Ub) -> Flag:
  match u:
    case Ub{ph, closed, edits, until}:
      closed

def ub_edits(u: Ub) -> Cnt:
  match u:
    case Ub{ph, closed, edits, until}:
      edits

def ub_until(u: Ub) -> Cnt:
  match u:
    case Ub{ph, closed, edits, until}:
      until

def ub_open_before(+u: Ub) -> Bool:
  Bool.and(flag_no(ub_closed(u)), Nat.is_eq(phase_rank(ub_phase(u)), 0n))

def ub_edited(+u: Ub, e: UbEv) -> Bool:
  match e:
    case UbTap{}:
      Bool.not(Nat.is_eq(n_cnt(ub_edits(ub_step(u, e))), n_cnt(ub_edits(u))))
    case UbText{}:
      Bool.not(Nat.is_eq(n_cnt(ub_edits(ub_step(u, e))), n_cnt(ub_edits(u))))
    case UbExpire{}:
      False{}
    case UbAdvance{}:
      False{}

def ub_edit_exact(+u: Ub, +e: UbEv) -> Bool:
  Bool.or(Bool.not(ub_edited(u, e)), ub_open_before(u))

def ub_closed_absorbs(+u: Ub, +e: UbEv) -> Bool:
  Bool.or(flag_no(ub_closed(u)), Bool.and(Bool.not(ub_edited(u, e)), flag_yes(ub_closed(ub_step(u, e)))))

def ub_until_kept(+u: Ub, +e: UbEv) -> Bool:
  Nat.is_eq(n_cnt(ub_until(ub_step(u, e))), n_cnt(ub_until(u)))

def ub_tap_closes(+u: Ub, +e: UbEv) -> Bool:
  match e:
    case UbTap{}:
      Bool.or(Bool.not(Bool.and(flag_no(ub_closed(u)), Bool.not(Nat.is_eq(phase_rank(ub_phase(u)), 0n)))), flag_yes(ub_closed(ub_step(u, e))))
    case UbText{}:
      True{}
    case UbExpire{}:
      True{}
    case UbAdvance{}:
      True{}

def ub_text_keeps_closed(+u: Ub, +e: UbEv) -> Bool:
  match e:
    case UbText{}:
      Nat.is_eq(n_flag(ub_closed(ub_step(u, e))), n_flag(ub_closed(u)))
    case UbTap{}:
      True{}
    case UbExpire{}:
      True{}
    case UbAdvance{}:
      True{}

def tx_st(t: Tx) -> St:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      st

def tx_kind(t: Tx) -> TKind:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      kind

def tx_wealth(t: Tx) -> Flag:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      wealth

def tx_salary(t: Tx) -> Flag:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      salary

def tx_merge(t: Tx) -> Flag:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      merge

def tx_ev(t: Tx) -> Evidence:
  match t:
    case Tx{st, kind, wealth, salary, merge, ev}:
      ev

def n_ev(e: Evidence) -> Nat:
  match e:
    case EvHand{}:
      0n
    case EvForeign{}:
      1n
