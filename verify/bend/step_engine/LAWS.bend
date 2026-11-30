import Base
import ./MODEL.bend as M

law every_reachable_step_defined:
  for f: M.QFlow
  for p: M.QPhase
  {M.reachable_step(f, p) == True{} : Bool}

law fresh_cycles_start_well:
  for r: M.Res
  {M.inv(M.fresh_cyc(r)) == True{} : Bool}

law cycle_states_safe:
  for c: M.Cyc
  {M.cyc_state_ok(c) == True{} : Bool}

law cyc_step_preserves_invariant:
  for +c: M.Cyc
  for +e: M.CycEv
  {M.inv(c) == True{} : Bool} -> {M.inv(M.cyc_step(c, e)) == True{} : Bool}

law cyc_run_preserves_invariant:
  for +es: List<&2, M.CycEv>
  for +c: M.Cyc
  {M.inv(c) == True{} : Bool} -> {M.inv(M.cyc_run(es, c)) == True{} : Bool}

law reachable_cycles_stay_within_residual:
  for +es: List<&2, M.CycEv>
  for r: M.Res
  {M.inv(M.cyc_run(es, M.fresh_cyc(r))) == True{} : Bool}

law reachable_settlements_are_exact:
  for +es: List<&2, M.CycEv>
  for r: M.Res
  {M.done_is_exact(M.cyc_run(es, M.fresh_cyc(r))) == True{} : Bool}

law settled_splits_absorb_later_events:
  for +c: M.Cyc
  {M.done_absorbs_all(c) == True{} : Bool}

law cancel_writes_nothing:
  for +c: M.Cyc
  {M.cancel_clears(c) == True{} : Bool}

law live_states_progress:
  for +c: M.Cyc
  {M.progress_guarded(c) == True{} : Bool}

law ub_window_safe:
  for u: M.Ub
  for e: M.UbEv
  {M.ub_window_safe(u, e) == True{} : Bool}

law ub_phase_never_back:
  for +u: M.Ub
  for +e: M.UbEv
  {M.phase_never_back(u, M.ub_step(u, e)) == True{} : Bool}

law ub_inv_step:
  for u: M.Ub
  for e: M.UbEv
  for h: {M.ub_inv(u) == True{} : Bool}
  {M.ub_inv(M.ub_step(u, e)) == True{} : Bool}

law ub_run_creates_no_transaction:
  for +es: List<&2, M.UbEv>
  {M.ub_inv(M.ub_run(es, M.fresh_ub())) == True{} : Bool}
