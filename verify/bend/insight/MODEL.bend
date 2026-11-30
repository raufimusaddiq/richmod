import Base

type Sig is Data:
  SigPend{}
  SigSucc{}
  SigFail{}

type Job is Data:
  JNone{}
  JPend{}
  JRun{}
  JFail{}
  JSucc{}

type Age is Data:
  AFresh{}
  AOld{}

type St is Data:
  St{sig: Sig, job: Job, age: Age}

def live(j: Job) -> Bool:
  match j:
    case JPend{}:
      True{}
    case JRun{}:
      True{}
    case _:
      False{}

def terminal(s: Sig) -> Bool:
  match s:
    case SigPend{}:
      False{}
    case _:
      True{}

def sig_of(s: St) -> Sig:
  match s:
    case St{a, j, g}:
      a

def job_of(s: St) -> Job:
  match s:
    case St{a, j, g}:
      j

def age_of(s: St) -> Age:
  match s:
    case St{a, j, g}:
      g

def set_sig(a: Sig, s: St) -> St:
  match s:
    case St{_, j, g}:
      St{a, j, g}

def set_job(j: Job, s: St) -> St:
  match s:
    case St{a, _, g}:
      St{a, j, g}

def sweep(s: St) -> St:
  match s:
    case St{SigPend{}, JPend{}, AOld{}}:
      s
    case St{SigPend{}, JRun{}, AOld{}}:
      s
    case St{SigPend{}, j, AOld{}}:
      set_sig(SigFail{}, s)
    case _:
      s

type Ev is Data:
  EvComplete{}
  EvFail{}
  EvClaim{}
  EvDefer{}
  EvRetry{}
  EvFinalFail{}
  EvJobSucceed{}
  EvSweep{}
  EvOlder{}

def step(e: Ev, s: St) -> St:
  match e:
    case EvComplete{}:
      match s:
        case St{SigPend{}, j, g}:
          set_sig(SigSucc{}, s)
        case _:
          s
    case EvFail{}:
      match s:
        case St{SigPend{}, j, g}:
          set_sig(SigFail{}, s)
        case _:
          s
    case EvClaim{}:
      match s:
        case St{a, JPend{}, g}:
          set_job(JRun{}, s)
        case _:
          s
    case EvDefer{}:
      match s:
        case St{a, JRun{}, g}:
          set_job(JPend{}, s)
        case _:
          s
    case EvRetry{}:
      match s:
        case St{a, JRun{}, g}:
          set_job(JPend{}, s)
        case _:
          s
    case EvFinalFail{}:
      match s:
        case St{SigPend{}, JRun{}, g}:
          set_sig(SigFail{}, set_job(JFail{}, s))
        case St{a, JRun{}, g}:
          set_job(JFail{}, s)
        case _:
          s
    case EvJobSucceed{}:
      match s:
        case St{a, JRun{}, g}:
          set_job(JSucc{}, s)
        case _:
          s
    case EvSweep{}:
      sweep(s)
    case EvOlder{}:
      match s:
        case St{a, j, AFresh{}}:
          St{a, j, AOld{}}
        case _:
          s

def sig_same(a: Sig, b: Sig) -> Bool:
  match a b:
    case SigPend{} SigPend{}:
      True{}
    case SigSucc{} SigSucc{}:
      True{}
    case SigFail{} SigFail{}:
      True{}
    case _ _:
      False{}

def job_same(a: Job, b: Job) -> Bool:
  match a b:
    case JNone{} JNone{}:
      True{}
    case JPend{} JPend{}:
      True{}
    case JRun{} JRun{}:
      True{}
    case JFail{} JFail{}:
      True{}
    case JSucc{} JSucc{}:
      True{}
    case _ _:
      False{}

def age_same(a: Age, b: Age) -> Bool:
  match a b:
    case AFresh{} AFresh{}:
      True{}
    case AOld{} AOld{}:
      True{}
    case _ _:
      False{}

def st_same(a: St, b: St) -> Bool:
  match a b:
    case St{x1, y1, z1} St{x2, y2, z2}:
      Bool.and(sig_same(x1, x2), Bool.and(job_same(y1, y2), age_same(z1, z2)))

