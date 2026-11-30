import Base
import ./MODEL.bend as M

law reachable_ok:
  for +es: List<&2, M.CardEvent>
  {M.ok(M.sum(M.run(es, Nil{}))) == True{} : Bool}

law one_live_card:
  for +es: List<&2, M.CardEvent>
  {M.one_live_card(M.run(es, Nil{})) == True{} : Bool}

law release_sends_oldest_active:
  for +p: List<&2, M.Card>
  for +t: List<&2, M.Card>
  for hw: {M.waiting(p) == False{} : Bool}
  for hl: {M.live_any(M.sum(List.append(&2, M.Card, p, M.QueuedActive{} <> t))) == False{} : Bool}
  {M.release(List.append(&2, M.Card, p, M.QueuedActive{} <> t)) == List.append(&2, M.Card, p, M.PendingActive{} <> t) : List<&2, M.Card>}

law release_sends_oldest_expired:
  for +p: List<&2, M.Card>
  for +t: List<&2, M.Card>
  for hw: {M.waiting(p) == False{} : Bool}
  for hl: {M.live_any(M.sum(List.append(&2, M.Card, p, M.QueuedExpired{} <> t))) == False{} : Bool}
  {M.release(List.append(&2, M.Card, p, M.QueuedExpired{} <> t)) == List.append(&2, M.Card, p, M.PendingActive{} <> t) : List<&2, M.Card>}

law closed_request_card_not_live:
  for +s: List<&2, M.Card>
  for +i: Nat
  for h: {M.request_active(M.card_at(s, i)) == True{} : Bool}
  {M.is_live(M.card_at(M.step(M.Act{M.TClose{}, i}, s), i)) == False{} : Bool}

law renew_beside_live_card_keeps_one_live_card:
  {M.live_count(M.run([M.Admit{}, M.Act{M.TDeliver{}, 0n}, M.Act{M.TExpireCopy{}, 0n}, M.Admit{}, M.Act{M.TDeliver{}, 1n}, M.Renew{0n}], Nil{})) == M.LoadOne{} : M.Load}

law renew_after_request_expiry_keeps_one_live_card:
  {M.live_count(M.run([M.Admit{}, M.Act{M.TDeliver{}, 0n}, M.Act{M.TExpire{}, 0n}, M.Admit{}, M.Renew{0n}], Nil{})) == M.LoadOne{} : M.Load}

law continue_in_place_keeps_one_live_card:
  {M.live_count(M.run([M.Admit{}, M.Act{M.TDeliver{}, 0n}, M.Admit{}, M.Continue{0n}], Nil{})) == M.LoadOne{} : M.Load}

law late_bind_yields_to_revived_card:
  {M.live_count(M.run([M.Admit{}, M.Act{M.TDeliver{}, 0n}, M.Act{M.TExpireCopy{}, 0n}, M.Admit{}, M.Act{M.TClaim{}, 1n}, M.Renew{0n}, M.Act{M.TDeliver{}, 1n}], Nil{})) == M.LoadOne{} : M.Load}
