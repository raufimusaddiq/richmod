import Base
import ./MODEL.bend as M

law settled_action_never_rewritten:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.settled(M.act_of(s))), M.act_same(M.act_of(M.step(e, s)), M.act_of(s))) == True{} : Bool}

law no_event_expires_an_action:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.act_same(M.act_of(M.step(e, s)), M.ActExpired{})), M.act_same(M.act_of(s), M.ActExpired{})) == True{} : Bool}

law no_event_dismisses_an_action:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.act_same(M.act_of(M.step(e, s)), M.ActDismissed{})), M.act_same(M.act_of(s), M.ActDismissed{})) == True{} : Bool}

law ignored_source_is_absorbing:
  for +e: M.Ev
  for +s: M.St
  {Bool.or(Bool.not(M.src_same(M.src_of(s), M.SIgnore{})), Bool.or(M.revives_source(e), M.src_same(M.src_of(M.step(e, s)), M.SIgnore{}))) == True{} : Bool}

law resolve_ignores_only_live_source:
  for +s: M.St
  {Bool.or(Bool.not(M.src_same(M.src_of(M.step(M.EvUserResolve{}, s)), M.SIgnore{})), Bool.or(M.src_same(M.src_of(s), M.SIgnore{}), M.act_same(M.act_of(s), M.ActOpen{}))) == True{} : Bool}

law sweep_creates_only_from_live_source:
  for +s: M.St
  {Bool.or(Bool.not(M.act_same(M.act_of(M.step(M.EvSweep{}, s)), M.ActOpen{})), Bool.or(M.act_same(M.act_of(s), M.ActOpen{}), M.live_source(M.src_of(s)))) == True{} : Bool}

law sweep_needs_no_action:
  for +s: M.St
  {Bool.or(Bool.not(M.act_same(M.act_of(M.step(M.EvSweep{}, s)), M.ActOpen{})), Bool.or(M.act_same(M.act_of(s), M.ActOpen{}), M.act_same(M.act_of(s), M.ActNone{}))) == True{} : Bool}

law resolve_needs_open:
  for +s: M.St
  {Bool.or(M.act_same(M.act_of(M.step(M.EvUserResolve{}, s)), M.act_of(s)), M.act_same(M.act_of(s), M.ActOpen{})) == True{} : Bool}

law dismissed_action_survives_source_refail:
  for +s: M.St
  {Bool.or(Bool.not(M.settled(M.act_of(s))), M.act_same(M.act_of(M.step(M.EvSweep{}, M.step(M.EvSourceRefail{}, s))), M.act_of(s))) == True{} : Bool}
