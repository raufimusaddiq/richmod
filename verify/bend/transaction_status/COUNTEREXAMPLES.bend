import Base
import ./MODEL.bend as M

def show_st(s: M.St) -> String:
  match s:
    case M.NR{}:
      "NEEDS_REVIEW"
    case M.CF{}:
      "CONFIRMED"
    case M.VD{}:
      "VOIDED"

def show_ln(l: M.Link) -> String:
  match l:
    case M.Unlinked{}:
      "-"
    case M.ToNext{}:
      "merged->next"
    case M.ToPrev{}:
      "merged->prev"

def show_sl(s: M.Sal) -> String:
  match s:
    case M.NoSalary{}:
      "no-salary"
    case M.SalaryConfirmed{}:
      "salary=CONFIRMED"
    case M.SalaryVoided{}:
      "salary=VOIDED"

def show_bool(b: Bool) -> String:
  match b:
    case False{}:
      "false"
    case True{}:
      "true"

def show_tx(t: M.Tx) -> String:
  match t:
    case M.Tx{st, ln, sl}:
      show_st(st) ++ "/" ++ show_ln(ln) ++ "/" ++ show_sl(sl)

def show_world(+w: M.World) -> String:
  "A=" ++ show_tx(M.get(w, M.SlotA{})) ++ " B=" ++ show_tx(M.get(w, M.SlotB{})) ++ " C=" ++ show_tx(M.get(w, M.SlotC{})) ++ " | chains_live=" ++ show_bool(M.chains_live_all(w)) ++ " salary_agrees=" ++ show_bool(M.salary_all(w)) ++ " targets_never_voided=" ++ show_bool(M.targets_never_voided(w)) ++ " invariant=" ++ show_bool(M.inv(w))

def go_case(name: String, es: List<&2, M.GoEvent>) -> String:
  name ++ ": " ++ show_world(M.run(es, M.fresh_world())) ++ "\n"

def db_case(name: String, es: List<&2, M.DbEvent>) -> String:
  name ++ ": " ++ show_world(M.db_run(es, M.fresh_world())) ++ "\n"

def report() -> String:
  go_case("go chain A->B->C (literal target-never-voided fails by design)", [M.Merge{M.SlotA{}, M.Next{}}, M.Merge{M.SlotB{}, M.Next{}}]) ++ db_case("db refuses merge into voided target", [M.RawSet{M.SlotB{}, M.VD{}}, M.RawMerge{M.SlotA{}, M.Next{}}]) ++ db_case("db refuses reopening a confirmed salary transaction", [M.RawSet{M.SlotA{}, M.CF{}}, M.RawSalary{M.SlotA{}}, M.RawSet{M.SlotA{}, M.NR{}}]) ++ db_case("db refuses reviving a voided row without reversal", [M.RawSet{M.SlotA{}, M.VD{}}, M.RawSet{M.SlotA{}, M.NR{}}]) ++ db_case("db refuses salary event on unconfirmed row", [M.RawSalary{M.SlotA{}}]) ++ db_case("db revives on merge reversal", [M.RawMerge{M.SlotA{}, M.Next{}}, M.RawUnmerge{M.SlotA{}}]) ++ db_case("db refuses reversal without revival", [M.RawMerge{M.SlotA{}, M.Next{}}, M.RawMerge{M.SlotB{}, M.Next{}}, M.RawReverse{M.SlotB{}}]) ++ db_case("db refuses merging a salary transaction", [M.RawSet{M.SlotA{}, M.CF{}}, M.RawSalary{M.SlotA{}}, M.RawMerge{M.SlotA{}, M.Next{}}, M.RawUnmerge{M.SlotA{}}])

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(report())
