import Base
import ./MODEL.bend as M

def show_x(x: M.X) -> String:
  match x:
    case M.XP{}:
      "PENDING"
    case M.XR{}:
      "REVIEW"
    case M.XA{}:
      "APPLIED"
    case M.XI{}:
      "IGNORED"

def show_w(w: M.W) -> String:
  match w:
    case M.WN{}:
      "NONE"
    case M.WP{}:
      "PENDING"
    case M.WC{}:
      "ACCEPTED"
    case M.WA{}:
      "APPLIED"
    case M.WD{}:
      "DISMISSED"

def show_i(i: M.It) -> String:
  match i:
    case M.In{}:
      "NONE"
    case M.If{}:
      "RESOLVE"
    case M.Itx{}:
      "TRANSFER"
    case M.Iw{}:
      "WEALTH"

def show_ev(e: M.Ev) -> String:
  match e:
    case M.EvWorkerReview{}:
      "worker_review"
    case M.EvWorkerWealth{}:
      "worker_wealth"
    case M.EvTrxReview{}:
      "trx_review"
    case M.EvAutoApply{}:
      "auto_apply"
    case M.EvWorkerIgnore{}:
      "worker_ignore"
    case M.EvResolveEntities{}:
      "resolve_entities"
    case M.EvReviewIgnore{}:
      "review_ignore"
    case M.EvWealthApplyUI{}:
      "wealth_apply_ui"
    case M.EvWealthResolve{}:
      "wealth_resolve"
    case M.EvWealthDismiss{}:
      "wealth_dismiss"
    case M.EvTrxApply{}:
      "trx_apply"
    case M.EvTrxIgnore{}:
      "trx_ignore"
    case M.EvReopenW{}:
      "reopen_wealth"
    case M.EvReopenF{}:
      "reopen_financial"

def show_st(+s: M.St) -> String:
  show_x(M.x_of(s)) ++ " " ++ show_w(M.w_of(s)) ++ " " ++ show_i(M.i_of(s))

def row(+s: M.St, +e: M.Ev) -> String:
  show_st(s) ++ "|" ++ show_ev(e) ++ "|" ++ show_st(M.step(e, s)) ++ "\n"

def evs(+s: M.St) -> String:
  row(s, M.EvWorkerReview{}) ++ row(s, M.EvWorkerWealth{}) ++ row(s, M.EvTrxReview{}) ++ row(s, M.EvAutoApply{}) ++ row(s, M.EvWorkerIgnore{}) ++ row(s, M.EvResolveEntities{}) ++ row(s, M.EvReviewIgnore{}) ++ row(s, M.EvWealthApplyUI{}) ++ row(s, M.EvWealthResolve{}) ++ row(s, M.EvWealthDismiss{}) ++ row(s, M.EvTrxApply{}) ++ row(s, M.EvTrxIgnore{}) ++ row(s, M.EvReopenW{}) ++ row(s, M.EvReopenF{})

def its(+x: M.X, +w: M.W) -> String:
  evs(M.St{x, w, M.In{}}) ++ evs(M.St{x, w, M.If{}}) ++ evs(M.St{x, w, M.Itx{}}) ++ evs(M.St{x, w, M.Iw{}})

def ws(+x: M.X) -> String:
  its(x, M.WN{}) ++ its(x, M.WP{}) ++ its(x, M.WC{}) ++ its(x, M.WA{}) ++ its(x, M.WD{})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(ws(M.XP{}) ++ ws(M.XR{}) ++ ws(M.XA{}) ++ ws(M.XI{}))
