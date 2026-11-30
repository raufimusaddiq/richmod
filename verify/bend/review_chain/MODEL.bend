import Base

type ItemSt is Data:
  ItemOpen{}
  ItemPending{}
  ItemResolved{}
  ItemCancelled{}
  ItemExpired{}

type DecisionSt is Data:
  DecisionMissing{}
  DecisionPresent{}

type ReqSt is Data:
  ReqPending{}
  ReqOpen{}
  ReqResolved{}
  ReqExpired{}
  ReqCancelled{}

type ConvSt is Data:
  ConvMissing{}
  ConvAwaiting{}
  ConvMerchant{}
  ConvResolved{}

type World is Data:
  World{item: ItemSt, decision: DecisionSt, request: ReqSt, conv: ConvSt, txLive: Bool, txDead: Bool}

type GoEvent is Data:
  ResolveReview{}
  CancelReview{}
  ExpireReview{}
  ReviveReview{}
  StepConversation{}
  AskMerchant{}
  AnswerMerchant{}
  ReopenReview{}
  ProjectReview{}
  VoidTransaction{}

def item_of(+w: World) -> ItemSt:
  match w:
    case World{item, decision, request, conv, txLive, txDead}:
      item

def decision_of(+w: World) -> DecisionSt:
  match w:
    case World{item, decision, request, conv, txLive, txDead}:
      decision

def request_of(+w: World) -> ReqSt:
  match w:
    case World{item, decision, request, conv, txLive, txDead}:
      request

def conv_of(+w: World) -> ConvSt:
  match w:
    case World{item, decision, request, conv, txLive, txDead}:
      conv

def tx_live_of(+w: World) -> Bool:
  match w:
    case World{item, decision, request, conv, txLive, txDead}:
      txLive

def tx_dead_of(+w: World) -> Bool:
  match w:
    case World{item, decision, request, conv, txLive, txDead}:
      txDead

def with_item(+w: World, +i: ItemSt) -> World:
  match i:
    case ItemOpen{}:
      World{ItemOpen{}, decision_of(w), request_of(w), conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ItemPending{}:
      World{ItemPending{}, decision_of(w), request_of(w), conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ItemResolved{}:
      World{ItemResolved{}, decision_of(w), request_of(w), conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ItemCancelled{}:
      World{ItemCancelled{}, decision_of(w), request_of(w), conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ItemExpired{}:
      World{ItemExpired{}, decision_of(w), request_of(w), conv_of(w), tx_live_of(w), tx_dead_of(w)}

def with_decision(+w: World, +d: DecisionSt) -> World:
  match d:
    case DecisionMissing{}:
      World{item_of(w), DecisionMissing{}, request_of(w), conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case DecisionPresent{}:
      World{item_of(w), DecisionPresent{}, request_of(w), conv_of(w), tx_live_of(w), tx_dead_of(w)}

def with_request(+w: World, +r: ReqSt) -> World:
  match r:
    case ReqPending{}:
      World{item_of(w), decision_of(w), ReqPending{}, conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ReqOpen{}:
      World{item_of(w), decision_of(w), ReqOpen{}, conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ReqResolved{}:
      World{item_of(w), decision_of(w), ReqResolved{}, conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ReqExpired{}:
      World{item_of(w), decision_of(w), ReqExpired{}, conv_of(w), tx_live_of(w), tx_dead_of(w)}
    case ReqCancelled{}:
      World{item_of(w), decision_of(w), ReqCancelled{}, conv_of(w), tx_live_of(w), tx_dead_of(w)}

def with_conv(+w: World, +c: ConvSt) -> World:
  match c:
    case ConvMissing{}:
      World{item_of(w), decision_of(w), request_of(w), ConvMissing{}, tx_live_of(w), tx_dead_of(w)}
    case ConvAwaiting{}:
      World{item_of(w), decision_of(w), request_of(w), ConvAwaiting{}, tx_live_of(w), tx_dead_of(w)}
    case ConvMerchant{}:
      World{item_of(w), decision_of(w), request_of(w), ConvMerchant{}, tx_live_of(w), tx_dead_of(w)}
    case ConvResolved{}:
      World{item_of(w), decision_of(w), request_of(w), ConvResolved{}, tx_live_of(w), tx_dead_of(w)}

def with_tx(+w: World, +b: Bool) -> World:
  match b:
    case False{}:
      World{item_of(w), decision_of(w), request_of(w), conv_of(w), False{}, tx_dead_of(w)}
    case True{}:
      World{item_of(w), decision_of(w), request_of(w), conv_of(w), True{}, tx_dead_of(w)}

def with_tx_dead(+w: World, +b: Bool) -> World:
  match b:
    case False{}:
      World{item_of(w), decision_of(w), request_of(w), conv_of(w), tx_live_of(w), False{}}
    case True{}:
      World{item_of(w), decision_of(w), request_of(w), conv_of(w), tx_live_of(w), True{}}

def item_live(i: ItemSt) -> Bool:
  match i:
    case ItemOpen{}:
      True{}
    case ItemPending{}:
      True{}
    case ItemResolved{}:
      False{}
    case ItemCancelled{}:
      False{}
    case ItemExpired{}:
      False{}

def item_closed(i: ItemSt) -> Bool:
  match i:
    case ItemOpen{}:
      False{}
    case ItemPending{}:
      False{}
    case ItemResolved{}:
      True{}
    case ItemCancelled{}:
      True{}
    case ItemExpired{}:
      False{}

def item_dead(i: ItemSt) -> Bool:
  match i:
    case ItemOpen{}:
      False{}
    case ItemPending{}:
      False{}
    case ItemResolved{}:
      False{}
    case ItemCancelled{}:
      True{}
    case ItemExpired{}:
      True{}

def item_resolved(i: ItemSt) -> Bool:
  match i:
    case ItemOpen{}:
      False{}
    case ItemPending{}:
      False{}
    case ItemResolved{}:
      True{}
    case ItemCancelled{}:
      False{}
    case ItemExpired{}:
      False{}

def request_live(r: ReqSt) -> Bool:
  match r:
    case ReqPending{}:
      True{}
    case ReqOpen{}:
      True{}
    case ReqResolved{}:
      False{}
    case ReqExpired{}:
      False{}
    case ReqCancelled{}:
      False{}

def request_expired(r: ReqSt) -> Bool:
  match r:
    case ReqPending{}:
      False{}
    case ReqOpen{}:
      False{}
    case ReqResolved{}:
      False{}
    case ReqExpired{}:
      True{}
    case ReqCancelled{}:
      False{}

def conv_awaiting(c: ConvSt) -> Bool:
  match c:
    case ConvMissing{}:
      False{}
    case ConvAwaiting{}:
      True{}
    case ConvMerchant{}:
      False{}
    case ConvResolved{}:
      False{}

def conv_merchant(c: ConvSt) -> Bool:
  match c:
    case ConvMissing{}:
      False{}
    case ConvAwaiting{}:
      False{}
    case ConvMerchant{}:
      True{}
    case ConvResolved{}:
      False{}

def decision_present(d: DecisionSt) -> Bool:
  match d:
    case DecisionMissing{}:
      False{}
    case DecisionPresent{}:
      True{}

def conv_resolved(c: ConvSt) -> Bool:
  match c:
    case ConvMissing{}:
      False{}
    case ConvAwaiting{}:
      False{}
    case ConvMerchant{}:
      False{}
    case ConvResolved{}:
      True{}

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def and2(a: Bool, b: Bool) -> Bool:
  Bool.and(a, b)

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def request_after_item(+i: ItemSt, +r: ReqSt) -> ReqSt:
  match i:
    case ItemResolved{}:
      match r:
        case ReqPending{}:
          ReqResolved{}
        case ReqOpen{}:
          ReqResolved{}
        case ReqResolved{}:
          ReqResolved{}
        case ReqExpired{}:
          ReqResolved{}
        case ReqCancelled{}:
          ReqCancelled{}
    case ItemOpen{}:
      r
    case ItemPending{}:
      r
    case ItemCancelled{}:
      r
    case ItemExpired{}:
      r

def conv_after_request(+r: ReqSt, +c: ConvSt) -> ConvSt:
  match r:
    case ReqResolved{}:
      match c:
        case ConvMissing{}:
          ConvMissing{}
        case ConvAwaiting{}:
          ConvResolved{}
        case ConvMerchant{}:
          ConvMerchant{}
        case ConvResolved{}:
          ConvResolved{}
    case ReqCancelled{}:
      match c:
        case ConvMissing{}:
          ConvMissing{}
        case ConvAwaiting{}:
          ConvResolved{}
        case ConvMerchant{}:
          ConvMerchant{}
        case ConvResolved{}:
          ConvResolved{}
    case ReqPending{}:
      c
    case ReqOpen{}:
      c
    case ReqExpired{}:
      c

def conv_after_void(+c: ConvSt) -> ConvSt:
  match c:
    case ConvMissing{}:
      ConvMissing{}
    case ConvAwaiting{}:
      ConvAwaiting{}
    case ConvMerchant{}:
      ConvResolved{}
    case ConvResolved{}:
      ConvResolved{}

def when(c: Bool, +yes: World, +no: World) -> World:
  match c:
    case False{}:
      no
    case True{}:
      yes

def go_resolve(+w: World) -> World:
  +r2 = request_after_item(ItemResolved{}, request_of(w))
  +c2 = conv_after_request(r2, conv_of(w))
  when(item_live(item_of(w)), with_conv(with_request(with_item(w, ItemResolved{}), r2), c2), w)

def go_cancel(+w: World) -> World:
  +c2 = conv_after_request(ReqCancelled{}, conv_of(w))
  when(request_live(request_of(w)), with_conv(with_request(with_item(w, ItemResolved{}), ReqCancelled{}), c2), w)

def go_expire(+w: World) -> World:
  when(request_live(request_of(w)), with_request(w, ReqExpired{}), w)

def request_revivable(r: ReqSt) -> Bool:
  match r:
    case ReqPending{}:
      True{}
    case ReqOpen{}:
      True{}
    case ReqResolved{}:
      False{}
    case ReqExpired{}:
      True{}
    case ReqCancelled{}:
      False{}

def go_revive(+w: World) -> World:
  when(Bool.and(request_revivable(request_of(w)), item_live(item_of(w))), with_request(w, ReqOpen{}), w)

def go_step(+w: World) -> World:
  when(request_live(request_of(w)), with_conv(w, ConvAwaiting{}), w)

def go_ask_merchant(+w: World) -> World:
  +r2 = request_after_item(ItemResolved{}, request_of(w))
  when(Bool.and(item_live(item_of(w)), tx_live_of(w)), with_conv(with_request(with_item(w, ItemResolved{}), r2), ConvMerchant{}), w)

def go_answer_merchant(+w: World) -> World:
  when(Bool.and(conv_merchant(conv_of(w)), tx_live_of(w)), with_conv(w, ConvResolved{}), w)

def go_reopen(+w: World) -> World:
  when(Bool.and(item_resolved(item_of(w)), tx_live_of(w)), with_conv(with_decision(with_tx(with_item(w, ItemOpen{}), False{}), DecisionPresent{}), conv_after_void(conv_of(w))), w)

def go_project(+w: World) -> World:
  when(Bool.and(item_live(item_of(w)), Bool.not(request_live(request_of(w)))), with_conv(with_request(w, ReqOpen{}), ConvAwaiting{}), w)

def go_void(+w: World) -> World:
  when(tx_live_of(w), with_conv(with_tx_dead(with_tx(w, False{}), True{}), conv_after_void(conv_of(w))), w)

def step(+w: World, e: GoEvent) -> World:
  match e:
    case ResolveReview{}:
      go_resolve(w)
    case CancelReview{}:
      go_cancel(w)
    case ExpireReview{}:
      go_expire(w)
    case ReviveReview{}:
      go_revive(w)
    case StepConversation{}:
      go_step(w)
    case AskMerchant{}:
      go_ask_merchant(w)
    case AnswerMerchant{}:
      go_answer_merchant(w)
    case ReopenReview{}:
      go_reopen(w)
    case ProjectReview{}:
      go_project(w)
    case VoidTransaction{}:
      go_void(w)

def run(es: List<&2, GoEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def conv_ok(+w: World) -> Bool:
  implies(conv_awaiting(conv_of(w)), Bool.or(request_live(request_of(w)), request_expired(request_of(w))))

def agree(+w: World) -> Bool:
  Bool.and(implies(item_closed(item_of(w)), Bool.not(request_live(request_of(w)))), implies(request_live(request_of(w)), item_live(item_of(w))))

def decision_ok(+w: World) -> Bool:
  implies(item_live(item_of(w)), decision_present(decision_of(w)))

def expired_item_live(+w: World) -> Bool:
  implies(request_expired(request_of(w)), item_live(item_of(w)))

def closed_item_request_closed(+w: World) -> Bool:
  implies(item_resolved(item_of(w)), Bool.not(request_live(request_of(w))))

def dead_free(+w: World) -> Bool:
  Bool.not(item_dead(item_of(w)))

def orphan_free(+w: World) -> Bool:
  implies(conv_merchant(conv_of(w)), tx_live_of(w))

def tx_state_ok(+w: World) -> Bool:
  Bool.not(Bool.and(tx_live_of(w), tx_dead_of(w)))

def inv(+w: World) -> Bool:
  Bool.and(conv_ok(w), Bool.and(agree(w), Bool.and(decision_ok(w), Bool.and(expired_item_live(w), Bool.and(dead_free(w), Bool.and(orphan_free(w), tx_state_ok(w)))))))

def revived_item(+before: World, +after: World) -> Bool:
  Bool.and(item_resolved(item_of(before)), item_live(item_of(after)))

def is_reopen(e: GoEvent) -> Bool:
  match e:
    case ResolveReview{}:
      False{}
    case CancelReview{}:
      False{}
    case ExpireReview{}:
      False{}
    case ReviveReview{}:
      False{}
    case StepConversation{}:
      False{}
    case AskMerchant{}:
      False{}
    case AnswerMerchant{}:
      False{}
    case ReopenReview{}:
      True{}
    case ProjectReview{}:
      False{}
    case VoidTransaction{}:
      False{}

def no_item_revival(+w: World, +e: GoEvent) -> Bool:
  implies(revived_item(w, step(w, e)), is_reopen(e))

def event_ok(+w: World, +e: GoEvent) -> Bool:
  implies(inv(w), Bool.and(inv(step(w, e)), no_item_revival(w, e)))

def all_events_ok(+w: World) -> Bool:
  Bool.and(event_ok(w, ResolveReview{}), Bool.and(event_ok(w, CancelReview{}), Bool.and(event_ok(w, ExpireReview{}), Bool.and(event_ok(w, ReviveReview{}), Bool.and(event_ok(w, StepConversation{}), Bool.and(event_ok(w, AskMerchant{}), Bool.and(event_ok(w, AnswerMerchant{}), Bool.and(event_ok(w, ReopenReview{}), Bool.and(event_ok(w, ProjectReview{}), event_ok(w, VoidTransaction{}))))))))))

def fresh_world() -> World:
  World{ItemOpen{}, DecisionPresent{}, ReqPending{}, ConvAwaiting{}, True{}, False{}}

def request_resolved(r: ReqSt) -> Bool:
  match r:
    case ReqPending{}:
      False{}
    case ReqOpen{}:
      False{}
    case ReqResolved{}:
      True{}
    case ReqExpired{}:
      False{}
    case ReqCancelled{}:
      False{}

def reaches_merchant_exception(+w: World) -> Bool:
  Bool.and(conv_merchant(conv_of(w)), Bool.and(item_resolved(item_of(w)), request_resolved(request_of(w))))

def stack_after_ask_and_void(w: World) -> World:
  run([AskMerchant{}, VoidTransaction{}], w)

def void_after_merchant_question_resolves_it(+w: World) -> Bool:
  Bool.and(conv_resolved(conv_of(w)), Bool.not(tx_live_of(w)))

def answer_after_void_stays_resolved(+w: World) -> Bool:
  conv_resolved(conv_of(run([AnswerMerchant{}], w)))

def request_open(r: ReqSt) -> Bool:
  match r:
    case ReqPending{}:
      False{}
    case ReqOpen{}:
      True{}
    case ReqResolved{}:
      False{}
    case ReqExpired{}:
      False{}
    case ReqCancelled{}:
      False{}

def request_closed(r: ReqSt) -> Bool:
  match r:
    case ReqPending{}:
      False{}
    case ReqOpen{}:
      False{}
    case ReqResolved{}:
      True{}
    case ReqExpired{}:
      False{}
    case ReqCancelled{}:
      True{}

def db_revive(+w: World) -> World:
  when(request_revivable(request_of(w)), with_request(w, ReqOpen{}), w)

def revival_keeps_closed(+w: World) -> Bool:
  implies(request_closed(request_of(w)), request_closed(request_of(db_revive(w))))

def revival_extends_live(+w: World) -> Bool:
  implies(request_live(request_of(w)), request_open(request_of(db_revive(w))))

def db_event_ok(+w: World) -> Bool:
  implies(inv(w), inv(db_revive(w)))

def all_db_events_ok(+w: World) -> Bool:
  db_event_ok(w)