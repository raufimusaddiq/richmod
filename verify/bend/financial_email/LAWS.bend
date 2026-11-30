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
  for +e: M.FEvent
  {M.implies(M.inv(w), M.inv(M.step(w, e))) == True{} : Bool}

law step_preserves_invariant:
  for +w: M.World
  for +e: M.FEvent
  {M.inv(w) == True{} : Bool} -> {M.inv(M.step(w, e)) == True{} : Bool}

law run_preserves_invariant:
  for +es: List<&2, M.FEvent>
  for +w: M.World
  {M.inv(w) == True{} : Bool} -> {M.inv(M.run(es, w)) == True{} : Bool}

law reachable_invariant:
  for +es: List<&2, M.FEvent>
  {M.inv(M.run(es, M.fresh_world())) == True{} : Bool}

law succeeded_preview_absorbing:
  for +w: M.World
  for +e: M.FEvent
  {M.implies(M.prev_is_succeeded(M.world_prev(w)), M.same_prev(M.step(w, e), w)) == True{} : Bool}

law failed_preview_ignores_start:
  for +w: M.World
  {M.implies(M.prev_is_failed(M.world_prev(w)), M.same_prev(M.step(w, M.WorkerStart{}), w)) == True{} : Bool}

law failed_preview_ignores_final_fail:
  for +w: M.World
  {M.implies(M.prev_is_failed(M.world_prev(w)), M.same_prev(M.step(w, M.JobFinalFail{}), w)) == True{} : Bool}

law failed_preview_ignores_reclaim_fail:
  for +w: M.World
  {M.implies(M.prev_is_failed(M.world_prev(w)), M.same_prev(M.step(w, M.JobReclaimFail{}), w)) == True{} : Bool}

law failed_preview_ignores_config_edit:
  for +w: M.World
  {M.implies(M.prev_is_failed(M.world_prev(w)), M.same_prev(M.step(w, M.SourceConfigEdit{}), w)) == True{} : Bool}

law failed_preview_ignores_activation:
  for +w: M.World
  {M.implies(M.prev_is_failed(M.world_prev(w)), M.same_prev(M.step(w, M.SourceActivate{}), w)) == True{} : Bool}

law failed_preview_ignores_vanish:
  for +w: M.World
  {M.implies(M.prev_is_failed(M.world_prev(w)), M.same_prev(M.step(w, M.JobVanished{}), w)) == True{} : Bool}

law failed_preview_ignores_sweep:
  for +w: M.World
  {M.implies(M.prev_is_failed(M.world_prev(w)), M.same_prev(M.step(w, M.PreviewSweep{}), w)) == True{} : Bool}

law final_fail_then_success_never_revives:
  {M.prev_is_failed(M.world_prev(M.run([M.WorkerStart{}, M.JobFinalFail{}, M.WorkerSucceed{}], M.fresh_world()))) == True{} : Bool}

law reclaim_fail_then_late_success_never_revives:
  {M.prev_is_failed(M.world_prev(M.run([M.WorkerStart{}, M.JobReclaimFail{}, M.WorkerSucceed{}], M.fresh_world()))) == True{} : Bool}

law unguarded_success_would_revive_a_final_failure:
  {M.prev_is_succeeded(M.world_prev(M.apply_unguarded_succeed(M.run([M.WorkerStart{}, M.JobFinalFail{}], M.fresh_world())))) == True{} : Bool}

law unguarded_success_would_revive_a_reclaim_failure:
  {M.prev_is_succeeded(M.world_prev(M.apply_unguarded_succeed(M.run([M.WorkerStart{}, M.JobReclaimFail{}], M.fresh_world())))) == True{} : Bool}

law reclaim_fail_leaves_the_run_live:
  {M.world_eq(M.run([M.WorkerStart{}, M.JobReclaimFail{}], M.fresh_world()), M.World{M.SrcDraft{}, M.PrevFailed{}, M.CfgMatch{}, M.JobLive{}}) == True{} : Bool}

law swept_failed_preview_ignores_a_late_success:
  {M.prev_is_failed(M.world_prev(M.run([M.WorkerStart{}, M.JobVanished{}, M.PreviewSweep{}, M.WorkerSucceed{}], M.fresh_world()))) == True{} : Bool}

law vanish_leaves_an_open_preview_orphaned:
  {M.orphan_without_a_live_job(M.run([M.WorkerStart{}, M.JobVanished{}], M.fresh_world())) == True{} : Bool}

law sweep_settles_an_orphaned_preview:
  {M.world_eq(M.run([M.WorkerStart{}, M.JobVanished{}, M.PreviewSweep{}], M.fresh_world()), M.World{M.SrcDraft{}, M.PrevFailed{}, M.CfgMatch{}, M.JobNone{}}) == True{} : Bool}

law sweep_leaves_a_live_job_alone:
  for +w: M.World
  {M.implies(M.job_is_live(M.world_job(w)), M.world_eq(M.step(w, M.PreviewSweep{}), w)) == True{} : Bool}

law sweep_keeps_a_terminal_preview:
  for +w: M.World
  {M.implies(M.prev_is_terminal(M.world_prev(w)), M.world_eq(M.step(w, M.PreviewSweep{}), w)) == True{} : Bool}

law sweep_fails_only_open_previews_without_a_live_job:
  for +w: M.World
  {M.sweep_settles_orphans(w) == True{} : Bool}

law sweep_settles_an_orphan_when_it_runs:
  for +w: M.World
  {M.implies(M.orphan_without_a_live_job(w), M.prev_is_failed(M.world_prev(M.step(w, M.PreviewSweep{})))) == True{} : Bool}

law activation_needs_a_succeeded_preview_at_current_config:
  {M.world_eq(M.run([M.SourceActivate{}], M.fresh_world()), M.fresh_world()) == True{} : Bool}

law activation_after_success_is_active:
  {M.src_is_active(M.world_src(M.run([M.WorkerStart{}, M.WorkerSucceed{}, M.SourceActivate{}], M.fresh_world()))) == True{} : Bool}

law config_edit_blocks_activation:
  {M.src_is_active(M.world_src(M.run([M.WorkerStart{}, M.WorkerSucceed{}, M.SourceConfigEdit{}, M.WorkerStart{}, M.WorkerSucceed{}, M.SourceActivate{}], M.fresh_world()))) == False{} : Bool}

law disable_keeps_the_succeeded_preview:
  {M.prev_is_succeeded(M.world_prev(M.run([M.WorkerStart{}, M.WorkerSucceed{}, M.SourceDisable{}], M.fresh_world()))) == True{} : Bool}

law disabled_source_can_be_reactivated:
  {M.src_is_active(M.world_src(M.run([M.WorkerStart{}, M.WorkerSucceed{}, M.SourceDisable{}, M.SourceActivate{}], M.fresh_world()))) == True{} : Bool}
