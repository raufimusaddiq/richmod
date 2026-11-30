import Base
import ./MODEL.bend as M

law lock_total:
  for +t: M.Tx
  {M.is_reason(M.lock(t)) == True{} : Bool}

law editable_iff_all_ok:
  for +t: M.Tx
  {Bool.and(M.implies(M.editable(t), M.all_ok(t)), M.implies(M.all_ok(t), M.editable(t))) == True{} : Bool}

law not_confirmed_wins:
  for +t: M.Tx
  {M.implies(Bool.not(Nat.is_eq(M.n_st(M.tx_st(t)), 0n)), M.reason_eq(M.lock(t), M.RNotConfirmed{})) == True{} : Bool}

law transfer_or_wealth_wins:
  for +t: M.Tx
  {M.implies(Bool.and(Nat.is_eq(M.n_st(M.tx_st(t)), 0n), Bool.or(Nat.is_eq(M.n_kind(M.tx_kind(t)), 2n), Nat.is_eq(M.n_flag(M.tx_wealth(t)), 1n))), M.reason_eq(M.lock(t), M.RTransfer{})) == True{} : Bool}

law type_wins_over_salary:
  for +t: M.Tx
  {M.implies(Bool.and(Nat.is_eq(M.n_st(M.tx_st(t)), 0n), Bool.and(Nat.is_eq(M.n_flag(M.tx_wealth(t)), 0n), Bool.or(Nat.is_eq(M.n_kind(M.tx_kind(t)), 3n), Nat.is_eq(M.n_kind(M.tx_kind(t)), 4n)))), M.reason_eq(M.lock(t), M.RType{})) == True{} : Bool}

law salary_wins_over_merge:
  for +t: M.Tx
  {M.implies(Bool.and(Nat.is_eq(M.n_st(M.tx_st(t)), 0n), Bool.and(Nat.is_eq(M.n_flag(M.tx_wealth(t)), 0n), Bool.and(Bool.or(Nat.is_eq(M.n_kind(M.tx_kind(t)), 0n), Nat.is_eq(M.n_kind(M.tx_kind(t)), 1n)), Nat.is_eq(M.n_flag(M.tx_salary(t)), 1n)))), M.reason_eq(M.lock(t), M.RSalary{})) == True{} : Bool}

law merge_wins_over_source:
  for +t: M.Tx
  {M.implies(Bool.and(Nat.is_eq(M.n_st(M.tx_st(t)), 0n), Bool.and(Nat.is_eq(M.n_flag(M.tx_wealth(t)), 0n), Bool.and(Bool.or(Nat.is_eq(M.n_kind(M.tx_kind(t)), 0n), Nat.is_eq(M.n_kind(M.tx_kind(t)), 1n)), Bool.and(Nat.is_eq(M.n_flag(M.tx_salary(t)), 0n), Nat.is_eq(M.n_flag(M.tx_merge(t)), 1n))))), M.reason_eq(M.lock(t), M.RMerged{})) == True{} : Bool}

law source_is_last:
  for +t: M.Tx
  {M.implies(Bool.and(Nat.is_eq(M.n_st(M.tx_st(t)), 0n), Bool.and(Nat.is_eq(M.n_flag(M.tx_wealth(t)), 0n), Bool.and(Bool.or(Nat.is_eq(M.n_kind(M.tx_kind(t)), 0n), Nat.is_eq(M.n_kind(M.tx_kind(t)), 1n)), Bool.and(Nat.is_eq(M.n_flag(M.tx_salary(t)), 0n), Bool.and(Nat.is_eq(M.n_flag(M.tx_merge(t)), 0n), Nat.is_eq(M.n_ev(M.tx_ev(t)), 1n)))))), M.reason_eq(M.lock(t), M.RSource{})) == True{} : Bool}

law web_matches_domain:
  for a: M.Ago
  for f: M.Flag
  {M.web_accept(a, f) == M.domain_accept(a, f) : Bool}

law ubah_matches_domain:
  for a: M.Ago
  for f: M.Flag
  {M.ubah_accept(a, f) == M.domain_accept(a, f) : Bool}

law assistant_matches_domain:
  for a: M.Ago
  for f: M.Flag
  {M.assistant_accept(a, f) == M.domain_accept(a, f) : Bool}

law deadline_refusal_exact:
  for a: M.Ago
  for f: M.Flag
  {M.web_refuses(a, f) == Bool.not(M.domain_accept(a, f)) : Bool}

law edit_preserves_status:
  for +e: M.EditEv
  for +w: M.World
  {Nat.is_eq(M.n_st(M.w_st(M.step(w, e))), M.n_st(M.w_st(w))) == True{} : Bool}

law edit_preserves_transaction_count:
  for +e: M.EditEv
  for +w: M.World
  {Nat.is_eq(M.n_cnt(M.w_created(M.step(w, e))), M.n_cnt(M.w_created(w))) == True{} : Bool}

law write_bumps_version:
  for +e: M.EditEv
  for +w: M.World
  {M.implies(M.wrote(w, e), Nat.is_eq(M.n_ver(M.w_ver(M.step(w, e))), 1n)) == True{} : Bool}

law stale_second_loses:
  for +e: M.EditEv
  for +w: M.World
  {M.implies(M.wrote(w, e), Bool.not(M.wrote(M.step(w, e), M.reissue(e)))) == True{} : Bool}

law refused_keeps_version:
  for +e: M.EditEv
  for +w: M.World
  {M.implies(Bool.not(M.wrote(w, e)), Nat.is_eq(M.n_ver(M.w_ver(M.step(w, e))), M.n_ver(M.w_ver(w)))) == True{} : Bool}

law refused_keeps_audits:
  for +e: M.EditEv
  for +w: M.World
  {M.implies(Bool.not(M.wrote(w, e)), Nat.is_eq(M.n_cnt(M.w_audits(M.step(w, e))), M.n_cnt(M.w_audits(w)))) == True{} : Bool}

law write_adds_one_audit:
  for +e: M.EditEv
  for +w: M.World
  {M.implies(Bool.and(Nat.is_lt(M.n_cnt(M.w_audits(w)), 2n), M.wrote(w, e)), Bool.not(Nat.is_eq(M.n_cnt(M.w_audits(M.step(w, e))), M.n_cnt(M.w_audits(w))))) == True{} : Bool}

law noop_writes_nothing:
  for +e: M.EditEv
  for +w: M.World
  {M.implies(Bool.not(M.changed(w, e)), Bool.and(Nat.is_eq(M.n_ver(M.w_ver(M.step(w, e))), M.n_ver(M.w_ver(w))), Nat.is_eq(M.n_cnt(M.w_audits(M.step(w, e))), M.n_cnt(M.w_audits(w))))) == True{} : Bool}

law edit_never_rewrites_counterparty:
  for +e: M.EditEv
  for +w: M.World
  {M.fact_counterparty_kept(w, e) == True{} : Bool}

law merchant_rename_sets_name:
  for +e: M.EditEv
  for +w: M.World
  {M.merchant_sets_name(w, e) == True{} : Bool}

law noop_keeps_amount:
  for +w: M.World
  for +n: M.Amt
  for +t: M.Tok
  {M.implies(Bool.not(M.changed(w, M.EAmount{n, t})), M.fact_amount_kept(w, M.EAmount{n, t})) == True{} : Bool}

law noop_keeps_day:
  for +w: M.World
  for +d: M.DayV
  for +t: M.Tok
  {M.implies(Bool.not(M.changed(w, M.EDate{d, t})), M.fact_day_kept(w, M.EDate{d, t})) == True{} : Bool}

law transfer_category_never_written:
  for +w: M.World
  for +c: M.CatV
  for +t: M.Tok
  {M.implies(M.kind_transfer(M.w_kind(w)), Bool.not(M.wrote(w, M.ECategory{c, t}))) == True{} : Bool}

law transfer_account_never_written:
  for +w: M.World
  for +a: M.AcctV
  for +t: M.Tok
  {M.implies(M.kind_transfer(M.w_kind(w)), Bool.not(M.wrote(w, M.EAccount{a, t}))) == True{} : Bool}

law transfer_merchant_never_written:
  for +w: M.World
  for +m: M.MerV
  for +t: M.Tok
  {M.implies(M.kind_transfer(M.w_kind(w)), Bool.not(M.wrote(w, M.EMerchant{m, t}))) == True{} : Bool}

law ubah_edit_only_before_deadline:
  for +u: M.Ub
  for +e: M.UbEv
  {M.ub_edit_exact(u, e) == True{} : Bool}

law ubah_closed_absorbs:
  for +u: M.Ub
  for +e: M.UbEv
  {M.ub_closed_absorbs(u, e) == True{} : Bool}

law ubah_window_never_extends:
  for +u: M.Ub
  for +e: M.UbEv
  {M.ub_until_kept(u, e) == True{} : Bool}

law ubah_tap_closes_after_deadline:
  for +u: M.Ub
  for +e: M.UbEv
  {M.ub_tap_closes(u, e) == True{} : Bool}

law ubah_text_never_closes:
  for +u: M.Ub
  for +e: M.UbEv
  {M.ub_text_keeps_closed(u, e) == True{} : Bool}
