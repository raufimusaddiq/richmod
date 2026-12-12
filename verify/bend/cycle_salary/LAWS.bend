import Base
import ./MODEL.bend as M

law basis_empty:
  {M.basis(Nil{}) == M.Bs{0n, 0n, 0n, 0n} : M.Bs}

law basis_income_counts:
  {M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}]) == M.Bs{100n, 0n, 0n, 0n} : M.Bs}

law basis_expense_subtracts:
  {M.basis([M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 30n}]) == M.Bs{0n, 30n, 0n, 0n} : M.Bs}

law basis_refund_records_inflow:
  {M.basis([M.Tx{M.KRefund{}, M.SConfirmed{}, M.PInside{}, 20n}]) == M.Bs{0n, 0n, 20n, 0n} : M.Bs}

law basis_savings_purposes:
  {M.basis([M.Tx{M.KSavings{}, M.SConfirmed{}, M.PInside{}, 10n}, M.Tx{M.KInvestment{}, M.SConfirmed{}, M.PInside{}, 20n}, M.Tx{M.KAssetPurchase{}, M.SConfirmed{}, M.PInside{}, 30n}]) == M.Bs{0n, 0n, 0n, 60n} : M.Bs}

law basis_other_transfer_purposes_not_savings:
  {M.basis([M.Tx{M.KDebtPrincipal{}, M.SConfirmed{}, M.PInside{}, 7n}, M.Tx{M.KInternalTransfer{}, M.SConfirmed{}, M.PInside{}, 11n}, M.Tx{M.KAdjustment{}, M.SConfirmed{}, M.PInside{}, 13n}, M.Tx{M.KUnclassified{}, M.SConfirmed{}, M.PInside{}, 17n}]) == M.Bs{0n, 0n, 0n, 0n} : M.Bs}

law basis_on_start_counts:
  {M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.POnStart{}, 100n}]) == M.Bs{100n, 0n, 0n, 0n} : M.Bs}

law basis_on_end_excluded:
  {M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.POnEnd{}, 100n}]) == M.Bs{0n, 0n, 0n, 0n} : M.Bs}

law basis_outside_window_excluded:
  {M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PBeforeStart{}, 100n}, M.Tx{M.KIncome{}, M.SConfirmed{}, M.PAfterEnd{}, 100n}]) == M.Bs{0n, 0n, 0n, 0n} : M.Bs}

law basis_non_confirmed_excluded:
  {M.basis([M.Tx{M.KIncome{}, M.SVoided{}, M.PInside{}, 100n}, M.Tx{M.KIncome{}, M.SNeedsReview{}, M.PInside{}, 100n}, M.Tx{M.KIncome{}, M.SPending{}, M.PInside{}, 100n}]) == M.Bs{0n, 0n, 0n, 0n} : M.Bs}

law residual_income_minus_expense:
  {M.residual(M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 30n}])) == M.Money{False{}, 70n} : M.Money}

law residual_refund_larger_than_expense:
  {M.residual(M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 30n}, M.Tx{M.KRefund{}, M.SConfirmed{}, M.PInside{}, 50n}])) == M.Money{False{}, 120n} : M.Money}

law residual_can_be_negative:
  {M.residual(M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 10n}, M.Tx{M.KExpense{}, M.SConfirmed{}, M.PInside{}, 40n}])) == M.Money{True{}, 30n} : M.Money}

law residual_subtracts_savings:
  {M.residual(M.basis([M.Tx{M.KIncome{}, M.SConfirmed{}, M.PInside{}, 100n}, M.Tx{M.KSavings{}, M.SConfirmed{}, M.PInside{}, 25n}])) == M.Money{False{}, 75n} : M.Money}

law allocation_writes_exact_sum:
  {M.allocation_written(30n, 10n, 20n, False{}, M.ItemOpen{}) == 30n : Nat}

law allocation_refuses_zero_part:
  {M.allocation_written(30n, 0n, 30n, False{}, M.ItemOpen{}) == 0n : Nat}

law allocation_refuses_repeated_account:
  {M.allocation_written(30n, 10n, 20n, True{}, M.ItemOpen{}) == 0n : Nat}

law allocation_refuses_sum_mismatch:
  {M.allocation_written(30n, 10n, 30n, False{}, M.ItemOpen{}) == 0n : Nat}

law allocation_retry_writes_nothing:
  {M.allocation_written(30n, 10n, 20n, False{}, M.ItemResolved{}) == 0n : Nat}

law allocation_refuses_zero_residual:
  {M.allocation_written(0n, 0n, 0n, False{}, M.ItemOpen{}) == 0n : Nat}

law one_primary_source:
  {M.set_primary(True{}, True{}, M.SrcB{}) == 1n : Nat}

law primary_source_created_once:
  {M.set_primary(False{}, False{}, M.SrcA{}) == 1n : Nat}

law repoint_refused_for_confirmed_event:
  {M.event_tx(M.record_same_period(M.EvConfirmed{M.TxOld{}}, M.TxNew{})) == M.TxOld{} : M.TxTag}

law repoint_accepted_for_voided_event:
  {M.event_tx(M.record_same_period(M.EvVoided{M.TxOld{}}, M.TxNew{})) == M.TxNew{} : M.TxTag}

law void_salary_closes_bounded_open_case:
  {M.void_case(True{}, M.ItemOpen{}) == M.ItemResolved{} : M.ItemTag}

law void_salary_keeps_resolved_case:
  {M.void_case(True{}, M.ItemResolved{}) == M.ItemResolved{} : M.ItemTag}

law void_salary_leaves_unbounded_case_open:
  {M.void_case(False{}, M.ItemOpen{}) == M.ItemOpen{} : M.ItemTag}

law generate_twice_keeps_one_open_review:
  {M.run_job(M.JobPending{}, M.ItemOpen{}) == M.ItemOpen{} : M.ItemTag}

law finished_generate_job_is_not_reenqueued:
  {M.enqueue(M.JobDone{False{}}) == M.JobDone{False{}} : M.JobTag}

law voided_repoint_advances_revision:
  {M.revision_after(M.EvVoided{M.TxOld{}}, 0n) == 1n : Nat}

law confirmed_repoint_keeps_revision:
  {M.revision_after(M.EvConfirmed{M.TxOld{}}, 3n) == 3n : Nat}

law remark_after_void_raises_fresh_review:
  {M.remark_cycle(M.void_case(True{}, M.ItemOpen{}), M.JobDone{True{}}) == M.ItemOpen{} : M.ItemTag}

law remark_at_same_revision_keeps_review:
  {M.remark_cycle(M.void_case(True{}, M.ItemOpen{}), M.JobDone{False{}}) == M.ItemResolved{} : M.ItemTag}

law remark_enqueues_once:
  {M.enqueue(M.enqueue(M.JobDone{True{}})) == M.JobPending{} : M.JobTag}

law remark_refreshes_cycle_window:
  {M.case_window(M.remark_case(M.CasePresent{20260205n, M.ItemResolved{}}, 20260207n, M.JobDone{True{}})) == 20260207n : Nat}

law remark_keeps_regenerated_case_open:
  {M.case_item(M.remark_case(M.CasePresent{20260205n, M.ItemResolved{}}, 20260207n, M.JobDone{True{}})) == M.ItemOpen{} : M.ItemTag}

law remark_without_superseded_job_keeps_case_resolved:
  {M.case_item(M.remark_case(M.CasePresent{20260205n, M.ItemResolved{}}, 20260207n, M.JobDone{False{}})) == M.ItemResolved{} : M.ItemTag}

law sweep_skips_revision_zero_with_case:
  {M.sweep(0n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobNone{}) == M.JobNone{} : M.JobTag}

law sweep_enqueues_revision_zero_without_case:
  {M.sweep(0n, M.CaseAbsent{}, M.JobNone{}) == M.JobPending{} : M.JobTag}

law sweep_enqueues_remark_at_new_revision:
  {M.sweep(1n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobNone{}) == M.JobPending{} : M.JobTag}

law sweep_enqueues_remark_once:
  {M.sweep(1n, M.CasePresent{20260205n, M.ItemResolved{}}, M.sweep(1n, M.CasePresent{20260205n, M.ItemResolved{}}, M.JobNone{})) == M.JobPending{} : M.JobTag}

law sweep_keeps_a_current_job:
  {M.sweep(0n, M.CaseAbsent{}, M.JobDone{False{}}) == M.JobDone{False{}} : M.JobTag}

law sweep_keeps_a_superseded_job_current_at_its_revision:
  {M.sweep(1n, M.CasePresent{20260205n, M.ItemOpen{}}, M.JobPending{}) == M.JobPending{} : M.JobTag}
