import Base
import ./MODEL.bend as M

law terminal_absorbing:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.terminal(M.sig_of(s))), M.sig_same(M.sig_of(M.step(e, s)), M.sig_of(s))) == True{} : Bool}

law complete_beats_late_fail:
  for +s: M.St
  {M.sig_same(M.sig_of(M.step(M.EvFail{}, M.step(M.EvComplete{}, s))), M.sig_of(M.step(M.EvComplete{}, s))) == True{} : Bool}

law fail_beats_late_complete:
  for +s: M.St
  {M.sig_same(M.sig_of(M.step(M.EvComplete{}, M.step(M.EvFail{}, s))), M.sig_of(M.step(M.EvFail{}, s))) == True{} : Bool}

law sweep_spares_live_job:
  for +s: M.St
  {Bool.or(Bool.not(M.live(M.job_of(s))), M.st_same(M.sweep(s), s)) == True{} : Bool}

law sweep_fails_orphan:
  for +s: M.St
  {Bool.or(Bool.not(M.sig_same(M.sig_of(s), M.SigPend{})), Bool.or(M.job_same(M.job_of(s), M.JPend{}), Bool.or(M.job_same(M.job_of(s), M.JRun{}), Bool.or(M.age_same(M.age_of(s), M.AFresh{}), M.sig_same(M.sig_of(M.sweep(s)), M.SigFail{}))))) == True{} : Bool}

law sweep_never_succeeds:
  for +s: M.St
  {Bool.or(Bool.not(M.sig_same(M.sig_of(M.sweep(s)), M.SigSucc{})), M.sig_same(M.sig_of(s), M.SigSucc{})) == True{} : Bool}

law sweep_idempotent:
  for +s: M.St
  {M.st_same(M.sweep(M.sweep(s)), M.sweep(s)) == True{} : Bool}

law retry_keeps_pending:
  for +s: M.St
  {Bool.or(Bool.not(M.sig_same(M.sig_of(s), M.SigPend{})), Bool.or(Bool.not(M.job_same(M.job_of(s), M.JRun{})), M.sig_same(M.sig_of(M.step(M.EvRetry{}, s)), M.SigPend{}))) == True{} : Bool}

law final_failure_fails_pending:
  for +s: M.St
  {Bool.or(Bool.not(M.sig_same(M.sig_of(s), M.SigPend{})), Bool.or(Bool.not(M.job_same(M.job_of(s), M.JRun{})), M.sig_same(M.sig_of(M.step(M.EvFinalFail{}, s)), M.SigFail{}))) == True{} : Bool}

law complete_requires_pending:
  for +s: M.St
  {Bool.or(M.sig_same(M.sig_of(M.step(M.EvComplete{}, s)), M.sig_of(s)), M.sig_same(M.sig_of(s), M.SigPend{})) == True{} : Bool}

law succeeded_is_never_swept:
  for +s: M.St
  {Bool.or(Bool.not(M.sig_same(M.sig_of(s), M.SigSucc{})), M.sig_same(M.sig_of(M.sweep(s)), M.SigSucc{})) == True{} : Bool}

law job_success_leaves_pending_for_sweep:
  for +s: M.St
  {Bool.or(Bool.not(M.job_same(M.job_of(s), M.JSucc{})), Bool.or(Bool.not(M.sig_same(M.sig_of(s), M.SigPend{})), Bool.or(M.age_same(M.age_of(s), M.AFresh{}), M.sig_same(M.sig_of(M.step(M.EvSweep{}, s)), M.SigFail{})))) == True{} : Bool}
