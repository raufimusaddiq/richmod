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

def snap(+w: M.World) -> String:
  txs(M.tx_of(w)) ++ items(M.item_of(w)) ++ reqs(M.req_of(w)) ++ convs(M.conv_of(w))
    ++ srcs(M.src_of(w)) ++ merges(M.merge_of(w)) ++ sals(M.sal_of(w)) ++ cards(M.card_of(w))

def line(name: String, +e: M.GoEvent) -> String:
  name ++ " " ++ snap(M.step(M.fresh_world(), e)) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("confirm", M.ConfirmReview{}))
    IO.print(line("reject", M.RejectReview{}))
    IO.print(line("merge", M.MergeDuplicate{}))
    IO.print(line("void", M.VoidWeb{}))
    IO.print(line("reopen", M.ReopenReview{}))
    IO.print(line("ask", M.AskMerchant{}))
    IO.print(line("salary", M.MarkSalary{}))
    IO.print(line("expire", M.ExpireRequest{}))
    IO.print(line("fail", M.SourceFailure{}))
    IO.print(line("refresh", M.RefreshSource{}))
