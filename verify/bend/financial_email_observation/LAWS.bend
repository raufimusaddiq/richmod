import Base
import ./MODEL.bend as M

law invariant_preserved:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), M.inv(M.step(e, s))) == True{} : Bool}

law absorbing_except_reopen:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(Bool.not(M.terminal(M.x_of(s))), Bool.or(M.reopens(e), M.x_same(M.x_of(M.step(e, s)), M.x_of(s))))) == True{} : Bool}

law dismiss_leaves_applied:
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(Bool.not(M.x_same(M.x_of(s), M.XA{})), M.st_same(M.step(M.EvWealthDismiss{}, s), s))) == True{} : Bool}

law autoapply_leaves_dismissed_wealth:
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(Bool.not(M.w_same(M.w_of(s), M.WD{})), M.st_same(M.step(M.EvAutoApply{}, s), s))) == True{} : Bool}

law ignore_requires_review:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(M.x_same(M.x_of(M.step(e, s)), M.x_of(s)), Bool.or(Bool.not(M.x_same(M.x_of(M.step(e, s)), M.XI{})), Bool.or(M.ignores_from_pending(e), M.x_same(M.x_of(s), M.XR{}))))) == True{} : Bool}

law review_has_live_item:
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(Bool.not(M.x_same(M.x_of(s), M.XR{})), Bool.not(M.i_same(M.i_of(s), M.In{})))) == True{} : Bool}

law reopen_returns_to_review:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(Bool.not(M.reopens(e)), Bool.or(M.x_same(M.x_of(M.step(e, s)), M.x_of(s)), M.x_same(M.x_of(M.step(e, s)), M.XR{})))) == True{} : Bool}

law dismissed_wealth_is_never_applied:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(Bool.not(M.w_same(M.w_of(s), M.WD{})), Bool.not(M.w_same(M.w_of(M.step(e, s)), M.WA{})))) == True{} : Bool}

law review_resolution_returns_pending:
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(Bool.not(M.x_same(M.x_of(s), M.XR{})), Bool.or(Bool.not(M.i_same(M.i_of(s), M.Ir{})), M.x_same(M.x_of(M.step(M.EvResolveEntities{}, s)), M.XP{})))) == True{} : Bool}

law wealth_apply_needs_wealth_row:
  for +s: M.St
  {Bool.or(Bool.not(M.inv(s)), Bool.or(M.st_same(M.step(M.EvWealthApplyUI{}, s), s), Bool.or(M.w_same(M.w_of(s), M.WP{}), M.w_same(M.w_of(s), M.WA{})))) == True{} : Bool}
