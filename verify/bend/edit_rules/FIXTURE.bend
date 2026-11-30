import Base
import ./MODEL.bend as M

def st_name(s: M.St) -> String:
  match s:
    case M.StConfirmed{}:
      "CONFIRMED"
    case M.StReview{}:
      "REVIEW"
    case M.StVoided{}:
      "VOIDED"

def kind_name(k: M.TKind) -> String:
  match k:
    case M.KKIncome{}:
      "INCOME"
    case M.KKExpense{}:
      "EXPENSE"
    case M.KKTransfer{}:
      "TRANSFER"
    case M.KKRefund{}:
      "REFUND"
    case M.KKUnclassified{}:
      "UNCLASSIFIED"

def flag_name(f: M.Flag) -> String:
  match f:
    case M.FNo{}:
      "NO"
    case M.FYes{}:
      "YES"

def ev_name(e: M.Evidence) -> String:
  match e:
    case M.EvHand{}:
      "HAND"
    case M.EvForeign{}:
      "FOREIGN"

def reason_name(r: M.Reason) -> String:
  match r:
    case M.RNone{}:
      "NONE"
    case M.RNotConfirmed{}:
      "NOT_CONFIRMED"
    case M.RTransfer{}:
      "TRANSFER"
    case M.RType{}:
      "NOT_EDITABLE_TYPE"
    case M.RSalary{}:
      "SALARY"
    case M.RMerged{}:
      "MERGED"
    case M.RSource{}:
      "SOURCE_EVIDENCE"

def ago_name(a: M.Ago) -> String:
  match a:
    case M.Ag401{}:
      "401"
    case M.Ag400{}:
      "400"
    case M.Ag399{}:
      "399"
    case M.Ag2{}:
      "2"
    case M.Ag1{}:
      "1"
    case M.Ag0{}:
      "0"

def accept_name(b: Bool) -> String:
  match b:
    case False{}:
      "refuse"
    case True{}:
      "accept"

def lock_row(+s: M.St, +k: M.TKind, +w: M.Flag, +sa: M.Flag, +me: M.Flag, +ev: M.Evidence) -> String:
  "LOCK " ++ st_name(s) ++ " " ++ kind_name(k) ++ " " ++ flag_name(w) ++ " " ++ flag_name(sa) ++ " " ++ flag_name(me) ++ " " ++ ev_name(ev) ++ " " ++ reason_name(M.lock(M.Tx{s, k, w, sa, me, ev})) ++ "\n"

def lock_kinds(+s: M.St, +w: M.Flag, +sa: M.Flag, +me: M.Flag, +ev: M.Evidence) -> String:
  lock_row(s, M.KKIncome{}, w, sa, me, ev) ++ lock_row(s, M.KKExpense{}, w, sa, me, ev) ++ lock_row(s, M.KKTransfer{}, w, sa, me, ev) ++ lock_row(s, M.KKRefund{}, w, sa, me, ev) ++ lock_row(s, M.KKUnclassified{}, w, sa, me, ev)

def lock_merges(+s: M.St, +w: M.Flag, +sa: M.Flag, +ev: M.Evidence) -> String:
  lock_kinds(s, w, sa, M.FNo{}, ev) ++ lock_kinds(s, w, sa, M.FYes{}, ev)

def lock_salaries(+s: M.St, +w: M.Flag, +ev: M.Evidence) -> String:
  lock_merges(s, w, M.FNo{}, ev) ++ lock_merges(s, w, M.FYes{}, ev)

def lock_wealths(+s: M.St, +ev: M.Evidence) -> String:
  lock_salaries(s, M.FNo{}, ev) ++ lock_salaries(s, M.FYes{}, ev)

def lock_evidence(+s: M.St) -> String:
  lock_wealths(s, M.EvHand{}) ++ lock_wealths(s, M.EvForeign{})

def lock_rows() -> String:
  lock_evidence(M.StConfirmed{}) ++ lock_evidence(M.StReview{}) ++ lock_evidence(M.StVoided{})

def date_row(+a: M.Ago, +f: M.Flag) -> String:
  "DATE " ++ ago_name(a) ++ " " ++ flag_name(f) ++ " " ++ accept_name(M.domain_accept(a, f)) ++ " " ++ accept_name(M.web_accept(a, f)) ++ " " ++ accept_name(M.ubah_accept(a, f)) ++ " " ++ accept_name(M.assistant_accept(a, f)) ++ "\n"

def date_flags(+a: M.Ago) -> String:
  date_row(a, M.FNo{}) ++ date_row(a, M.FYes{})

def date_rows() -> String:
  date_flags(M.Ag401{}) ++ date_flags(M.Ag400{}) ++ date_flags(M.Ag399{}) ++ date_flags(M.Ag2{}) ++ date_flags(M.Ag1{}) ++ date_flags(M.Ag0{})

def wrote_name(b: Bool) -> String:
  match b:
    case False{}:
      "no"
    case True{}:
      "yes"

def canon(s: M.St, k: M.TKind, l: M.Lock, v: M.Ver) -> M.World:
  M.World{M.Wtx{s, k, l, M.Facts{M.Am5{}, M.DvToday{}, M.DeA{}, M.MeA{}, M.CaA{}, M.AcA{}, M.CpA{}}}, v, M.C0{}, M.C1{}}

def edit_row(name: String, w: M.World, e: M.EditEv) -> String:
  "EDIT " ++ name ++ " " ++ wrote_name(M.wrote(w, e)) ++ "\n"

def edit_rows() -> String:
  edit_row("AMOUNT-FREE-CHANGED", canon(M.StConfirmed{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EAmount{M.Am9{}, M.T0{}}) ++ edit_row("AMOUNT-FREE-SAME", canon(M.StConfirmed{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EAmount{M.Am5{}, M.T0{}}) ++ edit_row("AMOUNT-LOCKED-CHANGED", canon(M.StConfirmed{}, M.KKIncome{}, M.LLocked{}, M.V0{}), M.EAmount{M.Am9{}, M.T0{}}) ++ edit_row("AMOUNT-TRANSFER-CHANGED", canon(M.StConfirmed{}, M.KKTransfer{}, M.LFree{}, M.V0{}), M.EAmount{M.Am9{}, M.T0{}}) ++ edit_row("AMOUNT-REVIEW-CHANGED", canon(M.StReview{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EAmount{M.Am9{}, M.T0{}}) ++ edit_row("AMOUNT-VOIDED-CHANGED", canon(M.StVoided{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EAmount{M.Am9{}, M.T0{}}) ++ edit_row("AMOUNT-STALE-CHANGED", canon(M.StConfirmed{}, M.KKIncome{}, M.LFree{}, M.VStale{}), M.EAmount{M.Am9{}, M.T0{}}) ++ edit_row("DATE-FREE-CHANGED", canon(M.StConfirmed{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EDate{M.DvYesterday{}, M.T0{}}) ++ edit_row("DATE-FREE-SAME", canon(M.StConfirmed{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EDate{M.DvToday{}, M.T0{}}) ++ edit_row("DATE-LOCKED-CHANGED", canon(M.StConfirmed{}, M.KKIncome{}, M.LLocked{}, M.V0{}), M.EDate{M.DvYesterday{}, M.T0{}}) ++ edit_row("DATE-TRANSFER-CHANGED", canon(M.StConfirmed{}, M.KKTransfer{}, M.LFree{}, M.V0{}), M.EDate{M.DvYesterday{}, M.T0{}}) ++ edit_row("DESC-FREE-CHANGED", canon(M.StConfirmed{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EDesc{M.DeB{}, M.T0{}}) ++ edit_row("DESC-FREE-SAME", canon(M.StConfirmed{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EDesc{M.DeA{}, M.T0{}}) ++ edit_row("DESC-TRANSFER-CHANGED", canon(M.StConfirmed{}, M.KKTransfer{}, M.LFree{}, M.V0{}), M.EDesc{M.DeB{}, M.T0{}}) ++ edit_row("DESC-VOIDED-CHANGED", canon(M.StVoided{}, M.KKIncome{}, M.LFree{}, M.V0{}), M.EDesc{M.DeB{}, M.T0{}}) ++ edit_row("MERCHANT-FREE-CHANGED", canon(M.StConfirmed{}, M.KKExpense{}, M.LFree{}, M.V0{}), M.EMerchant{M.MeB{}, M.T0{}}) ++ edit_row("MERCHANT-FREE-SAME", canon(M.StConfirmed{}, M.KKExpense{}, M.LFree{}, M.V0{}), M.EMerchant{M.MeA{}, M.T0{}}) ++ edit_row("MERCHANT-TRANSFER-CHANGED", canon(M.StConfirmed{}, M.KKTransfer{}, M.LFree{}, M.V0{}), M.EMerchant{M.MeB{}, M.T0{}}) ++ edit_row("CATEGORY-FREE-CHANGED", canon(M.StConfirmed{}, M.KKExpense{}, M.LFree{}, M.V0{}), M.ECategory{M.CaB{}, M.T0{}}) ++ edit_row("CATEGORY-TRANSFER-CHANGED", canon(M.StConfirmed{}, M.KKTransfer{}, M.LFree{}, M.V0{}), M.ECategory{M.CaB{}, M.T0{}}) ++ edit_row("ACCOUNT-FREE-CHANGED", canon(M.StConfirmed{}, M.KKExpense{}, M.LFree{}, M.V0{}), M.EAccount{M.AcB{}, M.T0{}}) ++ edit_row("ACCOUNT-TRANSFER-CHANGED", canon(M.StConfirmed{}, M.KKTransfer{}, M.LFree{}, M.V0{}), M.EAccount{M.AcB{}, M.T0{}})

def table() -> String:
  lock_rows() ++ date_rows() ++ edit_rows()

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())
