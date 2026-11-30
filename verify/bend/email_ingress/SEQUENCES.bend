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

def current(+w: M.World) -> String:
  match w:
    case M.World{a, b, mb, ev}:
      match a:
        case M.AdAct{}:
          "A"
        case M.AdProv{}:
          "P"
        case _:
          ads(b)

def line(+name: String, +es: List<&2, M.GoEvent>) -> String:
  +w = M.run(es, M.fresh_world())
  name ++ " " ++ current(w) ++ mbs(M.mb_of(w)) ++ evs(M.ev_of(w)) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("provision-active-mail", [M.ProvisionA{}, M.ActivateA{}, M.MailA{}]))
    IO.print(line("mail-before-activate", [M.ProvisionA{}, M.MailA{}]))
    IO.print(line("provisioned-mail-after-activate", [M.ProvisionA{}, M.MailA{}, M.ActivateA{}, M.RetryA{}]))
    IO.print(line("duplicate-retry", [M.ProvisionA{}, M.ActivateA{}, M.MailA{}, M.RetryA{}]))
    IO.print(line("rotate-then-mail-new", [M.ProvisionA{}, M.ActivateA{}, M.RotateAB{}, M.MailB{}]))
    IO.print(line("mail-old-disabled", [M.ProvisionA{}, M.ActivateA{}, M.RotateAB{}, M.MailA{}]))
    IO.print(line("provision-race", [M.ProvisionA{}, M.ProvisionB{}]))
