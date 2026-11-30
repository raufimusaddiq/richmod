import Base
import ./MODEL.bend as M

def show_src(s: M.Src) -> String:
  match s:
    case M.SrcDraft{}:
      "DRAFT"
    case M.SrcActive{}:
      "ACTIVE"
    case M.SrcDisabled{}:
      "DISABLED"

def show_prev(p: M.Prev) -> String:
  match p:
    case M.PrevPending{}:
      "PENDING"
    case M.PrevProcessing{}:
      "PROCESSING"
    case M.PrevSucceeded{}:
      "SUCCEEDED"
    case M.PrevFailed{}:
      "FAILED"

def show_cfg(c: M.Cfg) -> String:
  match c:
    case M.CfgMatch{}:
      "match"
    case M.CfgStale{}:
      "stale"

def show_job(j: M.Job) -> String:
  match j:
    case M.JobNone{}:
      "none"
    case M.JobLive{}:
      "live"

def show_world(+w: M.World) -> String:
  show_src(M.world_src(w)) ++ "/" ++ show_prev(M.world_prev(w)) ++ "/" ++ show_cfg(M.world_cfg(w)) ++ "/" ++ show_job(M.world_job(w))

def show_event(e: M.FEvent) -> String:
  match e:
    case M.SourceConfigEdit{}:
      "E"
    case M.SourceActivate{}:
      "A"
    case M.SourceDisable{}:
      "D"
    case M.WorkerStart{}:
      "S"
    case M.WorkerSucceed{}:
      "W"
    case M.JobFinalFail{}:
      "F"
    case M.JobReclaimFail{}:
      "R"
    case M.JobVanished{}:
      "V"
    case M.PreviewSweep{}:
      "K"

def show_events(es: List<&2, M.FEvent>) -> String:
  match es:
    case Nil{}:
      ""
    case h <> t:
      match t:
        case Nil{}:
          show_event(h)
        case th <> tt:
          show_event(h) ++ "," ++ show_events(th <> tt)

def pick(r: Nat) -> M.FEvent:
  match r:
    case 0n:
      M.SourceConfigEdit{}
    case 1n:
      M.SourceActivate{}
    case 2n:
      M.SourceDisable{}
    case 3n:
      M.WorkerStart{}
    case 4n:
      M.WorkerSucceed{}
    case 5n:
      M.JobFinalFail{}
    case 6n:
      M.JobReclaimFail{}
    case 7n:
      M.JobVanished{}
    case _:
      M.PreviewSweep{}

def next_seed(seed: Nat) -> Nat:
  Nat.mod(Nat.add(Nat.mul(seed, 37n), 11n), 251n)

def generate(n: Nat, +seed: Nat) -> List<&2, M.FEvent>:
  match n:
    case 0n:
      Nil{}
    case 1n+p:
      pick(Nat.mod(seed, 9n)) <> generate(p, next_seed(seed))

def line(+es: List<&2, M.FEvent>) -> String:
  show_events(es) ++ "|" ++ show_world(M.run(es, M.fresh_world())) ++ "\n"

def lines(n: Nat, +seed: Nat) -> String:
  match n:
    case 0n:
      ""
    case 1n+p:
      line(generate(7n, seed)) ++ lines(p, next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(seed)))))))))

def final_fail_then_stale_success() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.JobFinalFail{}, M.WorkerSucceed{}]

def reclaim_fail_then_stale_success() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.JobReclaimFail{}, M.WorkerSucceed{}]

def reclaim_fail_only() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.JobReclaimFail{}]

def settle_then_activate() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.WorkerSucceed{}, M.SourceActivate{}]

def activate_untested() -> List<&2, M.FEvent>:
  [M.SourceActivate{}]

def edit_blocks_activation() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.WorkerSucceed{}, M.SourceConfigEdit{}, M.WorkerStart{}, M.WorkerSucceed{}, M.SourceActivate{}]

def disable_then_reactivate() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.WorkerSucceed{}, M.SourceDisable{}, M.SourceActivate{}]

def disable_after_edit_blocks_activation() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.WorkerSucceed{}, M.SourceConfigEdit{}, M.WorkerStart{}, M.WorkerSucceed{}, M.SourceDisable{}, M.SourceActivate{}]

def disable_keeps_succeeded_preview() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.WorkerSucceed{}, M.SourceDisable{}, M.WorkerStart{}, M.WorkerSucceed{}]

def orphan_then_sweep() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.JobVanished{}, M.PreviewSweep{}]

def orphan_then_sweep_then_stale_success() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.JobVanished{}, M.PreviewSweep{}, M.WorkerSucceed{}]

def live_run_survives_sweep() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.PreviewSweep{}]

def terminal_preview_survives_sweep() -> List<&2, M.FEvent>:
  [M.WorkerStart{}, M.WorkerSucceed{}, M.PreviewSweep{}]

def noop_rows() -> List<&2, M.FEvent>:
  [M.WorkerSucceed{}, M.JobFinalFail{}, M.JobReclaimFail{}, M.WorkerStart{}, M.SourceConfigEdit{}, M.SourceActivate{}, M.SourceDisable{}, M.JobVanished{}, M.PreviewSweep{}]

def table() -> String:
  line(final_fail_then_stale_success()) ++ line(reclaim_fail_then_stale_success()) ++ line(reclaim_fail_only()) ++ line(settle_then_activate()) ++ line(activate_untested()) ++ line(edit_blocks_activation()) ++ line(disable_then_reactivate()) ++ line(disable_after_edit_blocks_activation()) ++ line(disable_keeps_succeeded_preview()) ++ line(orphan_then_sweep()) ++ line(orphan_then_sweep_then_stale_success()) ++ line(live_run_survives_sweep()) ++ line(terminal_preview_survives_sweep()) ++ line(noop_rows()) ++ lines(50n, 7n)

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())
