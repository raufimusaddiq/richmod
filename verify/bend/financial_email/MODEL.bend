import Base

type Src is Data:
  SrcDraft{}
  SrcActive{}
  SrcDisabled{}

type Prev is Data:
  PrevPending{}
  PrevProcessing{}
  PrevSucceeded{}
  PrevFailed{}

type Cfg is Data:
  CfgMatch{}
  CfgStale{}

type Job is Data:
  JobNone{}
  JobLive{}

type World is Data:
  World{src: Src, prev: Prev, cfg: Cfg, job: Job}

type FEvent is Data:
  SourceConfigEdit{}
  SourceActivate{}
  SourceDisable{}
  WorkerStart{}
  WorkerSucceed{}
  JobFinalFail{}
  JobReclaimFail{}
  JobVanished{}
  PreviewSweep{}

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def src_is_active(s: Src) -> Bool:
  match s:
    case SrcActive{}:
      True{}
    case _:
      False{}

def cfg_is_match(c: Cfg) -> Bool:
  match c:
    case CfgMatch{}:
      True{}
    case _:
      False{}

def prev_is_pending(p: Prev) -> Bool:
  match p:
    case PrevPending{}:
      True{}
    case _:
      False{}

def prev_is_processing(p: Prev) -> Bool:
  match p:
    case PrevProcessing{}:
      True{}
    case _:
      False{}

def prev_is_succeeded(p: Prev) -> Bool:
  match p:
    case PrevSucceeded{}:
      True{}
    case _:
      False{}

def prev_is_failed(p: Prev) -> Bool:
  match p:
    case PrevFailed{}:
      True{}
    case _:
      False{}

def job_is_none(j: Job) -> Bool:
  match j:
    case JobNone{}:
      True{}
    case _:
      False{}

def job_is_live(j: Job) -> Bool:
  match j:
    case JobLive{}:
      True{}
    case _:
      False{}

def open_for_start(+p: Prev) -> Bool:
  Bool.or(prev_is_pending(p), prev_is_processing(p))

def prev_is_open(+p: Prev) -> Bool:
  Bool.or(prev_is_pending(p), prev_is_processing(p))

def prev_is_terminal(+p: Prev) -> Bool:
  Bool.or(prev_is_succeeded(p), prev_is_failed(p))

def apply_edit(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match src:
        case SrcActive{}:
          w
        case _:
          World{SrcDraft{}, prev, CfgStale{}, job}

def apply_activate(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match src:
        case SrcActive{}:
          w
        case _:
          match prev cfg:
            case PrevSucceeded{} CfgMatch{}:
              World{SrcActive{}, prev, cfg, job}
            case _ _:
              w

def apply_disable(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      World{SrcDisabled{}, prev, cfg, job}

def apply_start(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match prev:
        case PrevPending{}:
          World{src, PrevProcessing{}, cfg, JobLive{}}
        case PrevProcessing{}:
          World{src, PrevProcessing{}, cfg, JobLive{}}
        case _:
          w

def apply_succeed(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match prev:
        case PrevPending{}:
          World{src, PrevSucceeded{}, cfg, JobNone{}}
        case PrevProcessing{}:
          World{src, PrevSucceeded{}, cfg, JobNone{}}
        case _:
          w

def apply_unguarded_succeed(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      World{src, PrevSucceeded{}, cfg, JobNone{}}

def apply_final_fail(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match prev:
        case PrevPending{}:
          World{src, PrevFailed{}, cfg, JobNone{}}
        case PrevProcessing{}:
          World{src, PrevFailed{}, cfg, JobNone{}}
        case _:
          w

def apply_reclaim_fail(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match prev:
        case PrevPending{}:
          World{src, PrevFailed{}, cfg, job}
        case PrevProcessing{}:
          World{src, PrevFailed{}, cfg, job}
        case _:
          w

def apply_vanish(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match job:
        case JobLive{}:
          World{src, prev, cfg, JobNone{}}
        case _:
          w

def apply_sweep(w: World) -> World:
  match w:
    case World{src, prev, cfg, job}:
      match prev:
        case PrevPending{}:
          match job:
            case JobNone{}:
              World{src, PrevFailed{}, cfg, job}
            case JobLive{}:
              w
        case PrevProcessing{}:
          match job:
            case JobNone{}:
              World{src, PrevFailed{}, cfg, job}
            case JobLive{}:
              w
        case _:
          w

def step(w: World, e: FEvent) -> World:
  match e:
    case SourceConfigEdit{}:
      apply_edit(w)
    case SourceActivate{}:
      apply_activate(w)
    case SourceDisable{}:
      apply_disable(w)
    case WorkerStart{}:
      apply_start(w)
    case WorkerSucceed{}:
      apply_succeed(w)
    case JobFinalFail{}:
      apply_final_fail(w)
    case JobReclaimFail{}:
      apply_reclaim_fail(w)
    case JobVanished{}:
      apply_vanish(w)
    case PreviewSweep{}:
      apply_sweep(w)

def run(es: List<&2, FEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def fresh_world() -> World:
  World{SrcDraft{}, PrevPending{}, CfgMatch{}, JobNone{}}

def world_src(w: World) -> Src:
  match w:
    case World{src, prev, cfg, job}:
      src

def world_prev(w: World) -> Prev:
  match w:
    case World{src, prev, cfg, job}:
      prev

def world_cfg(w: World) -> Cfg:
  match w:
    case World{src, prev, cfg, job}:
      cfg

def world_job(w: World) -> Job:
  match w:
    case World{src, prev, cfg, job}:
      job

def orphan_without_a_live_job(+w: World) -> Bool:
  Bool.and(prev_is_open(world_prev(w)), job_is_none(world_job(w)))

def sweep_settles_orphans(+w: World) -> Bool:
  Bool.not(orphan_without_a_live_job(step(w, PreviewSweep{})))

def active_implies_match(+w: World) -> Bool:
  implies(src_is_active(world_src(w)), cfg_is_match(world_cfg(w)))

def inv(+w: World) -> Bool:
  active_implies_match(w)

def src_eq(a: Src, b: Src) -> Bool:
  match a b:
    case SrcDraft{} SrcDraft{}:
      True{}
    case SrcActive{} SrcActive{}:
      True{}
    case SrcDisabled{} SrcDisabled{}:
      True{}
    case _ _:
      False{}

def prev_eq(a: Prev, b: Prev) -> Bool:
  match a b:
    case PrevPending{} PrevPending{}:
      True{}
    case PrevProcessing{} PrevProcessing{}:
      True{}
    case PrevSucceeded{} PrevSucceeded{}:
      True{}
    case PrevFailed{} PrevFailed{}:
      True{}
    case _ _:
      False{}

def cfg_eq(a: Cfg, b: Cfg) -> Bool:
  match a b:
    case CfgMatch{} CfgMatch{}:
      True{}
    case CfgStale{} CfgStale{}:
      True{}
    case _ _:
      False{}

def job_eq(a: Job, b: Job) -> Bool:
  match a b:
    case JobNone{} JobNone{}:
      True{}
    case JobLive{} JobLive{}:
      True{}
    case _ _:
      False{}

def world_eq(+a: World, +b: World) -> Bool:
  match a b:
    case World{s1, p1, c1, j1} World{s2, p2, c2, j2}:
      Bool.and(src_eq(s1, s2), Bool.and(prev_eq(p1, p2), Bool.and(cfg_eq(c1, c2), job_eq(j1, j2))))

def same_prev(+a: World, +b: World) -> Bool:
  prev_eq(world_prev(a), world_prev(b))

def same_job(+a: World, +b: World) -> Bool:
  job_eq(world_job(a), world_job(b))

def same_src(+a: World, +b: World) -> Bool:
  src_eq(world_src(a), world_src(b))
