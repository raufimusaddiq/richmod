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

def show_inv(b: Bool) -> String:
  match b:
    case True{}:
      "yes"
    case False{}:
      "no"

def line(+name: String, +es: List<&2, M.GoEvent>) -> String:
  +w = M.run(es, M.fresh_world())
  name ++ " " ++ obs(M.ob_of(w)) ++ dvs(M.dv_of(w)) ++ subs(M.sub_of(w)) ++ " inv=" ++ show_inv(M.inv(w)) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("deliver", [M.Claim{}, M.InsertRow{}, M.SendOk{}, M.Finalize{}]))
    IO.print(line("retry-succeeds", [M.Claim{}, M.InsertRow{}, M.SendFail{}, M.Finalize{}, M.Claim{}, M.InsertRow{}, M.SendOk{}, M.Finalize{}]))
    IO.print(line("exhaust", [M.Claim{}, M.InsertRow{}, M.SendExhaust{}, M.Finalize{}]))
    IO.print(line("gone", [M.Claim{}, M.InsertRow{}, M.SendDead{}, M.Finalize{}]))
    IO.print(line("crash-retry", [M.Claim{}, M.Crash{}, M.Claim{}, M.InsertRow{}, M.SendOk{}, M.Finalize{}]))
    IO.print(line("expire-before-insert", [M.Claim{}, M.Expire{}, M.InsertRow{}, M.SendFail{}, M.Finalize{}]))
    IO.print(line("unsub-then-deliver", [M.Unsub{}, M.Claim{}, M.InsertRow{}, M.Finalize{}]))
    IO.print(line("unsub-drains-pending", [M.Claim{}, M.InsertRow{}, M.SendFail{}, M.Finalize{}, M.Unsub{}, M.Claim{}, M.InsertRow{}, M.Finalize{}]))
