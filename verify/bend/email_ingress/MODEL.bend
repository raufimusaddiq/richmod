import Base

type AdSt is Data:
  AdNone{}
  AdProv{}
  AdAct{}
  AdDis{}

type MbSt is Data:
  MbNone{}
  MbRecv{}
  MbIngest{}

type EvSt is Data:
  EvZero{}
  EvOne{}
  EvTwo{}

type World is Data:
  World{a: AdSt, b: AdSt, mb: MbSt, ev: EvSt}

type GoEvent is Data:
  ProvisionA{}
  ProvisionB{}
  ActivateA{}
  ActivateB{}
  RotateAB{}
  RotateBA{}
  MailA{}
  MailB{}
  RetryA{}
  RetryB{}

def a_of(+w: World) -> AdSt:
  match w:
    case World{a, b, mb, ev}:
      a

def b_of(+w: World) -> AdSt:
  match w:
    case World{a, b, mb, ev}:
      b

def mb_of(+w: World) -> MbSt:
  match w:
    case World{a, b, mb, ev}:
      mb

def ev_of(+w: World) -> EvSt:
  match w:
    case World{a, b, mb, ev}:
      ev

def with_a(+w: World, +v: AdSt) -> World:
  match v:
    case AdNone{}:
      World{AdNone{}, b_of(w), mb_of(w), ev_of(w)}
    case AdProv{}:
      World{AdProv{}, b_of(w), mb_of(w), ev_of(w)}
    case AdAct{}:
      World{AdAct{}, b_of(w), mb_of(w), ev_of(w)}
    case AdDis{}:
      World{AdDis{}, b_of(w), mb_of(w), ev_of(w)}

def with_b(+w: World, +v: AdSt) -> World:
  match v:
    case AdNone{}:
      World{a_of(w), AdNone{}, mb_of(w), ev_of(w)}
    case AdProv{}:
      World{a_of(w), AdProv{}, mb_of(w), ev_of(w)}
    case AdAct{}:
      World{a_of(w), AdAct{}, mb_of(w), ev_of(w)}
    case AdDis{}:
      World{a_of(w), AdDis{}, mb_of(w), ev_of(w)}

def with_mb(+w: World, +v: MbSt) -> World:
  match v:
    case MbNone{}:
      World{a_of(w), b_of(w), MbNone{}, ev_of(w)}
    case MbRecv{}:
      World{a_of(w), b_of(w), MbRecv{}, ev_of(w)}
    case MbIngest{}:
      World{a_of(w), b_of(w), MbIngest{}, ev_of(w)}

def with_ev(+w: World, +v: EvSt) -> World:
  match v:
    case EvZero{}:
      World{a_of(w), b_of(w), mb_of(w), EvZero{}}
    case EvOne{}:
      World{a_of(w), b_of(w), mb_of(w), EvOne{}}
    case EvTwo{}:
      World{a_of(w), b_of(w), mb_of(w), EvTwo{}}

def ad_none(s: AdSt) -> Bool:
  match s:
    case AdNone{}:
      True{}
    case _:
      False{}

def ad_prov(s: AdSt) -> Bool:
  match s:
    case AdProv{}:
      True{}
    case _:
      False{}

def ad_act(s: AdSt) -> Bool:
  match s:
    case AdAct{}:
      True{}
    case _:
      False{}

def ad_dis(s: AdSt) -> Bool:
  match s:
    case AdDis{}:
      True{}
    case _:
      False{}

def ad_live(s: AdSt) -> Bool:
  match s:
    case AdProv{}:
      True{}
    case AdAct{}:
      True{}
    case _:
      False{}

def mb_none(m: MbSt) -> Bool:
  match m:
    case MbNone{}:
      True{}
    case _:
      False{}

def mb_recv(m: MbSt) -> Bool:
  match m:
    case MbRecv{}:
      True{}
    case _:
      False{}

def mb_ingest(m: MbSt) -> Bool:
  match m:
    case MbIngest{}:
      True{}
    case _:
      False{}

def ev_zero(e: EvSt) -> Bool:
  match e:
    case EvZero{}:
      True{}
    case _:
      False{}

def ev_one(e: EvSt) -> Bool:
  match e:
    case EvOne{}:
      True{}
    case _:
      False{}

def ev_two(e: EvSt) -> Bool:
  match e:
    case EvTwo{}:
      True{}
    case _:
      False{}

def not2(a: Bool) -> Bool:
  Bool.not(a)

def and2(a: Bool, b: Bool) -> Bool:
  Bool.and(a, b)

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def when(+c: Bool, +yes: World, +no: World) -> World:
  match c:
    case False{}:
      no
    case True{}:
      yes

def fresh_world() -> World:
  World{AdNone{}, AdNone{}, MbNone{}, EvZero{}}

def single_live(+w: World) -> Bool:
  not2(Bool.and(ad_live(a_of(w)), ad_live(b_of(w))))

def guard_provision_a(+w: World) -> Bool:
  and2(ad_none(a_of(w)), not2(ad_live(b_of(w))))

def guard_provision_b(+w: World) -> Bool:
  and2(ad_none(b_of(w)), not2(ad_live(a_of(w))))

def provision_a(+w: World) -> World:
  when(guard_provision_a(w), with_a(w, AdProv{}), w)

def provision_b(+w: World) -> World:
  when(guard_provision_b(w), with_b(w, AdProv{}), w)

def guard_activate_a(+w: World) -> Bool:
  ad_prov(a_of(w))

def guard_activate_b(+w: World) -> Bool:
  ad_prov(b_of(w))

def activate_a(+w: World) -> World:
  when(guard_activate_a(w), with_a(w, AdAct{}), w)

def activate_b(+w: World) -> World:
  when(guard_activate_b(w), with_b(w, AdAct{}), w)

def rotate_ab(+w: World) -> World:
  when(and2(ad_live(a_of(w)), ad_none(b_of(w))),
    with_b(with_a(w, AdDis{}), AdProv{}),
    w)

def rotate_ba(+w: World) -> World:
  when(and2(ad_live(b_of(w)), ad_none(a_of(w))),
    with_a(with_b(w, AdDis{}), AdProv{}),
    w)

def mail_a(+w: World) -> World:
  when(and2(mb_none(mb_of(w)), ad_prov(a_of(w))), with_mb(w, MbRecv{}),
    when(and2(mb_none(mb_of(w)), ad_act(a_of(w))),
      with_ev(with_mb(w, MbIngest{}), EvOne{}), w))

def mail_b(+w: World) -> World:
  when(and2(mb_none(mb_of(w)), ad_prov(b_of(w))), with_mb(w, MbRecv{}),
    when(and2(mb_none(mb_of(w)), ad_act(b_of(w))),
      with_ev(with_mb(w, MbIngest{}), EvOne{}), w))

def retry_a(+w: World) -> World:
  when(and2(mb_recv(mb_of(w)), ad_act(a_of(w))),
    with_mb(with_ev(w, EvOne{}), MbIngest{}),
    w)

def retry_b(+w: World) -> World:
  w

def step(+w: World, e: GoEvent) -> World:
  match e:
    case ProvisionA{}:
      provision_a(w)
    case ProvisionB{}:
      provision_b(w)
    case ActivateA{}:
      activate_a(w)
    case ActivateB{}:
      activate_b(w)
    case RotateAB{}:
      rotate_ab(w)
    case RotateBA{}:
      rotate_ba(w)
    case MailA{}:
      mail_a(w)
    case MailB{}:
      mail_b(w)
    case RetryA{}:
      retry_a(w)
    case RetryB{}:
      retry_b(w)

def applies(+w: World, e: GoEvent) -> Bool:
  match e:
    case ProvisionA{}:
      guard_provision_a(w)
    case ProvisionB{}:
      guard_provision_b(w)
    case ActivateA{}:
      guard_activate_a(w)
    case ActivateB{}:
      guard_activate_b(w)
    case RotateAB{}:
      and2(ad_live(a_of(w)), ad_none(b_of(w)))
    case RotateBA{}:
      and2(ad_live(b_of(w)), ad_none(a_of(w)))
    case MailA{}:
      mb_none(mb_of(w))
    case MailB{}:
      mb_none(mb_of(w))
    case RetryA{}:
      not2(mb_none(mb_of(w)))
    case RetryB{}:
      not2(mb_none(mb_of(w)))

def run(es: List<&2, GoEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def law_single_live(+w: World, +e: GoEvent) -> Bool:
  implies(single_live(w), single_live(step(w, e)))

def law_disabled_absorbing_a(+w: World, +e: GoEvent) -> Bool:
  implies(ad_dis(a_of(w)), ad_dis(a_of(step(w, e))))

def law_disabled_absorbing_b(+w: World, +e: GoEvent) -> Bool:
  implies(ad_dis(b_of(w)), ad_dis(b_of(step(w, e))))

def law_active_from_provisioned_a(+w: World, +e: GoEvent) -> Bool:
  implies(Bool.and(ad_act(a_of(step(w, e))), not2(ad_act(a_of(w)))), ad_prov(a_of(w)))

def law_active_from_provisioned_b(+w: World, +e: GoEvent) -> Bool:
  implies(Bool.and(ad_act(b_of(step(w, e))), not2(ad_act(b_of(w)))), ad_prov(b_of(w)))

def law_retry_never_adds_event_a(+w: World, +e: GoEvent) -> Bool:
  implies(not2(ev_two(ev_of(w))), not2(ev_two(ev_of(step(w, e)))))

def inv(+w: World) -> Bool:
  Bool.and(single_live(w), Bool.and(not2(ev_two(ev_of(w))),
    Bool.and(implies(mb_ingest(mb_of(w)), ev_one(ev_of(w))), implies(mb_recv(mb_of(w)), ev_one(ev_of(w))))))

def accepted_mail_ingested(+w: World) -> Bool:
  implies(mb_recv(mb_of(w)), ev_one(ev_of(w)))

def law_retry_ingests(+w: World) -> Bool:
  implies(Bool.and(mb_recv(mb_of(w)), ad_act(a_of(w))), ev_one(ev_of(step(w, RetryA{}))))

def law_retry_keeps_single(+w: World) -> Bool:
  implies(Bool.and(mb_ingest(mb_of(w)), ev_one(ev_of(w))), ev_one(ev_of(step(w, RetryA{}))))

def event_sound(+w: World, +e: GoEvent) -> Bool:
  Bool.and(law_single_live(w, e),
    Bool.and(law_disabled_absorbing_a(w, e),
      Bool.and(law_disabled_absorbing_b(w, e),
        Bool.and(law_active_from_provisioned_a(w, e),
          Bool.and(law_active_from_provisioned_b(w, e),
            Bool.and(law_retry_never_adds_event_a(w, e),
              Bool.and(law_retry_ingests(w), law_retry_keeps_single(w))))))))

def all_events_sound(+w: World) -> Bool:
  Bool.and(event_sound(w, ProvisionA{}),
  Bool.and(event_sound(w, ProvisionB{}),
    Bool.and(event_sound(w, ActivateA{}),
      Bool.and(event_sound(w, ActivateB{}),
        Bool.and(event_sound(w, RotateAB{}),
          Bool.and(event_sound(w, RotateBA{}),
            Bool.and(event_sound(w, MailA{}),
              Bool.and(event_sound(w, MailB{}),
                Bool.and(event_sound(w, RetryA{}),
                  event_sound(w, RetryB{}))))))))))
