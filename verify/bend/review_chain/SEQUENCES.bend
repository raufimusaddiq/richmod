import Base
import ./MODEL.bend as M

def item_name(i: M.ItemSt) -> String:
  match i:
    case M.ItemOpen{}:
      "OPEN"
    case M.ItemPending{}:
      "PENDING_SEND"
    case M.ItemResolved{}:
      "RESOLVED"
    case M.ItemCancelled{}:
      "CANCELLED"
    case M.ItemExpired{}:
      "EXPIRED"

def request_name(r: M.ReqSt) -> String:
  match r:
    case M.ReqPending{}:
      "PENDING_SEND"
    case M.ReqOpen{}:
      "OPEN"
    case M.ReqResolved{}:
      "RESOLVED"
    case M.ReqExpired{}:
      "EXPIRED"
    case M.ReqCancelled{}:
      "CANCELLED"

def conv_name(c: M.ConvSt) -> String:
  match c:
    case M.ConvMissing{}:
      "absent"
    case M.ConvAwaiting{}:
      "AWAITING"
    case M.ConvMerchant{}:
      "AWAITING_MERCHANT_DECISION"
    case M.ConvResolved{}:
      "RESOLVED"

def line(+name: String, +es: List<&2, M.GoEvent>) -> String:
  +w = M.run(es, M.fresh_world())
  name ++ " " ++ item_name(M.item_of(w)) ++ " " ++ request_name(M.request_of(w)) ++ " " ++ conv_name(M.conv_of(w)) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("resolve", [M.ResolveReview{}]))
    IO.print(line("cancel", [M.CancelReview{}]))
    IO.print(line("ask", [M.AskMerchant{}]))
    IO.print(line("expire", [M.ExpireReview{}]))
    IO.print(line("revive-from-expired", [M.ExpireReview{}, M.ReviveReview{}]))
    IO.print(line("reopen-project", [M.AskMerchant{}, M.ReopenReview{}, M.ProjectReview{}]))
    IO.print(line("ask-void-answer", [M.AskMerchant{}, M.VoidTransaction{}, M.AnswerMerchant{}]))
