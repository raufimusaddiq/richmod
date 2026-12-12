import Base
import ./MODEL.bend as M

def show_item(i: M.ItemTag) -> String:
  match i:
    case M.ItemOpen{}:
      "OPEN"
    case M.ItemResolved{}:
      "RESOLVED"

def show_job(j: M.JobTag) -> String:
  match j:
    case M.JobNone{}:
      "NONE"
    case M.JobPending{}:
      "PENDING"
    case M.JobDone{superseded}:
      match superseded:
        case False{}:
          "DONE:CURRENT"
        case True{}:
          "DONE:SUPERSEDED"

def line(name: String, +job: M.JobTag) -> String:
  name ++ ": " ++ show_job(job) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("unguarded sweep re-enqueues a revision 0 event with a case and no job", M.sweep_unguarded(M.JobNone{})))
    IO.print(line("guarded sweep leaves that event alone", M.sweep(0n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobNone{})))
    IO.print(line("unguarded sweep re-enqueues an unchanged event whose job was superseded", M.sweep_unguarded(M.JobDone{True{}})))
    IO.print(line("guarded sweep still enqueues a revision 0 event without a case", M.sweep(0n, M.CaseAbsent{}, M.JobNone{})))
    IO.print(line("guarded sweep still enqueues a re-marked event once", M.sweep(1n, M.CasePresent{20260205n, M.ItemResolved{}}, M.sweep(1n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobNone{}))))
