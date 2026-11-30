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

def show(b: Bool) -> String:
  match b:
    case True{}:
      "yes"
    case False{}:
      "no"

def snap(+w: M.World) -> String:
  ads(M.a_of(w)) ++ ads(M.b_of(w)) ++ mbs(M.mb_of(w)) ++ evs(M.ev_of(w))

def line(name: String, +es: List<&2, M.GoEvent>) -> String:
  +w = M.run(es, M.fresh_world())
  name ++ ": " ++ snap(w) ++ " retry-ingests=" ++ show(M.law_retry_ingests(w))
    ++ " accepted-mail-ingested=" ++ show(M.accepted_mail_ingested(w)) ++ "\n"

def legacy_retry(+w: M.World) -> M.World:
  w

def legacy_ingested(+w: M.World) -> Bool:
  M.implies(Bool.and(M.mb_recv(M.mb_of(w)), M.ad_act(M.a_of(w))), M.ev_one(M.ev_of(w)))

def legacy_line(name: String, +es: List<&2, M.GoEvent>) -> String:
  +w = M.run(es, M.fresh_world())
  +l = legacy_retry(w)
  name ++ ": " ++ snap(l) ++ " ingested=" ++ show(legacy_ingested(l)) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("provisioned mail then activate", [M.ProvisionA{}, M.MailA{}, M.ActivateA{}]))
    IO.print(line("provisioned mail then activate then retry", [M.ProvisionA{}, M.MailA{}, M.ActivateA{}, M.RetryA{}]))
    IO.print(line("active mail then retry", [M.ProvisionA{}, M.ActivateA{}, M.MailA{}, M.RetryA{}]))
    IO.print(line("mail to the rotated-away address", [M.ProvisionA{}, M.ActivateA{}, M.RotateAB{}, M.MailA{}]))
    IO.print(legacy_line("legacy retry swallows provisioned mail after activate", [M.ProvisionA{}, M.MailA{}, M.ActivateA{}]))
