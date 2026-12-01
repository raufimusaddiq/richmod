import Base
import ./MODEL.bend as M

def ads(s: M.AdSt) -> String:
  match s:
    case M.AdNone{}:
      "-"
    case M.AdProv{}:
      "P"
    case M.AdAct{}:
      "A"
    case M.AdDis{}:
      "D"

def mbs(m: M.MbSt) -> String:
  match m:
    case M.MbNone{}:
      "-"
    case M.MbRecv{}:
      "R"
    case M.MbIngest{}:
      "I"

def evs(e: M.EvSt) -> String:
  match e:
    case M.EvZero{}:
      "0"
    case M.EvOne{}:
      "1"
    case M.EvTwo{}:
      "2"

def snap(+w: M.World) -> String:
  ads(M.a_of(w)) ++ ads(M.b_of(w)) ++ mbs(M.mb_of(w)) ++ evs(M.ev_of(w))

def evname(e: M.GoEvent) -> String:
  match e:
    case M.ProvisionA{}:
      "provisionA"
    case M.ProvisionB{}:
      "provisionB"
    case M.ActivateA{}:
      "activateA"
    case M.ActivateB{}:
      "activateB"
    case M.RotateAB{}:
      "rotateAB"
    case M.RotateBA{}:
      "rotateBA"
    case M.MailA{}:
      "mailA"
    case M.MailB{}:
      "mailB"
    case M.RetryA{}:
      "retryA"
    case M.RetryB{}:
      "retryB"

def outcomes(es: List<&2, M.GoEvent>, +w: M.World) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      evname(e) ++ "=" ++ snap(M.step(w, e)) ++ " " ++ outcomes(rest, w)

def events() -> List<&2, M.GoEvent>:
  [M.ProvisionA{}, M.ProvisionB{}, M.ActivateA{}, M.ActivateB{}, M.RotateAB{}, M.RotateBA{}, M.MailA{}, M.MailB{}, M.RetryA{}, M.RetryB{}]

def row(name: String, +w: M.World) -> String:
  name ++ " " ++ snap(w) ++ " | " ++ outcomes(events(), w) ++ "\n"

def worlds() -> String:
  row("fresh", M.fresh_world())
    ++ row("provisioned", M.World{M.AdProv{}, M.AdNone{}, M.MbNone{}, M.EvZero{}})
    ++ row("active", M.World{M.AdAct{}, M.AdNone{}, M.MbNone{}, M.EvZero{}})
    ++ row("received", M.World{M.AdProv{}, M.AdNone{}, M.MbRecv{}, M.EvZero{}})
    ++ row("active-received", M.World{M.AdAct{}, M.AdNone{}, M.MbRecv{}, M.EvZero{}})
    ++ row("ingested", M.World{M.AdAct{}, M.AdNone{}, M.MbIngest{}, M.EvOne{}})
    ++ row("rotated", M.World{M.AdDis{}, M.AdProv{}, M.MbNone{}, M.EvZero{}})
    ++ row("rotated-ingested", M.World{M.AdDis{}, M.AdAct{}, M.MbIngest{}, M.EvOne{}})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(worlds())
