import Base

type St is Data:
  NR{}
  CF{}
  VD{}

type Link is Data:
  Unlinked{}
  ToNext{}
  ToPrev{}

type Sal is Data:
  NoSalary{}
  SalaryConfirmed{}
  SalaryVoided{}

type Tx is Data:
  Tx{st: St, ln: Link, sl: Sal}

type World is Data:
  World{a: Tx, b: Tx, c: Tx}

type Slot is Data:
  SlotA{}
  SlotB{}
  SlotC{}

type Dir is Data:
  Next{}
  Prev{}

type GoEvent is Data:
  Confirm{x: Slot}
  ReviewVoid{x: Slot}
  WebVoid{x: Slot}
  Reopen{x: Slot}
  Merge{x: Slot, d: Dir}
  Unmerge{x: Slot}
  MarkSalary{x: Slot}
  RepointSalary{x: Slot, d: Dir}

type DbEvent is Data:
  RawSet{x: Slot, to: St}
  RawMerge{x: Slot, d: Dir}
  RawReverse{x: Slot}
  RawUnmerge{x: Slot}
  RawSalary{x: Slot}

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def is_nr(s: St) -> Bool:
  match s:
    case NR{}:
      True{}
    case CF{}:
      False{}
    case VD{}:
      False{}

def is_cf(s: St) -> Bool:
  match s:
    case NR{}:
      False{}
    case CF{}:
      True{}
    case VD{}:
      False{}

def is_vd(s: St) -> Bool:
  match s:
    case NR{}:
      False{}
    case CF{}:
      False{}
    case VD{}:
      True{}

def st_eq(a: St, b: St) -> Bool:
  match a:
    case NR{}:
      is_nr(b)
    case CF{}:
      is_cf(b)
    case VD{}:
      is_vd(b)

def is_linked(l: Link) -> Bool:
  match l:
    case Unlinked{}:
      False{}
    case ToNext{}:
      True{}
    case ToPrev{}:
      True{}

def is_next(l: Link) -> Bool:
  match l:
    case Unlinked{}:
      False{}
    case ToNext{}:
      True{}
    case ToPrev{}:
      False{}

def is_prev(l: Link) -> Bool:
  match l:
    case Unlinked{}:
      False{}
    case ToNext{}:
      False{}
    case ToPrev{}:
      True{}

def no_salary(s: Sal) -> Bool:
  match s:
    case NoSalary{}:
      True{}
    case SalaryConfirmed{}:
      False{}
    case SalaryVoided{}:
      False{}

def salary_confirmed(s: Sal) -> Bool:
  match s:
    case NoSalary{}:
      False{}
    case SalaryConfirmed{}:
      True{}
    case SalaryVoided{}:
      False{}

def salary_voided(s: Sal) -> Bool:
  match s:
    case NoSalary{}:
      False{}
    case SalaryConfirmed{}:
      False{}
    case SalaryVoided{}:
      True{}

def link_of(d: Dir) -> Link:
  match d:
    case Next{}:
      ToNext{}
    case Prev{}:
      ToPrev{}

def dest(x: Slot, d: Dir) -> Slot:
  match x d:
    case SlotA{} Next{}:
      SlotB{}
    case SlotA{} Prev{}:
      SlotC{}
    case SlotB{} Next{}:
      SlotC{}
    case SlotB{} Prev{}:
      SlotA{}
    case SlotC{} Next{}:
      SlotA{}
    case SlotC{} Prev{}:
      SlotB{}

def slot_eq(a: Slot, b: Slot) -> Bool:
  match a b:
    case SlotA{} SlotA{}:
      True{}
    case SlotB{} SlotB{}:
      True{}
    case SlotC{} SlotC{}:
      True{}
    case _ _:
      False{}

def tx_st(t: Tx) -> St:
  match t:
    case Tx{st, ln, sl}:
      st

def tx_ln(t: Tx) -> Link:
  match t:
    case Tx{st, ln, sl}:
      ln

def tx_sl(t: Tx) -> Sal:
  match t:
    case Tx{st, ln, sl}:
      sl

def get(w: World, x: Slot) -> Tx:
  match w:
    case World{a, b, c}:
      match x:
        case SlotA{}:
          a
        case SlotB{}:
          b
        case SlotC{}:
          c

def put(w: World, x: Slot, t: Tx) -> World:
  match w:
    case World{a, b, c}:
      match x:
        case SlotA{}:
          World{t, b, c}
        case SlotB{}:
          World{a, t, c}
        case SlotC{}:
          World{a, b, t}

def targeted(+w: World, x: Slot) -> Bool:
  match x:
    case SlotA{}:
      Bool.or(is_prev(tx_ln(get(w, SlotB{}))), is_next(tx_ln(get(w, SlotC{}))))
    case SlotB{}:
      Bool.or(is_prev(tx_ln(get(w, SlotC{}))), is_next(tx_ln(get(w, SlotA{}))))
    case SlotC{}:
      Bool.or(is_prev(tx_ln(get(w, SlotA{}))), is_next(tx_ln(get(w, SlotB{}))))

def linked_at(+w: World, x: Slot) -> Bool:
  is_linked(tx_ln(get(w, x)))

def status_at(+w: World, x: Slot) -> St:
  tx_st(get(w, x))

def salary_confirmed_at(+w: World, x: Slot) -> Bool:
  salary_confirmed(tx_sl(get(w, x)))

def protected_at(+w: World, +x: Slot) -> Bool:
  Bool.and(targeted(w, x), Bool.not(linked_at(w, x)))

def legal_pair(from: St, to: St) -> Bool:
  match from to:
    case NR{} CF{}:
      True{}
    case NR{} VD{}:
      True{}
    case CF{} VD{}:
      True{}
    case CF{} NR{}:
      True{}
    case VD{} NR{}:
      True{}
    case _ _:
      False{}

def target_void_ok(+to: St, tgt: Bool, src: Bool) -> Bool:
  Bool.not(Bool.and(is_vd(to), Bool.and(tgt, Bool.not(src))))

def revive_ok(+from: St, rev: Bool, src: Bool) -> Bool:
  implies(is_vd(from), Bool.and(rev, Bool.not(src)))

def salary_reopen_ok(+from: St, +to: St, sal: Bool) -> Bool:
  Bool.not(and3(is_cf(from), is_nr(to), sal))

def trigger_allows(+from: St, +to: St, tgt: Bool, +src: Bool, rev: Bool, sal: Bool) -> Bool:
  Bool.or(st_eq(from, to), and3(legal_pair(from, to), target_void_ok(to, tgt, src), Bool.and(revive_ok(from, rev, src), salary_reopen_ok(from, to, sal))))

def sync_salary(st: St, sl: Sal) -> Sal:
  match st:
    case NR{}:
      sl
    case CF{}:
      match sl:
        case NoSalary{}:
          NoSalary{}
        case SalaryConfirmed{}:
          SalaryConfirmed{}
        case SalaryVoided{}:
          SalaryConfirmed{}
    case VD{}:
      match sl:
        case NoSalary{}:
          NoSalary{}
        case SalaryConfirmed{}:
          SalaryVoided{}
        case SalaryVoided{}:
          SalaryVoided{}

def write_status_changed(changed: Bool, +t: Tx, +to: St) -> Tx:
  match changed:
    case False{}:
      t
    case True{}:
      Tx{to, tx_ln(t), sync_salary(to, tx_sl(t))}

def write_status(+t: Tx, +to: St) -> Tx:
  write_status_changed(Bool.not(st_eq(tx_st(t), to)), t, to)

def relink(+t: Tx, l: Link) -> Tx:
  Tx{tx_st(t), l, tx_sl(t)}

def resalary(+t: Tx, s: Sal) -> Tx:
  Tx{tx_st(t), tx_ln(t), s}

def when(c: Bool, +yes: World, +no: World) -> World:
  match c:
    case False{}:
      no
    case True{}:
      yes

def go_confirm(+w: World, +x: Slot) -> World:
  when(is_nr(status_at(w, x)), put(w, x, write_status(get(w, x), CF{})), w)

def go_review_void(+w: World, +x: Slot) -> World:
  when(Bool.and(is_nr(status_at(w, x)), Bool.not(protected_at(w, x))), put(w, x, write_status(get(w, x), VD{})), w)

def go_web_void(+w: World, +x: Slot) -> World:
  when(Bool.and(is_cf(status_at(w, x)), Bool.not(protected_at(w, x))), put(w, x, write_status(get(w, x), VD{})), w)

def reopenable(+w: World, +x: Slot) -> Bool:
  Bool.and(is_cf(status_at(w, x)), Bool.and(Bool.not(targeted(w, x)), Bool.and(Bool.not(linked_at(w, x)), no_salary(tx_sl(get(w, x))))))

def go_reopen(+w: World, +x: Slot) -> World:
  when(reopenable(w, x), put(w, x, write_status(get(w, x), NR{})), w)

def mergeable(+w: World, +x: Slot, +d: Dir) -> Bool:
  Bool.and(is_nr(status_at(w, x)), Bool.and(Bool.not(linked_at(w, x)), Bool.or(is_cf(status_at(w, dest(x, d))), is_nr(status_at(w, dest(x, d))))))

def go_merge(+w: World, +x: Slot, +d: Dir) -> World:
  when(mergeable(w, x, d), put(w, x, write_status(relink(get(w, x), link_of(d)), VD{})), w)

def go_unmerge(+w: World, +x: Slot) -> World:
  when(Bool.and(linked_at(w, x), is_vd(status_at(w, x))), put(w, x, write_status(relink(get(w, x), Unlinked{}), NR{})), w)

def go_mark_salary(+w: World, +x: Slot) -> World:
  when(Bool.and(is_cf(status_at(w, x)), no_salary(tx_sl(get(w, x)))), put(w, x, resalary(get(w, x), SalaryConfirmed{})), w)

def repointable(+w: World, +x: Slot, +d: Dir) -> Bool:
  Bool.and(salary_voided(tx_sl(get(w, x))), Bool.and(is_cf(status_at(w, dest(x, d))), no_salary(tx_sl(get(w, dest(x, d))))))

def go_repoint(+w: World, +x: Slot, +d: Dir) -> World:
  when(repointable(w, x, d), put(put(w, x, resalary(get(w, x), NoSalary{})), dest(x, d), resalary(get(w, dest(x, d)), SalaryConfirmed{})), w)

def step(+w: World, e: GoEvent) -> World:
  match e:
    case Confirm{x}:
      go_confirm(w, x)
    case ReviewVoid{x}:
      go_review_void(w, x)
    case WebVoid{x}:
      go_web_void(w, x)
    case Reopen{x}:
      go_reopen(w, x)
    case Merge{x, d}:
      go_merge(w, x, d)
    case Unmerge{x}:
      go_unmerge(w, x)
    case MarkSalary{x}:
      go_mark_salary(w, x)
    case RepointSalary{x, d}:
      go_repoint(w, x, d)

def run(es: List<&2, GoEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def salary_agrees_with(sl: Sal, st: St) -> Bool:
  match sl:
    case NoSalary{}:
      True{}
    case SalaryConfirmed{}:
      is_cf(st)
    case SalaryVoided{}:
      is_vd(st)

def salary_agrees(+t: Tx) -> Bool:
  salary_agrees_with(tx_sl(t), tx_st(t))

def salary_all(+w: World) -> Bool:
  and3(salary_agrees(get(w, SlotA{})), salary_agrees(get(w, SlotB{})), salary_agrees(get(w, SlotC{})))

def source_voided(+w: World, +x: Slot) -> Bool:
  implies(linked_at(w, x), is_vd(status_at(w, x)))

def forwarded(+w: World, +x: Slot) -> Bool:
  implies(Bool.and(targeted(w, x), is_vd(status_at(w, x))), linked_at(w, x))

def follow_slot(x: Slot, l: Link) -> Slot:
  match l:
    case Unlinked{}:
      x
    case ToNext{}:
      dest(x, Next{})
    case ToPrev{}:
      dest(x, Prev{})

def merge_target_of(+w: World, +x: Slot) -> Slot:
  follow_slot(x, tx_ln(get(w, x)))

def follows_to(+w: World, +y: Slot, +x: Slot) -> Bool:
  Bool.and(linked_at(w, y), slot_eq(merge_target_of(w, y), x))

def reaches(+w: World, +y: Slot, +x: Slot) -> Bool:
  Bool.or(slot_eq(y, x), Bool.or(follows_to(w, y, x), Bool.and(linked_at(w, y), follows_to(w, merge_target_of(w, y), x))))

def merge_target_ok(+w: World, +x: Slot, +t: Slot) -> Bool:
  and3(no_salary(tx_sl(get(w, x))), Bool.not(is_vd(status_at(w, t))), Bool.not(reaches(w, t, x)))

def merge_insert_allowed(+w: World, +x: Slot, +d: Dir) -> Bool:
  Bool.and(Bool.not(linked_at(w, x)), merge_target_ok(w, x, dest(x, d)))

def live0(+w: World, +x: Slot) -> Bool:
  Bool.not(is_vd(status_at(w, x)))

def live1(+w: World, +x: Slot) -> Bool:
  Bool.or(live0(w, x), Bool.and(linked_at(w, x), live0(w, merge_target_of(w, x))))

def live2(+w: World, +x: Slot) -> Bool:
  Bool.or(live0(w, x), Bool.and(linked_at(w, x), live1(w, merge_target_of(w, x))))

def live3(+w: World, +x: Slot) -> Bool:
  Bool.or(live0(w, x), Bool.and(linked_at(w, x), live2(w, merge_target_of(w, x))))

def chain_live(+w: World, +x: Slot) -> Bool:
  implies(targeted(w, x), live3(w, x))

def chains_live_all(+w: World) -> Bool:
  and3(chain_live(w, SlotA{}), chain_live(w, SlotB{}), chain_live(w, SlotC{}))

def target_not_voided(+w: World, +x: Slot) -> Bool:
  implies(targeted(w, x), Bool.not(is_vd(status_at(w, x))))

def targets_never_voided(+w: World) -> Bool:
  and3(target_not_voided(w, SlotA{}), target_not_voided(w, SlotB{}), target_not_voided(w, SlotC{}))

def two_cycle(+w: World) -> Bool:
  Bool.or(Bool.and(is_next(tx_ln(get(w, SlotA{}))), is_prev(tx_ln(get(w, SlotB{})))), Bool.or(Bool.and(is_next(tx_ln(get(w, SlotB{}))), is_prev(tx_ln(get(w, SlotC{})))), Bool.and(is_next(tx_ln(get(w, SlotC{}))), is_prev(tx_ln(get(w, SlotA{}))))))

def three_cycle(+w: World) -> Bool:
  Bool.or(and3(is_next(tx_ln(get(w, SlotA{}))), is_next(tx_ln(get(w, SlotB{}))), is_next(tx_ln(get(w, SlotC{})))), and3(is_prev(tx_ln(get(w, SlotA{}))), is_prev(tx_ln(get(w, SlotB{}))), is_prev(tx_ln(get(w, SlotC{})))))

def acyclic(+w: World) -> Bool:
  Bool.not(Bool.or(two_cycle(w), three_cycle(w)))

def source_has_no_salary(+w: World, +x: Slot) -> Bool:
  implies(linked_at(w, x), no_salary(tx_sl(get(w, x))))

def slot_core(+w: World, +x: Slot) -> Bool:
  and3(source_voided(w, x), forwarded(w, x), source_has_no_salary(w, x))

def structure_ok(+w: World) -> Bool:
  Bool.and(acyclic(w), and3(slot_core(w, SlotA{}), slot_core(w, SlotB{}), slot_core(w, SlotC{})))

def inv(+w: World) -> Bool:
  and3(chains_live_all(w), salary_all(w), structure_ok(w))

def is_unmerge_of(e: GoEvent, x: Slot) -> Bool:
  match e:
    case Unmerge{y}:
      slot_eq(y, x)
    case _:
      False{}

def revived(+before: World, +after: World, +x: Slot) -> Bool:
  Bool.and(is_vd(status_at(before, x)), Bool.not(is_vd(status_at(after, x))))

def no_revive_at(+w: World, +e: GoEvent, +x: Slot) -> Bool:
  implies(revived(w, step(w, e), x), is_unmerge_of(e, x))

def no_revive(+w: World, +e: GoEvent) -> Bool:
  and3(no_revive_at(w, e, SlotA{}), no_revive_at(w, e, SlotB{}), no_revive_at(w, e, SlotC{}))

def legal_at(+w: World, +after: World, +x: Slot) -> Bool:
  trigger_allows(status_at(w, x), status_at(after, x), targeted(after, x), linked_at(after, x), Bool.and(linked_at(w, x), Bool.not(linked_at(after, x))), salary_confirmed_at(w, x))

def merge_guard_at(+w: World, +after: World, +x: Slot) -> Bool:
  implies(Bool.and(Bool.not(linked_at(w, x)), linked_at(after, x)), merge_target_ok(w, x, merge_target_of(after, x)))

def salary_guard_at(+w: World, +after: World, +x: Slot) -> Bool:
  Bool.and(implies(salary_confirmed_at(after, x), is_cf(status_at(after, x))), implies(Bool.and(no_salary(tx_sl(get(w, x))), Bool.not(no_salary(tx_sl(get(after, x))))), Bool.not(linked_at(after, x))))

def reversal_guard_at(+w: World, +after: World, +x: Slot) -> Bool:
  implies(Bool.and(linked_at(w, x), Bool.not(linked_at(after, x))), Bool.not(is_vd(status_at(after, x))))

def db_accepts_at(+w: World, +after: World, +x: Slot) -> Bool:
  and3(legal_at(w, after, x), and3(merge_guard_at(w, after, x), salary_guard_at(w, after, x), source_voided(after, x)), reversal_guard_at(w, after, x))

def go_legal(+w: World, +e: GoEvent) -> Bool:
  and3(db_accepts_at(w, step(w, e), SlotA{}), db_accepts_at(w, step(w, e), SlotB{}), db_accepts_at(w, step(w, e), SlotC{}))

def event_ok(+w: World, +e: GoEvent) -> Bool:
  implies(inv(w), and3(inv(step(w, e)), no_revive(w, e), go_legal(w, e)))

def slot_events_ok(+w: World, +x: Slot) -> Bool:
  Bool.and(event_ok(w, Confirm{x}), Bool.and(event_ok(w, ReviewVoid{x}), Bool.and(event_ok(w, WebVoid{x}), Bool.and(event_ok(w, Reopen{x}), Bool.and(event_ok(w, Merge{x, Next{}}), Bool.and(event_ok(w, Merge{x, Prev{}}), Bool.and(event_ok(w, Unmerge{x}), Bool.and(event_ok(w, MarkSalary{x}), Bool.and(event_ok(w, RepointSalary{x, Next{}}), event_ok(w, RepointSalary{x, Prev{}}))))))))))

def all_events_ok(+w: World) -> Bool:
  and3(slot_events_ok(w, SlotA{}), slot_events_ok(w, SlotB{}), slot_events_ok(w, SlotC{}))

def fresh_tx() -> Tx:
  Tx{NR{}, Unlinked{}, NoSalary{}}

def fresh_world() -> World:
  World{fresh_tx(), fresh_tx(), fresh_tx()}

def db_set(+w: World, +x: Slot, +to: St) -> World:
  when(trigger_allows(status_at(w, x), to, targeted(w, x), linked_at(w, x), False{}, salary_confirmed_at(w, x)), put(w, x, write_status(get(w, x), to)), w)

def db_merge(+w: World, +x: Slot, +d: Dir) -> World:
  when(Bool.and(merge_insert_allowed(w, x, d), trigger_allows(status_at(w, x), VD{}, targeted(w, x), True{}, False{}, salary_confirmed_at(w, x))), put(w, x, write_status(relink(get(w, x), link_of(d)), VD{})), w)

def db_reverse(+w: World, +x: Slot) -> World:
  when(Bool.and(linked_at(w, x), Bool.not(is_vd(status_at(w, x)))), put(w, x, relink(get(w, x), Unlinked{})), w)

def db_unmerge(+w: World, +x: Slot) -> World:
  when(Bool.and(linked_at(w, x), trigger_allows(status_at(w, x), NR{}, targeted(w, x), False{}, True{}, salary_confirmed_at(w, x))), put(w, x, write_status(relink(get(w, x), Unlinked{}), NR{})), w)

def db_salary(+w: World, +x: Slot) -> World:
  when(and3(no_salary(tx_sl(get(w, x))), is_cf(status_at(w, x)), Bool.not(linked_at(w, x))), put(w, x, resalary(get(w, x), SalaryConfirmed{})), w)

def db_step(+w: World, e: DbEvent) -> World:
  match e:
    case RawSet{x, to}:
      db_set(w, x, to)
    case RawMerge{x, d}:
      db_merge(w, x, d)
    case RawReverse{x}:
      db_reverse(w, x)
    case RawUnmerge{x}:
      db_unmerge(w, x)
    case RawSalary{x}:
      db_salary(w, x)

def db_run(es: List<&2, DbEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      db_run(rest, db_step(w, e))

def db_event_ok(+w: World, +e: DbEvent) -> Bool:
  implies(inv(w), inv(db_step(w, e)))

def slot_db_events_ok(+w: World, +x: Slot) -> Bool:
  Bool.and(db_event_ok(w, RawSet{x, NR{}}), Bool.and(db_event_ok(w, RawSet{x, CF{}}), Bool.and(db_event_ok(w, RawSet{x, VD{}}), Bool.and(db_event_ok(w, RawMerge{x, Next{}}), Bool.and(db_event_ok(w, RawMerge{x, Prev{}}), Bool.and(db_event_ok(w, RawReverse{x}), Bool.and(db_event_ok(w, RawUnmerge{x}), db_event_ok(w, RawSalary{x}))))))))

def all_db_events_ok(+w: World) -> Bool:
  and3(slot_db_events_ok(w, SlotA{}), slot_db_events_ok(w, SlotB{}), slot_db_events_ok(w, SlotC{}))

def all_ok(+w: World) -> Bool:
  Bool.and(all_events_ok(w), all_db_events_ok(w))
