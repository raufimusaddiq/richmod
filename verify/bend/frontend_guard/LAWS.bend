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

law fresh_load_ok:
  {M.inv_load(M.fresh_load()) == True{} : Bool}

law fresh_drawer_ok:
  {M.inv_drawer(M.fresh_drawer()) == True{} : Bool}

law fresh_busy_ok:
  {Bool.not(M.is_busy(M.fresh_busy())) == True{} : Bool}

law load_event_checked:
  for +w: M.LoadWorld
  for +e: M.LoadEvent
  {M.implies(M.inv_load(w), M.inv_load(M.l_step(w, e))) == True{} : Bool}

law load_step_preserves_invariant:
  for +w: M.LoadWorld
  for +e: M.LoadEvent
  {M.inv_load(w) == True{} : Bool} -> {M.inv_load(M.l_step(w, e)) == True{} : Bool}

law load_run_preserves_invariant:
  for +es: List<&2, M.LoadEvent>
  for +w: M.LoadWorld
  {M.inv_load(w) == True{} : Bool} -> {M.inv_load(M.l_run(es, w)) == True{} : Bool}

law load_reachable_invariant:
  for +es: List<&2, M.LoadEvent>
  {M.inv_load(M.l_run(es, M.fresh_load())) == True{} : Bool}

law load_reachable_ready_has_data:
  for +es: List<&2, M.LoadEvent>
  {M.ready_some_ok(M.l_run(es, M.fresh_load())) == True{} : Bool}

law load_reachable_refreshing_has_data:
  for +es: List<&2, M.LoadEvent>
  {M.refreshing_some_ok(M.l_run(es, M.fresh_load())) == True{} : Bool}

law load_reachable_error_has_request:
  for +es: List<&2, M.LoadEvent>
  {M.l_error_has_request(M.l_run(es, M.fresh_load())) == True{} : Bool}

law load_reachable_loading_has_no_data:
  for +es: List<&2, M.LoadEvent>
  {M.loading_nil_ok(M.l_run(es, M.fresh_load())) == True{} : Bool}

law load_stale_ok_never_changes_state:
  for +w: M.LoadWorld
  for +id: M.Gen
  {M.l_stale_ok_noop(w, id) == True{} : Bool}

law load_stale_err_never_changes_state:
  for +w: M.LoadWorld
  for +id: M.Gen
  {M.l_stale_err_noop(w, id) == True{} : Bool}

law load_unmounted_ignores_every_event:
  for +w: M.LoadWorld
  for +e: M.LoadEvent
  {M.l_unmounted_noop(w, e) == True{} : Bool}

law load_start_keeps_data:
  for +w: M.LoadWorld
  for +e: M.LoadEvent
  {M.l_start_keeps_data(w, e) == True{} : Bool}

law drawer_event_checked:
  for +w: M.DrawerWorld
  for +e: M.DrawerEvent
  {M.implies(M.inv_drawer(w), M.inv_drawer(M.d_step(w, e))) == True{} : Bool}

law drawer_step_preserves_invariant:
  for +w: M.DrawerWorld
  for +e: M.DrawerEvent
  {M.inv_drawer(w) == True{} : Bool} -> {M.inv_drawer(M.d_step(w, e)) == True{} : Bool}

law drawer_run_preserves_invariant:
  for +es: List<&2, M.DrawerEvent>
  for +w: M.DrawerWorld
  {M.inv_drawer(w) == True{} : Bool} -> {M.inv_drawer(M.d_run(es, w)) == True{} : Bool}

law drawer_reachable_invariant:
  for +es: List<&2, M.DrawerEvent>
  {M.inv_drawer(M.d_run(es, M.fresh_drawer())) == True{} : Bool}

law drawer_reachable_ready_has_data:
  for +es: List<&2, M.DrawerEvent>
  {M.ready_data_ok(M.d_run(es, M.fresh_drawer())) == True{} : Bool}

law drawer_reachable_error_offers_retry:
  for +es: List<&2, M.DrawerEvent>
  {M.error_retry_ok(M.d_run(es, M.fresh_drawer())) == True{} : Bool}

law drawer_reachable_closed_is_empty:
  for +es: List<&2, M.DrawerEvent>
  {M.closed_ok(M.d_run(es, M.fresh_drawer())) == True{} : Bool}

law drawer_stale_ok_never_changes_state:
  for +w: M.DrawerWorld
  for +id: M.Gen
  {M.d_stale_ok_noop(w, id) == True{} : Bool}

law drawer_stale_err_never_changes_state:
  for +w: M.DrawerWorld
  for +id: M.Gen
  {M.d_stale_err_noop(w, id) == True{} : Bool}

law drawer_unmounted_ignores_every_event:
  for +w: M.DrawerWorld
  for +e: M.DrawerEvent
  {M.d_unmounted_noop(w, e) == True{} : Bool}

law drawer_retry_keeps_data:
  for +w: M.DrawerWorld
  {M.d_retry_keeps_data(w) == True{} : Bool}

law busy_begin_refused_while_busy:
  for +w: M.BusyWorld
  {M.b_begin_refused(w) == True{} : Bool}

law busy_end_without_begin_is_noop:
  for +w: M.BusyWorld
  for +token: M.Tok
  {M.b_end_free_noop(w, token) == True{} : Bool}

law busy_stale_end_would_clear_a_newer_begin:
  for +w: M.BusyWorld
  for +token: M.Tok
  {M.b_stale_end_would_clear(w, token) == True{} : Bool}

law busy_unmounted_ignores_every_event:
  for +w: M.BusyWorld
  for +e: M.BusyEvent
  {M.b_unmounted_noop(w, e) == True{} : Bool}

law busy_begin_end_pairs_one_key:
  {M.busy_eq(M.b_run([M.BBegin{}, M.BEnd{M.T1{}}], M.fresh_busy()), M.BusyWorld{M.BFree{}, M.T1{}, M.MLive{}}) == True{} : Bool}

law busy_second_begin_is_ignored:
  {M.busy_eq(M.b_run([M.BBegin{}, M.BBegin{}], M.fresh_busy()), M.BusyWorld{M.BHeld{}, M.T1{}, M.MLive{}}) == True{} : Bool}

law busy_first_end_clears:
  {Bool.not(M.is_busy(M.b_run([M.BBegin{}, M.BBegin{}, M.BEnd{M.T1{}}], M.fresh_busy()))) == True{} : Bool}

law busy_second_end_keeps_free:
  {Bool.not(M.is_busy(M.b_run([M.BBegin{}, M.BEnd{M.T1{}}, M.BEnd{M.T1{}}], M.fresh_busy()))) == True{} : Bool}
