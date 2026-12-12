import Base
import ./MODEL.bend as M

type Role is Data:
  NoMerge{}
  ActiveTarget{}
  ActiveSource{}
  ActiveBoth{}
  ReversedEarlier{}
  ReversedNow{}
  ConfirmedSalary{}

def role_target(r: Role) -> Bool:
  match r:
    case NoMerge{}:
      False{}
    case ActiveTarget{}:
      True{}
    case ActiveSource{}:
      False{}
    case ActiveBoth{}:
      True{}
    case ReversedEarlier{}:
      False{}
    case ReversedNow{}:
      False{}
    case ConfirmedSalary{}:
      False{}

def role_source(r: Role) -> Bool:
  match r:
    case NoMerge{}:
      False{}
    case ActiveTarget{}:
      False{}
    case ActiveSource{}:
      True{}
    case ActiveBoth{}:
      True{}
    case ReversedEarlier{}:
      False{}
    case ReversedNow{}:
      False{}
    case ConfirmedSalary{}:
      False{}

def role_reversing(r: Role) -> Bool:
  match r:
    case NoMerge{}:
      False{}
    case ActiveTarget{}:
      False{}
    case ActiveSource{}:
      False{}
    case ActiveBoth{}:
      False{}
    case ReversedEarlier{}:
      False{}
    case ReversedNow{}:
      True{}
    case ConfirmedSalary{}:
      False{}

def role_salary(r: Role) -> Bool:
  match r:
    case NoMerge{}:
      False{}
    case ActiveTarget{}:
      False{}
    case ActiveSource{}:
      False{}
    case ActiveBoth{}:
      False{}
    case ReversedEarlier{}:
      False{}
    case ReversedNow{}:
      False{}
    case ConfirmedSalary{}:
      True{}

def role_name(r: Role) -> String:
  match r:
    case NoMerge{}:
      "none"
    case ActiveTarget{}:
      "target"
    case ActiveSource{}:
      "source"
    case ActiveBoth{}:
      "both"
    case ReversedEarlier{}:
      "reversed"
    case ReversedNow{}:
      "reversing"
    case ConfirmedSalary{}:
      "salary"
def status_name(s: M.St) -> String:
  match s:
    case M.NR{}:
      "NEEDS_REVIEW"
    case M.CF{}:
      "CONFIRMED"
    case M.VD{}:
      "VOIDED"

def verdict(b: Bool) -> String:
  match b:
    case False{}:
      "refuse"
    case True{}:
      "accept"

def row(+from: M.St, +to: M.St, +r: Role) -> String:
  status_name(from) ++ " " ++ status_name(to) ++ " " ++ role_name(r) ++ " " ++ verdict(M.trigger_allows(from, to, role_target(r), role_source(r), role_reversing(r), Bool.and(role_salary(r), M.is_cf(from)))) ++ "\n"

def roles(+from: M.St, +to: M.St) -> String:
  row(from, to, NoMerge{}) ++ row(from, to, ActiveTarget{}) ++ row(from, to, ActiveSource{}) ++ row(from, to, ActiveBoth{}) ++ row(from, to, ReversedEarlier{}) ++ row(from, to, ReversedNow{}) ++ row(from, to, ConfirmedSalary{})

def targets(+from: M.St) -> String:
  roles(from, M.NR{}) ++ roles(from, M.CF{}) ++ roles(from, M.VD{})

def table() -> String:
  targets(M.NR{}) ++ targets(M.CF{}) ++ targets(M.VD{})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())
