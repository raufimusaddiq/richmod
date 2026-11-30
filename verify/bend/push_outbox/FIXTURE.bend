import Base
import ./MODEL.bend as M

def obs(o: M.ObSt) -> String:
  match o:
    case M.ObNew{}:
      "N"
    case M.ObLeased{}:
      "L"
    case M.ObSent{}:
      "S"
    case M.ObAband{}:
      "A"

def dvs(d: M.DvSt) -> String:
  match d:
    case M.DvNone{}:
      "-"
    case M.DvPend{}:
      "P"
    case M.DvSent{}:
      "S"
    case M.DvDead{}:
      "D"
    case M.DvFail{}:
      "F"

def subs(s: M.SubSt) -> String:
  match s:
    case M.SubLive{}:
      "L"
    case M.SubOff{}:
      "O"

def snap(+w: M.World) -> String:
  obs(M.ob_of(w)) ++ dvs(M.dv_of(w)) ++ subs(M.sub_of(w))

def evname(e: M.GoEvent) -> String:
  match e:
    case M.Claim{}:
      "claim"
    case M.InsertRow{}:
      "insert"
    case M.SendOk{}:
      "ok"
    case M.SendDead{}:
      "dead"
    case M.SendFail{}:
      "fail"
    case M.SendExhaust{}:
      "exhaust"
    case M.Finalize{}:
      "finalize"
    case M.Crash{}:
      "crash"
    case M.Expire{}:
      "expire"
    case M.Unsub{}:
      "unsub"
    case M.Sweep{}:
      "sweep"

def outcomes(es: List<&2, M.GoEvent>, +w: M.World) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      evname(e) ++ "=" ++ snap(M.step(w, e)) ++ " " ++ outcomes(rest, w)

def events() -> List<&2, M.GoEvent>:
  [M.Claim{}, M.InsertRow{}, M.SendOk{}, M.SendDead{}, M.SendFail{}, M.SendExhaust{}, M.Finalize{}, M.Crash{}, M.Expire{}, M.Unsub{}, M.Sweep{}]

def row(name: String, +w: M.World) -> String:
  name ++ " " ++ snap(w) ++ " | " ++ outcomes(events(), w) ++ "\n"

def worlds() -> String:
  row("fresh", M.fresh_world())
    ++ row("leased", M.World{M.ObLeased{}, M.DvNone{}, M.SubLive{}})
    ++ row("pending", M.World{M.ObLeased{}, M.DvPend{}, M.SubLive{}})
    ++ row("retrying", M.World{M.ObNew{}, M.DvPend{}, M.SubLive{}})
    ++ row("sent", M.World{M.ObSent{}, M.DvSent{}, M.SubLive{}})
    ++ row("nodevice", M.World{M.ObSent{}, M.DvNone{}, M.SubLive{}})
    ++ row("failed", M.World{M.ObAband{}, M.DvFail{}, M.SubLive{}})
    ++ row("dead", M.World{M.ObAband{}, M.DvDead{}, M.SubOff{}})
    ++ row("expired", M.World{M.ObAband{}, M.DvNone{}, M.SubLive{}})
    ++ row("expired-pending", M.World{M.ObAband{}, M.DvPend{}, M.SubLive{}})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(worlds())
