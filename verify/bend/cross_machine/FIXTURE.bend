import Base
import ./MODEL.bend as M

def txs(t: M.TxSt) -> String:
  match t:
    case M.TxNR{}:
      "R"
    case M.TxCF{}:
      "C"
    case M.TxVD{}:
      "V"

def items(i: M.ItemSt) -> String:
  match i:
    case M.ItemLive{}:
      "L"
    case M.ItemRes{}:
      "r"
    case M.ItemCanc{}:
      "x"
    case M.ItemExp{}:
      "e"

def reqs(r: M.ReqSt) -> String:
  match r:
    case M.ReqLive{}:
      "L"
    case M.ReqRes{}:
      "r"
    case M.ReqCanc{}:
      "x"
    case M.ReqExp{}:
      "e"

def convs(c: M.ConvSt) -> String:
  match c:
    case M.ConvNone{}:
      "-"
    case M.ConvAwait{}:
      "a"
    case M.ConvMerchant{}:
      "m"
    case M.ConvRes{}:
      "r"

def srcs(s: M.SrcSt) -> String:
  match s:
    case M.SrcRecv{}:
      "R"
    case M.SrcDone{}:
      "D"
    case M.SrcReview{}:
      "V"
    case M.SrcFail{}:
      "F"
    case M.SrcIgnore{}:
      "I"

def merges(m: M.MergeSt) -> String:
  match m:
    case M.MergeNone{}:
      "-"
    case M.MergeTarget{}:
      "t"
    case M.MergeSource{}:
      "s"

def sals(s: M.SalSt) -> String:
  match s:
    case M.SalNone{}:
      "-"
    case M.SalCF{}:
      "c"
    case M.SalVD{}:
      "v"

def cards(c: M.CardSt) -> String:
  match c:
    case M.CardNone{}:
      "-"
    case M.CardQueued{}:
      "q"
    case M.CardLive{}:
      "l"
    case M.CardExp{}:
      "e"

def snap(+w: M.World) -> String:
  txs(M.tx_of(w)) ++ items(M.item_of(w)) ++ reqs(M.req_of(w)) ++ convs(M.conv_of(w))
    ++ srcs(M.src_of(w)) ++ merges(M.merge_of(w)) ++ sals(M.sal_of(w)) ++ cards(M.card_of(w))

def evname(e: M.GoEvent) -> String:
  match e:
    case M.ConfirmReview{}:
      "confirm"
    case M.RejectReview{}:
      "reject"
    case M.MergeDuplicate{}:
      "merge"
    case M.Unmerge{}:
      "unmerge"
    case M.VoidWeb{}:
      "void"
    case M.ReopenReview{}:
      "reopen"
    case M.AskMerchant{}:
      "ask"
    case M.AnswerMerchant{}:
      "answer"
    case M.MarkSalary{}:
      "salary"
    case M.ResolveCycle{}:
      "cycle"
    case M.ExpireRequest{}:
      "expire"
    case M.ReviveCard{}:
      "revive"
    case M.ReleaseCard{}:
      "release"
    case M.ExpireCopy{}:
      "copy"
    case M.SourceFailure{}:
      "fail"
    case M.RefreshSource{}:
      "refresh"
    case M.TransferIgnore{}:
      "transferIgnore"
    case M.SalaryIgnore{}:
      "salaryIgnore"
    case M.EvidenceDispute{}:
      "dispute"

def outcomes(es: List<&2, M.GoEvent>, +w: M.World) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      evname(e) ++ "=" ++ snap(M.step(w, e)) ++ " " ++ outcomes(rest, w)

def events() -> List<&2, M.GoEvent>:
  [M.ConfirmReview{}, M.RejectReview{}, M.MergeDuplicate{}, M.Unmerge{}, M.VoidWeb{}, M.ReopenReview{}, M.AskMerchant{}, M.AnswerMerchant{}, M.MarkSalary{}, M.ResolveCycle{}, M.ExpireRequest{}, M.ReviveCard{}, M.ReleaseCard{}, M.ExpireCopy{}, M.SourceFailure{}, M.RefreshSource{}, M.TransferIgnore{}, M.SalaryIgnore{}, M.EvidenceDispute{}]

def row(name: String, +w: M.World) -> String:
  name ++ " " ++ snap(w) ++ " | " ++ outcomes(events(), w) ++ "\n"

def worlds() -> String:
  row("fresh", M.fresh_world())
    ++ row("confirmed", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardNone{}})
    ++ row("voided", M.World{M.TxVD{}, M.ItemRes{}, M.ReqCanc{}, M.ConvRes{}, M.SrcIgnore{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}})
    ++ row("merged", M.World{M.TxVD{}, M.ItemRes{}, M.ReqCanc{}, M.ConvRes{}, M.SrcDone{}, M.MergeSource{}, M.SalNone{}, M.CardExp{}})
    ++ row("salary", M.World{M.TxCF{}, M.ItemLive{}, M.ReqLive{}, M.ConvAwait{}, M.SrcDone{}, M.MergeNone{}, M.SalCF{}, M.CardLive{}})
    ++ row("merchant", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvMerchant{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}})
    ++ row("expired", M.World{M.TxNR{}, M.ItemLive{}, M.ReqExp{}, M.ConvAwait{}, M.SrcReview{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}})
    ++ row("target", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeTarget{}, M.SalNone{}, M.CardNone{}})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(worlds())
