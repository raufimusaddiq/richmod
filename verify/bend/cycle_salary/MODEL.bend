import Base

type TxKind is Data:
  KIncome{}
  KExpense{}
  KRefund{}
  KSavings{}
  KInvestment{}
  KAssetPurchase{}
  KDebtPrincipal{}
  KInternalTransfer{}
  KAdjustment{}
  KUnclassified{}

type TxStatus is Data:
  SConfirmed{}
  SVoided{}
  SNeedsReview{}
  SPending{}

type TxPhase is Data:
  PBeforeStart{}
  POnStart{}
  PInside{}
  POnEnd{}
  PAfterEnd{}

type Tx is Data:
  Tx{kind: TxKind, status: TxStatus, phase: TxPhase, amount: Nat}

type Money is Data:
  Money{neg: Bool, mag: Nat}

type Bs is Data:
  Bs{income: Nat, expenseOut: Nat, refundIn: Nat, savings: Nat}

type SrcTag is Data:
  SrcA{}
  SrcB{}

type TxTag is Data:
  TxOld{}
  TxNew{}

type EvTag is Data:
  EvNone{}
  EvVoided{tx: TxTag}
  EvConfirmed{tx: TxTag}

type ItemTag is Data:
  ItemOpen{}
  ItemResolved{}

type JobTag is Data:
  JobNone{}
  JobPending{}
  JobDone{superseded: Bool}

type CaseTag is Data:
  CaseAbsent{}
  CasePresent{window: Nat, item: ItemTag}

type CycleCase is Data:
  CycleCase{bound: Bool, item: ItemTag, window: Nat}

type SalaryWorld is Data:
  SalaryWorld{primary: SrcTag, hasA: Bool, hasB: Bool, a: EvTag, b: EvTag}

def zero() -> Bs:
  Bs{0n, 0n, 0n, 0n}

def in_window(p: TxPhase) -> Bool:
  match p:
    case POnStart{}:
      True{}
    case PInside{}:
      True{}
    case PBeforeStart{}:
      False{}
    case POnEnd{}:
      False{}
    case PAfterEnd{}:
      False{}

def contributes(s: TxStatus, p: TxPhase) -> Bool:
  match s:
    case SConfirmed{}:
      in_window(p)
    case SVoided{}:
      False{}
    case SNeedsReview{}:
      False{}
    case SPending{}:
      False{}

def income_of(k: TxKind, amount: Nat) -> Nat:
  match k:
    case KIncome{}:
      amount
    case KExpense{}:
      0n
    case KRefund{}:
      0n
    case KSavings{}:
      0n
    case KInvestment{}:
      0n
    case KAssetPurchase{}:
      0n
    case KDebtPrincipal{}:
      0n
    case KInternalTransfer{}:
      0n
    case KAdjustment{}:
      0n
    case KUnclassified{}:
      0n

def expense_of(k: TxKind, amount: Nat) -> Nat:
  match k:
    case KIncome{}:
      0n
    case KExpense{}:
      amount
    case KRefund{}:
      0n
    case KSavings{}:
      0n
    case KInvestment{}:
      0n
    case KAssetPurchase{}:
      0n
    case KDebtPrincipal{}:
      0n
    case KInternalTransfer{}:
      0n
    case KAdjustment{}:
      0n
    case KUnclassified{}:
      0n

def refund_of(k: TxKind, amount: Nat) -> Nat:
  match k:
    case KIncome{}:
      0n
    case KExpense{}:
      0n
    case KRefund{}:
      amount
    case KSavings{}:
      0n
    case KInvestment{}:
      0n
    case KAssetPurchase{}:
      0n
    case KDebtPrincipal{}:
      0n
    case KInternalTransfer{}:
      0n
    case KAdjustment{}:
      0n
    case KUnclassified{}:
      0n

def savings_of(k: TxKind, amount: Nat) -> Nat:
  match k:
    case KIncome{}:
      0n
    case KExpense{}:
      0n
    case KRefund{}:
      0n
    case KSavings{}:
      amount
    case KInvestment{}:
      amount
    case KAssetPurchase{}:
      amount
    case KDebtPrincipal{}:
      0n
    case KInternalTransfer{}:
      0n
    case KAdjustment{}:
      0n
    case KUnclassified{}:
      0n

def add_when(live: Bool, +k: TxKind, +amount: Nat) -> Bs:
  match live:
    case False{}:
      zero()
    case True{}:
      Bs{income_of(k, amount), expense_of(k, amount), refund_of(k, amount), savings_of(k, amount)}

def add_tx(t: Tx) -> Bs:
  match t:
    case Tx{kind, status, phase, amount}:
      add_when(contributes(status, phase), kind, amount)

def merge(a: Bs, b: Bs) -> Bs:
  match a:
    case Bs{ai, ao, ar, as}:
      match b:
        case Bs{bi, bo, br, bs}:
          Bs{Nat.add(ai, bi), Nat.add(ao, bo), Nat.add(ar, br), Nat.add(as, bs)}

def basis(txs: List<&2, Tx>) -> Bs:
  match txs:
    case Nil{}:
      zero()
    case h <> t:
      merge(add_tx(h), basis(t))

def sub_money_when(ge: Bool, hi: Nat, lo: Nat) -> Money:
  match ge:
    case True{}:
      Money{False{}, Nat.sub(hi, lo)}
    case False{}:
      Money{True{}, Nat.sub(lo, hi)}

def sub_money(+hi: Nat, +lo: Nat) -> Money:
  sub_money_when(Nat.is_ge(hi, lo), hi, lo)

def net_expense(b: Bs) -> Money:
  match b:
    case Bs{+income, +expenseOut, +refundIn, +savings}:
      sub_money(expenseOut, refundIn)

def residual(b: Bs) -> Money:
  match b:
    case Bs{+income, +expenseOut, +refundIn, +savings}:
      sub_money(Nat.add(income, refundIn), Nat.add(expenseOut, savings))

def allocation_ok(r: Nat, +a: Nat, +b: Nat, same: Bool) -> Bool:
  match same:
    case True{}:
      False{}
    case False{}:
      Bool.and(Nat.is_gt(a, 0n), Bool.and(Nat.is_gt(b, 0n), Nat.is_eq(Nat.add(a, b), r)))

def allocation_when(ok: Bool, r: Nat) -> Nat:
  match ok:
    case False{}:
      0n
    case True{}:
      r

def allocation_written(+r: Nat, a: Nat, b: Nat, same: Bool, item: ItemTag) -> Nat:
  match item:
    case ItemResolved{}:
      0n
    case ItemOpen{}:
      allocation_when(allocation_ok(r, a, b, same), r)

def primary_count(hasA: Bool, hasB: Bool) -> Nat:
  match hasA:
    case False{}:
      match hasB:
        case False{}:
          0n
        case True{}:
          1n
    case True{}:
      1n

def set_primary(hasA: Bool, hasB: Bool, src: SrcTag) -> Nat:
  match src:
    case SrcA{}:
      primary_count(True{}, hasB)
    case SrcB{}:
      primary_count(hasA, True{})

def record_same_period(ev: EvTag, tx: TxTag) -> EvTag:
  match ev:
    case EvNone{}:
      EvConfirmed{tx}
    case EvVoided{old}:
      EvConfirmed{tx}
    case EvConfirmed{old}:
      EvConfirmed{old}

def event_tx(ev: EvTag) -> TxTag:
  match ev:
    case EvNone{}:
      TxOld{}
    case EvVoided{tx}:
      tx
    case EvConfirmed{tx}:
      tx

def void_event(ev: EvTag) -> EvTag:
  match ev:
    case EvNone{}:
      EvNone{}
    case EvVoided{tx}:
      EvVoided{tx}
    case EvConfirmed{tx}:
      EvVoided{tx}

def void_case(bound: Bool, item: ItemTag) -> ItemTag:
  match bound:
    case False{}:
      item
    case True{}:
      ItemResolved{}

def revision_after(ev: EvTag, current: Nat) -> Nat:
  match ev:
    case EvNone{}:
      current
    case EvVoided{tx}:
      Nat.add(current, 1n)
    case EvConfirmed{tx}:
      current

def enqueue_done(superseded: Bool) -> JobTag:
  match superseded:
    case True{}:
      JobPending{}
    case False{}:
      JobDone{False{}}

def enqueue(job: JobTag) -> JobTag:
  match job:
    case JobNone{}:
      JobPending{}
    case JobPending{}:
      JobPending{}
    case JobDone{superseded}:
      enqueue_done(superseded)

def run_job(job: JobTag, item: ItemTag) -> ItemTag:
  match job:
    case JobNone{}:
      item
    case JobPending{}:
      ItemOpen{}
    case JobDone{superseded}:
      item

def remark_cycle(item: ItemTag, job: JobTag) -> ItemTag:
  run_job(enqueue(job), item)

def remark_case(c: CaseTag, payDate: Nat, job: JobTag) -> CaseTag:
  match c:
    case CaseAbsent{}:
      CaseAbsent{}
    case CasePresent{window, item}:
      CasePresent{payDate, run_job(enqueue(job), item)}

def case_window(c: CaseTag) -> Nat:
  match c:
    case CaseAbsent{}:
      0n
    case CasePresent{window, item}:
      window

def case_item(c: CaseTag) -> ItemTag:
  match c:
    case CaseAbsent{}:
      ItemResolved{}
    case CasePresent{window, item}:
      item

def case_present(c: CaseTag) -> Bool:
  match c:
    case CaseAbsent{}:
      False{}
    case CasePresent{window, item}:
      True{}

def sweep_allowed(revision: Nat, c: CaseTag) -> Bool:
  Bool.or(Nat.is_gt(revision, 0n), Bool.not(case_present(c)))

def sweep_when(allowed: Bool, job: JobTag) -> JobTag:
  match allowed:
    case False{}:
      job
    case True{}:
      enqueue(job)

def sweep(revision: Nat, c: CaseTag, job: JobTag) -> JobTag:
  sweep_when(sweep_allowed(revision, c), job)

def sweep_unguarded(job: JobTag) -> JobTag:
  enqueue(job)
