import Base
import ./MODEL.bend as M

def show_kind(k: M.TxKind) -> String:
  match k:
    case M.KIncome{}:
      "I"
    case M.KExpense{}:
      "E"
    case M.KRefund{}:
      "R"
    case M.KSavings{}:
      "S"
    case M.KInvestment{}:
      "V"
    case M.KAssetPurchase{}:
      "A"
    case M.KDebtPrincipal{}:
      "D"
    case M.KInternalTransfer{}:
      "T"
    case M.KAdjustment{}:
      "J"
    case M.KUnclassified{}:
      "U"

def show_status(s: M.TxStatus) -> String:
  match s:
    case M.SConfirmed{}:
      "C"
    case M.SVoided{}:
      "X"
    case M.SNeedsReview{}:
      "N"
    case M.SPending{}:
      "P"

def show_phase(p: M.TxPhase) -> String:
  match p:
    case M.PBeforeStart{}:
      "B"
    case M.POnStart{}:
      "S"
    case M.PInside{}:
      "I"
    case M.POnEnd{}:
      "E"
    case M.PAfterEnd{}:
      "A"

def show_tx(t: M.Tx) -> String:
  match t:
    case M.Tx{kind, status, phase, amount}:
      show_kind(kind) ++ ":" ++ show_status(status) ++ ":" ++ show_phase(phase) ++ ":" ++ Nat.show(amount)

def show_txs(txs: List<&2, M.Tx>) -> String:
  match txs:
    case Nil{}:
      ""
    case h <> t:
      match t:
        case Nil{}:
          show_tx(h)
        case th <> tt:
          show_tx(h) ++ "," ++ show_txs(th <> tt)

def show_money(m: M.Money) -> String:
  match m:
    case M.Money{neg, mag}:
      match neg:
        case False{}:
          Nat.show(mag)
        case True{}:
          "-" ++ Nat.show(mag)

def show_basis_of(+b: M.Bs, txs: List<&2, M.Tx>) -> String:
  match b:
    case M.Bs{income, expenseOut, refundIn, savings}:
      "basis|" ++ show_txs(txs) ++ "|" ++ Nat.show(income) ++ "," ++ show_money(M.net_expense(b)) ++ "," ++ Nat.show(savings) ++ "," ++ show_money(M.residual(b))

def show_basis(+txs: List<&2, M.Tx>) -> String:
  show_basis_of(M.basis(txs), txs)

def show_same(same: Bool) -> String:
  match same:
    case False{}:
      "0"
    case True{}:
      "1"

def show_item(i: M.ItemTag) -> String:
  match i:
    case M.ItemOpen{}:
      "OPEN"
    case M.ItemResolved{}:
      "RESOLVED"

def alloc_line(+r: Nat, +a: Nat, +b: Nat, +same: Bool, +item: M.ItemTag) -> String:
  "alloc|" ++ Nat.show(r) ++ "|" ++ Nat.show(a) ++ "|" ++ Nat.show(b) ++ "|" ++ show_same(same) ++ "|" ++ show_item(item) ++ "|" ++ Nat.show(M.allocation_written(r, a, b, same, item))

def show_tx_tag(t: M.TxTag) -> String:
  match t:
    case M.TxOld{}:
      "OLD"
    case M.TxNew{}:
      "NEW"

def show_ev(e: M.EvTag) -> String:
  match e:
    case M.EvNone{}:
      "NONE"
    case M.EvVoided{tx}:
      "VOIDED:" ++ show_tx_tag(tx)
    case M.EvConfirmed{tx}:
      "CONFIRMED:" ++ show_tx_tag(tx)

def repoint_line(+ev: M.EvTag, +tx: M.TxTag) -> String:
  "repoint|" ++ show_ev(ev) ++ "|" ++ show_tx_tag(tx) ++ "|" ++ show_ev(M.record_same_period(ev, tx))

def void_line(+bound: Bool, +item: M.ItemTag) -> String:
  "void|" ++ show_same(bound) ++ "|" ++ show_item(item) ++ "|" ++ show_item(M.void_case(bound, item))

def show_job(j: M.JobTag) -> String:
  match j:
    case M.JobNone{}:
      "NONE"
    case M.JobPending{}:
      "PENDING"
    case M.JobDone{superseded}:
      match superseded:
        case False{}:
          "DONE:CURRENT"
        case True{}:
          "DONE:SUPERSEDED"

def remark_line(+item: M.ItemTag, +job: M.JobTag) -> String:
  "remark|" ++ show_item(item) ++ "|" ++ show_job(job) ++ "|" ++ show_item(M.remark_cycle(item, job))

def window_line(+oldWindow: Nat, +payDate: Nat, +item: M.ItemTag, +job: M.JobTag) -> String:
  "window|" ++ Nat.show(oldWindow) ++ "|" ++ Nat.show(payDate) ++ "|" ++ Nat.show(M.case_window(M.remark_case(M.CasePresent{oldWindow, item}, payDate, job))) ++ "|" ++ show_item(M.case_item(M.remark_case(M.CasePresent{oldWindow, item}, payDate, job)))

def show_case(c: M.CaseTag) -> String:
  match c:
    case M.CaseAbsent{}:
      "ABSENT"
    case M.CasePresent{window, item}:
      "PRESENT:" ++ Nat.show(window) ++ ":" ++ show_item(item)

def sweep_line(+revision: Nat, +c: M.CaseTag, +job: M.JobTag) -> String:
  "sweep|" ++ Nat.show(revision) ++ "|" ++ show_case(c) ++ "|" ++ show_job(job) ++ "|" ++ show_job(M.sweep(revision, c, job))

def table() -> String:
  show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 30n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KRefund{}, M.SConfirmed{}, M.PInside{}, 20n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KSavings{}, M.SConfirmed{}, M.PInside{}, 10n}, M.Tx{M.KInvestment{}, M.SConfirmed{}, M.PInside{}, 20n}, M.Tx{M.KAssetPurchase{}, M.SConfirmed{}, M.PInside{}, 30n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KDebtPrincipal{}, M.SConfirmed{}, M.PInside{}, 7n}, M.Tx{M.KInternalTransfer{}, M.SConfirmed{}, M.PInside{}, 11n}, M.Tx{M.KUnclassified{}, M.SConfirmed{}, M.PInside{}, 17n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.POnStart{}, 100n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.POnEnd{}, 100n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PBeforeStart{}, 100n}, M.Tx{M.KIncome{}, M.SConfirmed{}, M.PAfterEnd{}, 100n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SVoided{}, M.PInside{}, 100n}, M.Tx{M.KIncome{}, M.SNeedsReview{}, M.PInside{}, 100n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 30n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 30n}, M.Tx{M.KRefund{}, M.SConfirmed{}, M.PInside{}, 50n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 10n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 40n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.POnEnd{}, 30n}]) ++ "\n"
    ++ show_basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.POnStart{}, 100n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 40n}, M.Tx{M.KSavings{}, M.SConfirmed{}, M.PInside{}, 10n}, M.Tx{M.KRefund{}, M.SConfirmed{}, M.PInside{}, 5n}]) ++ "\n"
    ++ alloc_line(30n, 10n, 20n, False{}, M.ItemOpen{}) ++ "\n"
    ++ alloc_line(30n, 0n, 30n, False{}, M.ItemOpen{}) ++ "\n"
    ++ alloc_line(30n, 10n, 20n, True{}, M.ItemOpen{}) ++ "\n"
    ++ alloc_line(30n, 10n, 30n, False{}, M.ItemOpen{}) ++ "\n"
    ++ alloc_line(30n, 10n, 20n, False{}, M.ItemResolved{}) ++ "\n"
    ++ alloc_line(0n, 0n, 0n, False{}, M.ItemOpen{}) ++ "\n"
    ++ repoint_line(M.EvVoided{M.TxOld{}}, M.TxNew{}) ++ "\n"
    ++ repoint_line(M.EvConfirmed{M.TxOld{}}, M.TxNew{}) ++ "\n"
    ++ repoint_line(M.EvNone{}, M.TxNew{}) ++ "\n"
    ++ void_line(True{}, M.ItemOpen{}) ++ "\n"
    ++ void_line(False{}, M.ItemOpen{}) ++ "\n"
    ++ void_line(True{}, M.ItemResolved{}) ++ "\n"
    ++ remark_line(M.ItemOpen{}, M.JobPending{}) ++ "\n"
    ++ remark_line(M.ItemResolved{}, M.JobNone{}) ++ "\n"
    ++ remark_line(M.ItemResolved{}, M.JobDone{False{}}) ++ "\n"
    ++ remark_line(M.ItemResolved{}, M.JobDone{True{}}) ++ "\n"
    ++ window_line(20260205n, 20260207n, M.ItemResolved{}, M.JobDone{True{}}) ++ "\n"
    ++ sweep_line(0n, M.CaseAbsent{}, M.JobNone{}) ++ "\n"
    ++ sweep_line(0n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobNone{}) ++ "\n"
    ++ sweep_line(1n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobNone{}) ++ "\n"
    ++ sweep_line(1n, M.CasePresent{20260205n, M.ItemOpen{}}, M.JobPending{}) ++ "\n"
    ++ sweep_line(1n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobDone{False{}}) ++ "\n"
    ++ sweep_line(0n, M.CaseAbsent{}, M.JobDone{True{}}) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())
