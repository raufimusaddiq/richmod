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

def show(b: Bool) -> String:
  match b:
    case True{}:
      "yes"
    case False{}:
      "no"

def snap(+w: M.World) -> String:
  obs(M.ob_of(w)) ++ dvs(M.dv_of(w)) ++ subs(M.sub_of(w))

def line(name: String, +es: List<&2, M.GoEvent>) -> String:
  +w = M.run(es, M.fresh_world())
  name ++ ": " ++ snap(w) ++ " invariant=" ++ show(M.inv(w)) ++ "\n"

def legacy_insert(+w: M.World) -> M.World:
  match w:
    case M.World{ob, dv, sub}:
      match dv:
        case M.DvNone{}:
          M.with_dv(w, M.DvPend{})
        case _:
          w

def legacy_run(es: List<&2, M.GoEvent>, +w: M.World) -> M.World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      match e:
        case M.InsertRow{}:
          legacy_run(rest, legacy_insert(w))
        case _:
          legacy_run(rest, M.step(w, e))

def legacy_line(name: String, +es: List<&2, M.GoEvent>) -> String:
  +w = legacy_run(es, M.fresh_world())
  name ++ ": " ++ snap(w) ++ " invariant=" ++ show(M.inv(w)) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("claim then expire then deliver fails", [M.Claim{}, M.Expire{}, M.InsertRow{}, M.SendFail{}, M.Finalize{}]))
    IO.print(line("claim then expire then deliver succeeds", [M.Claim{}, M.Expire{}, M.InsertRow{}, M.SendOk{}, M.Finalize{}]))
    IO.print(line("deliver fails then expire", [M.Claim{}, M.InsertRow{}, M.SendFail{}, M.Finalize{}, M.Expire{}]))
    IO.print(legacy_line("legacy insert ignores the settled outbox", [M.Claim{}, M.Expire{}, M.InsertRow{}, M.SendFail{}, M.Finalize{}]))
    IO.print(legacy_line("legacy insert then sweep", [M.Claim{}, M.Expire{}, M.InsertRow{}, M.SendFail{}, M.Finalize{}, M.Sweep{}]))
