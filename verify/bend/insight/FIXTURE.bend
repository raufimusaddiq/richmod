import Base
import ./MODEL.bend as M

def show_sig(s: M.Sig) -> String:
  match s:
    case M.SigPend{}:
      "PENDING"
    case M.SigSucc{}:
      "SUCCEEDED"
    case M.SigFail{}:
      "FAILED"

def show_job(j: M.Job) -> String:
  match j:
    case M.JNone{}:
      "NONE"
    case M.JPend{}:
      "PENDING"
    case M.JRun{}:
      "RUNNING"
    case M.JFail{}:
      "FAILED"
    case M.JSucc{}:
      "SUCCEEDED"

def show_age(a: M.Age) -> String:
  match a:
    case M.AFresh{}:
      "FRESH"
    case M.AOld{}:
      "OLD"

def show_ev(e: M.Ev) -> String:
  match e:
    case M.EvComplete{}:
      "complete"
    case M.EvFail{}:
      "fail"
    case M.EvClaim{}:
      "claim"
    case M.EvDefer{}:
      "defer"
    case M.EvRetry{}:
      "retry"
    case M.EvFinalFail{}:
      "final_fail"
    case M.EvJobSucceed{}:
      "job_succeed"
    case M.EvSweep{}:
      "sweep"
    case M.EvOlder{}:
      "older"

def show_st(+s: M.St) -> String:
  show_sig(M.sig_of(s)) ++ " " ++ show_job(M.job_of(s)) ++ " " ++ show_age(M.age_of(s))

def row(+s: M.St, +e: M.Ev) -> String:
  show_st(s) ++ "|" ++ show_ev(e) ++ "|" ++ show_st(M.step(e, s)) ++ "\n"

def evs(+s: M.St) -> String:
  row(s, M.EvComplete{}) ++ row(s, M.EvFail{}) ++ row(s, M.EvClaim{}) ++ row(s, M.EvDefer{}) ++ row(s, M.EvRetry{}) ++ row(s, M.EvFinalFail{}) ++ row(s, M.EvJobSucceed{}) ++ row(s, M.EvSweep{}) ++ row(s, M.EvOlder{})

def ages(a: M.Sig, j: M.Job, g: M.Age) -> String:
  evs(M.St{a, j, g})

def jobs(+a: M.Sig, +j: M.Job) -> String:
  ages(a, j, M.AFresh{}) ++ ages(a, j, M.AOld{})

def job_all(+a: M.Sig) -> String:
  jobs(a, M.JNone{}) ++ jobs(a, M.JPend{}) ++ jobs(a, M.JRun{}) ++ jobs(a, M.JFail{}) ++ jobs(a, M.JSucc{})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(job_all(M.SigPend{}) ++ job_all(M.SigSucc{}) ++ job_all(M.SigFail{}))
