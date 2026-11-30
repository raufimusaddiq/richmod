import Base
import ./MODEL.bend as M

law and_left:
  for a: Bool
  for b: Bool
  {Bool.and(a, b) == True{} : Bool} -> {a == True{} : Bool}

law and_right:
  for a: Bool
  for b: Bool
  {Bool.and(a, b) == True{} : Bool} -> {b == True{} : Bool}

law implies_elim:
  for a: Bool
  for b: Bool
  {M.implies(a, b) == True{} : Bool} -> {a == True{} : Bool} -> {b == True{} : Bool}

law fresh_world_ok:
  {M.inv(M.fresh_world()) == True{} : Bool}

law event_checked:
  for +w: M.World
  for +e: M.JobEvent
  {M.implies(M.inv(w), M.inv(M.step(w, e))) == True{} : Bool}

law terminal_states_are_absorbing:
  for +w: M.World
  for +e: M.JobEvent
  {M.implies(M.is_terminal(M.job_st(w)), M.world_eq(M.step(w, e), w)) == True{} : Bool}

law stale_worker_settles_nothing:
  for +w: M.World
  for +who: M.Worker
  {M.implies(M.inv(w), M.stale_noop(w, who)) == True{} : Bool}

law step_preserves_invariant:
  for +w: M.World
  for +e: M.JobEvent
  {M.inv(w) == True{} : Bool} -> {M.inv(M.step(w, e)) == True{} : Bool}

law run_preserves_invariant:
  for +es: List<&2, M.JobEvent>
  for +w: M.World
  {M.inv(w) == True{} : Bool} -> {M.inv(M.run(es, w)) == True{} : Bool}

law reachable_invariant:
  for +es: List<&2, M.JobEvent>
  {M.inv(M.run(es, M.fresh_world())) == True{} : Bool}

law reachable_attempts_ok:
  for +es: List<&2, M.JobEvent>
  {M.attempts_ok(M.run(es, M.fresh_world())) == True{} : Bool}

law reachable_shape_ok:
  for +es: List<&2, M.JobEvent>
  {M.shape_ok(M.run(es, M.fresh_world())) == True{} : Bool}

law reachable_failed_ran_final_failure:
  for +es: List<&2, M.JobEvent>
  {M.shape_failed(M.run(es, M.fresh_world())) == True{} : Bool}

law reclaim_past_max_fails:
  {M.is_failed(M.job_st(M.run([M.ExpireLease{}, M.Claim{M.Worker2{}}], M.stuck_world()))) == True{} : Bool}

law reclaim_past_max_runs_the_terminal_step:
  {M.ran_final_failure(M.run([M.ExpireLease{}, M.Claim{M.Worker2{}}], M.stuck_world())) == True{} : Bool}

law stale_settle_after_reclaim_changes_nothing:
  {M.run([M.ExpireLease{}, M.Claim{M.Worker2{}}, M.Succeed{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.DeferJob{M.Worker1{}}, M.ReleaseJob{M.Worker1{}}], M.stuck_world()) == M.run([M.ExpireLease{}, M.Claim{M.Worker2{}}], M.stuck_world()) : M.World}

law success_is_absorbing:
  {M.is_succeeded(M.job_st(M.run([M.Claim{M.Worker1{}}, M.Succeed{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}], M.fresh_world()))) == True{} : Bool}

law failure_is_absorbing:
  {M.ran_final_failure(M.run([M.Claim{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.Claim{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}], M.fresh_world())) == True{} : Bool}

law defer_returns_the_attempt:
  {M.job_attempts(M.run([M.Claim{M.Worker1{}}, M.DeferJob{M.Worker1{}}], M.fresh_world())) == M.A0{} : M.Attempts}

law release_returns_the_attempt:
  {M.job_attempts(M.run([M.Claim{M.Worker1{}}, M.ReleaseJob{M.Worker1{}}], M.fresh_world())) == M.A0{} : M.Attempts}

law owner_can_renew_before_reclaim:
  {M.lease_live(M.job_lease(M.run([M.Claim{M.Worker1{}}, M.ExpireLease{}, M.RenewLease{M.Worker1{}}], M.fresh_world()))) == True{} : Bool}

law renewed_lease_blocks_reclaim:
  {M.job_owner(M.run([M.Claim{M.Worker1{}}, M.ExpireLease{}, M.RenewLease{M.Worker1{}}, M.Claim{M.Worker2{}}], M.fresh_world())) == M.W1{} : M.Owner}
