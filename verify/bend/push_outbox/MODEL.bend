import Base

type ObSt is Data:
  ObNew{}
  ObLeased{}
  ObSent{}
  ObAband{}

type DvSt is Data:
  DvNone{}
  DvPend{}
  DvSent{}
  DvDead{}
  DvFail{}

type SubSt is Data:
  SubLive{}
  SubOff{}

type World is Data:
  World{ob: ObSt, dv: DvSt, sub: SubSt}

type GoEvent is Data:
  Claim{}
  InsertRow{}
  SendOk{}
  SendDead{}
  SendFail{}
  SendExhaust{}
  Finalize{}
  Crash{}
  Expire{}
  Unsub{}
  Sweep{}

def ob_of(+w: World) -> ObSt:
  match w:
    case World{ob, dv, sub}:
      ob

def dv_of(+w: World) -> DvSt:
  match w:
    case World{ob, dv, sub}:
      dv

def sub_of(+w: World) -> SubSt:
  match w:
    case World{ob, dv, sub}:
      sub

def with_ob(+w: World, +v: ObSt) -> World:
  match v:
    case ObNew{}:
      World{ObNew{}, dv_of(w), sub_of(w)}
    case ObLeased{}:
      World{ObLeased{}, dv_of(w), sub_of(w)}
    case ObSent{}:
      World{ObSent{}, dv_of(w), sub_of(w)}
    case ObAband{}:
      World{ObAband{}, dv_of(w), sub_of(w)}

def with_dv(+w: World, +v: DvSt) -> World:
  match v:
    case DvNone{}:
      World{ob_of(w), DvNone{}, sub_of(w)}
    case DvPend{}:
      World{ob_of(w), DvPend{}, sub_of(w)}
    case DvSent{}:
      World{ob_of(w), DvSent{}, sub_of(w)}
    case DvDead{}:
      World{ob_of(w), DvDead{}, sub_of(w)}
    case DvFail{}:
      World{ob_of(w), DvFail{}, sub_of(w)}

def with_sub(+w: World, +v: SubSt) -> World:
  match v:
    case SubLive{}:
      World{ob_of(w), dv_of(w), SubLive{}}
    case SubOff{}:
      World{ob_of(w), dv_of(w), SubOff{}}

def ob_new(o: ObSt) -> Bool:
  match o:
    case ObNew{}:
      True{}
    case _:
      False{}

def ob_leased(o: ObSt) -> Bool:
  match o:
    case ObLeased{}:
      True{}
    case _:
      False{}

def ob_settled(o: ObSt) -> Bool:
  match o:
    case ObSent{}:
      True{}
    case ObAband{}:
      True{}
    case _:
      False{}

def ob_deliverable(o: ObSt) -> Bool:
  match o:
    case ObSent{}:
      False{}
    case ObAband{}:
      False{}
    case _:
      True{}

def dv_none(d: DvSt) -> Bool:
  match d:
    case DvNone{}:
      True{}
    case _:
      False{}

def dv_pend(d: DvSt) -> Bool:
  match d:
    case DvPend{}:
      True{}
    case _:
      False{}

def dv_sent(d: DvSt) -> Bool:
  match d:
    case DvSent{}:
      True{}
    case _:
      False{}

def dv_dead(d: DvSt) -> Bool:
  match d:
    case DvDead{}:
      True{}
    case _:
      False{}

def dv_fail(d: DvSt) -> Bool:
  match d:
    case DvFail{}:
      True{}
    case _:
      False{}

def sub_live(s: SubSt) -> Bool:
  match s:
    case SubLive{}:
      True{}
    case _:
      False{}

def sub_off(s: SubSt) -> Bool:
  match s:
    case SubOff{}:
      True{}
    case _:
      False{}

def not2(a: Bool) -> Bool:
  Bool.not(a)

def and2(a: Bool, b: Bool) -> Bool:
  Bool.and(a, b)

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def when(+c: Bool, +yes: World, +no: World) -> World:
  match c:
    case False{}:
      no
    case True{}:
      yes

def fresh_world() -> World:
  World{ObNew{}, DvNone{}, SubLive{}}

def ob_after_finalize(+w: World) -> ObSt:
  match w:
    case World{ob, dv, sub}:
      match ob:
        case ObSent{}:
          ObSent{}
        case ObAband{}:
          ObAband{}
        case _:
          match dv:
            case DvNone{}:
              ObSent{}
            case DvPend{}:
              ObNew{}
            case DvSent{}:
              ObSent{}
            case _:
              ObAband{}

def dv_after_expire(d: DvSt) -> DvSt:
  match d:
    case DvPend{}:
      DvDead{}
    case _:
      d

def guard_claim(+w: World) -> Bool:
  ob_new(ob_of(w))

def claim(+w: World) -> World:
  when(guard_claim(w), with_ob(w, ObLeased{}), w)

def guard_insert(+w: World) -> Bool:
  and3(sub_live(sub_of(w)), dv_none(dv_of(w)), ob_deliverable(ob_of(w)))

def guard_insert_drain(+w: World) -> Bool:
  and2(sub_off(sub_of(w)), dv_pend(dv_of(w)))

def insert_row(+w: World) -> World:
  when(guard_insert_drain(w),
    with_dv(w, DvDead{}),
    when(guard_insert(w), with_dv(w, DvPend{}), w))

def guard_send(+w: World) -> Bool:
  Bool.and(dv_pend(dv_of(w)), sub_live(sub_of(w)))

def send_ok(+w: World) -> World:
  when(guard_send(w), with_dv(w, DvSent{}), w)

def send_dead(+w: World) -> World:
  when(guard_send(w), with_sub(with_dv(w, DvDead{}), SubOff{}), w)

def send_fail(+w: World) -> World:
  w

def send_exhaust(+w: World) -> World:
  when(guard_send(w), with_dv(w, DvFail{}), w)

def finalize(+w: World) -> World:
  with_ob(w, ob_after_finalize(w))

def guard_crash(+w: World) -> Bool:
  ob_leased(ob_of(w))

def crash(+w: World) -> World:
  when(guard_crash(w), with_ob(w, ObNew{}), w)

def guard_expire(+w: World) -> Bool:
  not2(ob_settled(ob_of(w)))

def expire(+w: World) -> World:
  when(guard_expire(w),
    with_ob(with_dv(w, dv_after_expire(dv_of(w))), ObAband{}),
    w)

def guard_unsub(+w: World) -> Bool:
  sub_live(sub_of(w))

def unsub(+w: World) -> World:
  when(guard_unsub(w), with_sub(w, SubOff{}), w)

def guard_sweep(+w: World) -> Bool:
  Bool.and(ob_settled(ob_of(w)), dv_pend(dv_of(w)))

def sweep(+w: World) -> World:
  when(guard_sweep(w), with_dv(w, DvDead{}), w)

def step(+w: World, e: GoEvent) -> World:
  match e:
    case Claim{}:
      claim(w)
    case InsertRow{}:
      insert_row(w)
    case SendOk{}:
      send_ok(w)
    case SendDead{}:
      send_dead(w)
    case SendFail{}:
      send_fail(w)
    case SendExhaust{}:
      send_exhaust(w)
    case Finalize{}:
      finalize(w)
    case Crash{}:
      crash(w)
    case Expire{}:
      expire(w)
    case Unsub{}:
      unsub(w)
    case Sweep{}:
      sweep(w)

def applies(+w: World, e: GoEvent) -> Bool:
  match e:
    case Claim{}:
      guard_claim(w)
    case InsertRow{}:
      Bool.or(guard_insert(w), guard_insert_drain(w))
    case SendOk{}:
      guard_send(w)
    case SendDead{}:
      guard_send(w)
    case SendFail{}:
      guard_send(w)
    case SendExhaust{}:
      guard_send(w)
    case Finalize{}:
      True{}
    case Crash{}:
      guard_crash(w)
    case Expire{}:
      guard_expire(w)
    case Unsub{}:
      guard_unsub(w)
    case Sweep{}:
      guard_sweep(w)

def run(es: List<&2, GoEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def law_sent_absorbing(+w: World, +e: GoEvent) -> Bool:
  implies(dv_sent(dv_of(w)), dv_sent(dv_of(step(w, e))))

def law_dead_absorbing(+w: World, +e: GoEvent) -> Bool:
  implies(dv_dead(dv_of(w)), dv_dead(dv_of(step(w, e))))

def law_fail_absorbing(+w: World, +e: GoEvent) -> Bool:
  implies(dv_fail(dv_of(w)), dv_fail(dv_of(step(w, e))))

def law_off_never_sends(+w: World, +e: GoEvent) -> Bool:
  implies(Bool.and(sub_off(sub_of(w)), not2(dv_sent(dv_of(w)))), not2(dv_sent(dv_of(step(w, e)))))

def law_off_never_pends(+w: World, +e: GoEvent) -> Bool:
  implies(Bool.and(sub_off(sub_of(w)), dv_none(dv_of(w))), not2(dv_pend(dv_of(step(w, e)))))

def inv(+w: World) -> Bool:
  implies(ob_settled(ob_of(w)), not2(dv_pend(dv_of(w))))

def law_inv_preserved(+w: World, +e: GoEvent) -> Bool:
  implies(inv(w), inv(step(w, e)))

def law_repair_retires(+w: World) -> Bool:
  implies(guard_sweep(w), dv_dead(dv_of(step(w, Sweep{}))))

def event_sound(+w: World, +e: GoEvent) -> Bool:
  Bool.and(law_sent_absorbing(w, e),
    Bool.and(law_dead_absorbing(w, e),
      Bool.and(law_fail_absorbing(w, e),
        Bool.and(law_off_never_sends(w, e),
          Bool.and(law_off_never_pends(w, e), law_inv_preserved(w, e))))))

def all_events_sound(+w: World) -> Bool:
  Bool.and(event_sound(w, Claim{}),
  Bool.and(event_sound(w, InsertRow{}),
    Bool.and(event_sound(w, SendOk{}),
      Bool.and(event_sound(w, SendDead{}),
        Bool.and(event_sound(w, SendFail{}),
          Bool.and(event_sound(w, SendExhaust{}),
            Bool.and(event_sound(w, Finalize{}),
              Bool.and(event_sound(w, Crash{}),
                Bool.and(event_sound(w, Expire{}),
                  Bool.and(event_sound(w, Unsub{}),
                    event_sound(w, Sweep{})))))))))))
