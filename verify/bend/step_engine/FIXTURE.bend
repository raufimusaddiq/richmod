import Base
import ./MODEL.bend as M

def show_flow(f: M.QFlow) -> String:
  match f:
    case M.FlowPayslip{}:
      "payslip"
    case M.FlowBank{}:
      "bank"
    case M.FlowScreenshot{}:
      "screenshot"
    case M.FlowFacts{}:
      "facts"
    case M.FlowCycle{}:
      "cycle"
    case M.FlowEvidence{}:
      "evidence"

def show_phase(p: M.QPhase) -> String:
  match p:
    case M.PhDetail{}:
      "DETAIL"
    case M.PhAmount{}:
      "AMOUNT"
    case M.PhDate{}:
      "DATE"
    case M.PhBankAcct{}:
      "BANK_ACCOUNT"
    case M.PhConfirm{}:
      "CONFIRMATION"
    case M.PhMerchant{}:
      "MERCHANT"
    case M.PhCategory{}:
      "CATEGORY"
    case M.PhCycAcct{}:
      "CYCLE_ACCOUNT"
    case M.PhCycAmt{}:
      "CYCLE_AMOUNT"
    case M.PhDone{}:
      "DONE"
    case M.PhQueued{}:
      "QUEUED"

def show_ask(a: M.QAsk) -> String:
  match a:
    case M.AskNone{}:
      "none"
    case M.AskChoice{}:
      "choice"
    case M.AskFact{}:
      "fact"
    case M.AskConfirm{}:
      "confirm"

def show_account(a: M.Acct) -> String:
  match a:
    case M.AcctA{}:
      "A"
    case M.AcctB{}:
      "B"

def show_amount(m: M.Amt) -> String:
  match m:
    case M.Amt1{}:
      "1"
    case M.Amt2{}:
      "2"
    case M.Amt3{}:
      "3"

def show_slot(+s: M.Slot) -> String:
  match s:
    case M.SlotEmpty{}:
      "-"
    case M.SlotHeld{a, m}:
      show_account(a) ++ ":" ++ show_amount(m)

def show_cyc_phase(p: M.CycPhase) -> String:
  match p:
    case M.CycDetail{}:
      "DETAIL"
    case M.CycAcct{}:
      "ACCOUNT"
    case M.CycAmt{}:
      "AMOUNT"
    case M.CycDone{}:
      "DONE"

def show_pending(p: Maybe<&2, M.Acct>) -> String:
  match p:
    case None{}:
      "-"
    case Some{a}:
      show_account(a)

def show_cyc(c: M.Cyc) -> String:
  match c:
    case M.Cyc{+r, +s1, +s2, +ph, +pnd}:
      show_cyc_phase(ph) ++ "|" ++ show_slot(s1) ++ "|" ++ show_slot(s2) ++ "|" ++ U32.show(M.rem_of(r, s1, s2)) ++ "|" ++ show_pending(pnd)

def show_ub_phase(p: M.UbPhase) -> String:
  match p:
    case M.UbBefore{}:
      "BEFORE"
    case M.UbAt{}:
      "AT"
    case M.UbAfter{}:
      "AFTER"

def show_count(k: M.Count) -> String:
  match k:
    case M.C0{}:
      "0"
    case M.C1{}:
      "1"
    case M.C2{}:
      "2"

def show_tx(s: M.TxState) -> String:
  match s:
    case M.TxConfirmed{}:
      "CONFIRMED"
    case M.TxVoided{}:
      "VOIDED"
    case M.TxReview{}:
      "REVIEW"

def show_closed(b: Bool) -> String:
  match b:
    case False{}:
      "open"
    case True{}:
      "closed"

def show_ub(u: M.Ub) -> String:
  match u:
    case M.Ub{ph, closed, edits, created, st}:
      show_ub_phase(ph) ++ "|" ++ show_closed(closed) ++ "|edits=" ++ show_count(edits) ++ "|created=" ++ show_count(created) ++ "|" ++ show_tx(st)

def row(+f: M.QFlow, +p: M.QPhase) -> String:
  show_flow(f) ++ " " ++ show_phase(p) ++ " " ++ show_ask(M.binding(f, p)) ++ "\n"

def rows_of(+f: M.QFlow, ps: List<&2, M.QPhase>) -> String:
  match ps:
    case Nil{}:
      ""
    case h <> t:
      row(f, h) ++ rows_of(f, t)

def table() -> String:
  rows_of(M.FlowPayslip{}, [M.PhDetail{}, M.PhAmount{}, M.PhDate{}, M.PhBankAcct{}, M.PhConfirm{}, M.PhMerchant{}, M.PhCategory{}, M.PhCycAcct{}, M.PhCycAmt{}, M.PhDone{}, M.PhQueued{}]) ++
  rows_of(M.FlowBank{}, [M.PhDetail{}, M.PhAmount{}, M.PhDate{}, M.PhBankAcct{}, M.PhConfirm{}, M.PhMerchant{}, M.PhCategory{}, M.PhCycAcct{}, M.PhCycAmt{}, M.PhDone{}, M.PhQueued{}]) ++
  rows_of(M.FlowScreenshot{}, [M.PhDetail{}, M.PhAmount{}, M.PhDate{}, M.PhBankAcct{}, M.PhConfirm{}, M.PhMerchant{}, M.PhCategory{}, M.PhCycAcct{}, M.PhCycAmt{}, M.PhDone{}, M.PhQueued{}]) ++
  rows_of(M.FlowFacts{}, [M.PhDetail{}, M.PhAmount{}, M.PhDate{}, M.PhBankAcct{}, M.PhConfirm{}, M.PhMerchant{}, M.PhCategory{}, M.PhCycAcct{}, M.PhCycAmt{}, M.PhDone{}, M.PhQueued{}]) ++
  rows_of(M.FlowCycle{}, [M.PhDetail{}, M.PhAmount{}, M.PhDate{}, M.PhBankAcct{}, M.PhConfirm{}, M.PhMerchant{}, M.PhCategory{}, M.PhCycAcct{}, M.PhCycAmt{}, M.PhDone{}, M.PhQueued{}]) ++
  rows_of(M.FlowEvidence{}, [M.PhDetail{}, M.PhAmount{}, M.PhDate{}, M.PhBankAcct{}, M.PhConfirm{}, M.PhMerchant{}, M.PhCategory{}, M.PhCycAcct{}, M.PhCycAmt{}, M.PhDone{}, M.PhQueued{}])

def cyc_line(es: List<&2, M.CycEv>, r: M.Res) -> String:
  show_cyc(M.cyc_run(es, M.fresh_cyc(r))) ++ "\n"

def ub_line(es: List<&2, M.UbEv>) -> String:
  show_ub(M.ub_run(es, M.fresh_ub())) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table() ++
      cyc_line([M.Choose{M.AcctA{}}, M.Enter{M.Amt1{}}], M.Res3{}) ++
      cyc_line([M.Choose{M.AcctA{}}, M.Enter{M.Amt1{}}, M.Choose{M.AcctB{}}, M.All{}], M.Res3{}) ++
      cyc_line([M.Choose{M.AcctA{}}, M.Enter{M.Amt3{}}], M.Res3{}) ++
      cyc_line([M.Choose{M.AcctA{}}, M.Enter{M.Amt2{}}, M.Back{}, M.Choose{M.AcctB{}}, M.All{}], M.Res3{}) ++
      cyc_line([M.Choose{M.AcctA{}}, M.Enter{M.Amt2{}}, M.Cancel{}], M.Res3{}) ++
      cyc_line([M.All{}], M.Res2{}) ++
      cyc_line([M.All{}], M.Res3{}) ++
      cyc_line([M.Choose{M.AcctB{}}, M.Enter{M.Amt3{}}, M.Cancel{}, M.Choose{M.AcctA{}}, M.All{}], M.Res3{}) ++
      ub_line([M.UbTap{}, M.UbExpire{}, M.UbTap{}]) ++
      ub_line([M.UbAdvance{}, M.UbTap{}]) ++
      ub_line([M.UbExpire{}, M.UbTap{}, M.UbAdvance{}]) ++
      ub_line([M.UbAdvance{}, M.UbExpire{}, M.UbTap{}]))
