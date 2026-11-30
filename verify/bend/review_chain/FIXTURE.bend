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

def outcome(+w: M.World) -> String:
  request_name(M.request_of(w)) ++ "/" ++ conv_name(M.conv_of(w))

def row(+i: M.ItemSt, +r: M.ReqSt) -> String:
  +w : M.World = M.World{i, M.DecisionPresent{}, r, M.ConvAwaiting{}, True{}, False{}}
  item_name(i) ++ " " ++ request_name(r)
    ++ " | resolve " ++ outcome(M.run([M.ResolveReview{}], w))
    ++ " | cancel " ++ outcome(M.run([M.CancelReview{}], w))
    ++ " | ask " ++ outcome(M.run([M.AskMerchant{}], w))
    ++ " | expire " ++ outcome(M.run([M.ExpireReview{}], w))
    ++ " | revive " ++ outcome(M.run([M.ReviveReview{}], w))
    ++ " | project " ++ outcome(M.run([M.ProjectReview{}], w))
    ++ " | void " ++ outcome(M.run([M.VoidTransaction{}], w))
    ++ "\n"

def rows_for(+i: M.ItemSt) -> String:
  row(i, M.ReqPending{}) ++ row(i, M.ReqOpen{}) ++ row(i, M.ReqResolved{}) ++ row(i, M.ReqExpired{}) ++ row(i, M.ReqCancelled{})

def table() -> String:
  rows_for(M.ItemOpen{}) ++ rows_for(M.ItemPending{}) ++ rows_for(M.ItemResolved{}) ++ rows_for(M.ItemCancelled{}) ++ rows_for(M.ItemExpired{})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())
