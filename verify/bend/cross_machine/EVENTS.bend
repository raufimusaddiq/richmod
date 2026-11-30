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

def line(name: String, +w: M.World, +e: M.GoEvent) -> String:
  name ++ " " ++ snap(w) ++ " " ++ snap(M.step(w, e))

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("confirm", M.fresh_world(), M.ConfirmReview{}))
    IO.print(line("reject", M.fresh_world(), M.RejectReview{}))
    IO.print(line("merge", M.fresh_world(), M.MergeDuplicate{}))
    IO.print(line("unmerge", M.World{M.TxVD{}, M.ItemRes{}, M.ReqCanc{}, M.ConvRes{}, M.SrcDone{}, M.MergeSource{}, M.SalNone{}, M.CardExp{}}, M.Unmerge{}))
    IO.print(line("void", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.VoidWeb{}))
    IO.print(line("reopen", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.ReopenReview{}))
    IO.print(line("ask", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.AskMerchant{}))
    IO.print(line("answer", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvMerchant{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.AnswerMerchant{}))
    IO.print(line("salary", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.MarkSalary{}))
    IO.print(line("cycle", M.World{M.TxCF{}, M.ItemLive{}, M.ReqLive{}, M.ConvAwait{}, M.SrcDone{}, M.MergeNone{}, M.SalCF{}, M.CardLive{}}, M.ResolveCycle{}))
    IO.print(line("expire", M.World{M.TxCF{}, M.ItemLive{}, M.ReqLive{}, M.ConvAwait{}, M.SrcDone{}, M.MergeNone{}, M.SalCF{}, M.CardLive{}}, M.ExpireRequest{}))
    IO.print(line("revive", M.World{M.TxCF{}, M.ItemLive{}, M.ReqExp{}, M.ConvAwait{}, M.SrcDone{}, M.MergeNone{}, M.SalCF{}, M.CardExp{}}, M.ReviveCard{}))
    IO.print(line("release", M.World{M.TxCF{}, M.ItemLive{}, M.ReqExp{}, M.ConvAwait{}, M.SrcDone{}, M.MergeNone{}, M.SalCF{}, M.CardQueued{}}, M.ReleaseCard{}))
    IO.print(line("copy", M.World{M.TxCF{}, M.ItemLive{}, M.ReqLive{}, M.ConvAwait{}, M.SrcDone{}, M.MergeNone{}, M.SalCF{}, M.CardLive{}}, M.ExpireCopy{}))
    IO.print(line("fail", M.fresh_world(), M.SourceFailure{}))
    IO.print(line("refresh", M.World{M.TxNR{}, M.ItemLive{}, M.ReqLive{}, M.ConvAwait{}, M.SrcFail{}, M.MergeNone{}, M.SalNone{}, M.CardLive{}}, M.RefreshSource{}))
    IO.print(line("transferIgnore", M.fresh_world(), M.TransferIgnore{}))
    IO.print(line("salaryIgnore", M.World{M.TxNR{}, M.ItemLive{}, M.ReqLive{}, M.ConvAwait{}, M.SrcReview{}, M.MergeNone{}, M.SalVD{}, M.CardLive{}}, M.SalaryIgnore{}))
    IO.print(line("dispute", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.EvidenceDispute{}))
    IO.print(line("noop_confirm", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.ConfirmReview{}))
    IO.print(line("noop_reject", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.RejectReview{}))
    IO.print(line("noop_merge", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.MergeDuplicate{}))
    IO.print(line("noop_unmerge", M.fresh_world(), M.Unmerge{}))
    IO.print(line("noop_void", M.fresh_world(), M.VoidWeb{}))
    IO.print(line("noop_reopen", M.fresh_world(), M.ReopenReview{}))
    IO.print(line("noop_ask", M.fresh_world(), M.AskMerchant{}))
    IO.print(line("noop_answer", M.fresh_world(), M.AnswerMerchant{}))
    IO.print(line("noop_salary", M.fresh_world(), M.MarkSalary{}))
    IO.print(line("noop_cycle", M.fresh_world(), M.ResolveCycle{}))
    IO.print(line("noop_expire", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.ExpireRequest{}))
    IO.print(line("noop_revive", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.ReviveCard{}))
    IO.print(line("noop_release", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.ReleaseCard{}))
    IO.print(line("noop_copy", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardNone{}}, M.ExpireCopy{}))
    IO.print(line("noop_fail", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.SourceFailure{}))
    IO.print(line("noop_transferIgnore", M.World{M.TxCF{}, M.ItemRes{}, M.ReqRes{}, M.ConvRes{}, M.SrcDone{}, M.MergeNone{}, M.SalNone{}, M.CardExp{}}, M.TransferIgnore{}))
    IO.print(line("noop_salaryIgnore", M.fresh_world(), M.SalaryIgnore{}))
    IO.print(line("noop_dispute", M.fresh_world(), M.EvidenceDispute{}))
