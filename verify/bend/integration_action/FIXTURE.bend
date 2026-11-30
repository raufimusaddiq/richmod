import Base
import ./MODEL.bend as M

def show_act(a: M.Act) -> String:
  match a:
    case M.ActNone{}:
      "NONE"
    case M.ActOpen{}:
      "OPEN"
    case M.ActResolved{}:
      "RESOLVED"
    case M.ActDismissed{}:
      "DISMISSED"
    case M.ActExpired{}:
      "EXPIRED"

def show_src(x: M.Src) -> String:
  match x:
    case M.SRecv{}:
      "RECEIVED"
    case M.SProc{}:
      "PROCESSING"
    case M.SFail{}:
      "FAILED"
    case M.SDone{}:
      "PROCESSED"
    case M.SIgnore{}:
      "IGNORED"

def show_ev(e: M.Ev) -> String:
  match e:
    case M.EvSweep{}:
      "sweep"
    case M.EvUserResolve{}:
      "user_resolve"
    case M.EvAutoResolve{}:
      "auto_resolve"
    case M.EvSourceRefail{}:
      "source_refail"

def show_st(+s: M.St) -> String:
  show_act(M.act_of(s)) ++ " " ++ show_src(M.src_of(s))

def row(+s: M.St, +e: M.Ev) -> String:
  show_st(s) ++ "|" ++ show_ev(e) ++ "|" ++ show_st(M.step(e, s)) ++ "\n"

def evs(+s: M.St) -> String:
  row(s, M.EvSweep{}) ++ row(s, M.EvUserResolve{}) ++ row(s, M.EvAutoResolve{}) ++ row(s, M.EvSourceRefail{})

def srcs(+a: M.Act) -> String:
  evs(M.St{a, M.SRecv{}}) ++ evs(M.St{a, M.SProc{}}) ++ evs(M.St{a, M.SFail{}}) ++ evs(M.St{a, M.SDone{}}) ++ evs(M.St{a, M.SIgnore{}})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(srcs(M.ActNone{}) ++ srcs(M.ActOpen{}) ++ srcs(M.ActResolved{}) ++ srcs(M.ActDismissed{}) ++ srcs(M.ActExpired{}))
