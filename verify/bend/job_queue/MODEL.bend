import Base

type St is Data:
  Pending{}
  Running{}
  Succeeded{}
  Failed{}

type Owner is Data:
  NoOwner{}
  W1{}
  W2{}

type Worker is Data:
  Worker1{}
  Worker2{}

type Lease is Data:
  Dead{}
  Live{}

type Attempts is Data:
  A0{}
  A1{}
  A2{}
  A3{}

type Hook is Data:
  H0{}
  H1{}

type RowState is Data:
  RowOpen{}
  RowSettled{}

type World is Data:
  World{st: St, attempts: Attempts, owner: Owner, lease: Lease, hook: Hook, row: RowState}

type JobEvent is Data:
  Claim{who: Worker}
  Succeed{who: Worker}
  FailJob{who: Worker}
  DeferJob{who: Worker}
  ReleaseJob{who: Worker}
  ExpireLease{}
  RenewLease{who: Worker}

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def and4(a: Bool, b: Bool, c: Bool, d: Bool) -> Bool:
  Bool.and(a, Bool.and(b, Bool.and(c, d)))

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def owner_none(o: Owner) -> Bool:
  match o:
    case NoOwner{}:
      True{}
    case _:
      False{}

def owner_some(o: Owner) -> Bool:
  Bool.not(owner_none(o))

def owned_by(o: Owner, w: Worker) -> Bool:
  match o w:
    case W1{} Worker1{}:
      True{}
    case W2{} Worker2{}:
      True{}
    case _ _:
      False{}

def lease_dead(l: Lease) -> Bool:
  match l:
    case Dead{}:
      True{}
    case _:
      False{}

def lease_live(l: Lease) -> Bool:
  Bool.not(lease_dead(l))

def row_open(r: RowState) -> Bool:
  match r:
    case RowOpen{}:
      True{}
    case _:
      False{}

def row_settled(r: RowState) -> Bool:
  Bool.not(row_open(r))

def is_pending(s: St) -> Bool:
  match s:
    case Pending{}:
      True{}
    case _:
      False{}

def is_running(s: St) -> Bool:
  match s:
    case Running{}:
      True{}
    case _:
      False{}

def is_succeeded(s: St) -> Bool:
  match s:
    case Succeeded{}:
      True{}
    case _:
      False{}

def is_failed(s: St) -> Bool:
  match s:
    case Failed{}:
      True{}
    case _:
      False{}

def is_terminal(+s: St) -> Bool:
  Bool.or(is_succeeded(s), is_failed(s))

def is_zero(h: Hook) -> Bool:
  match h:
    case H0{}:
      True{}
    case _:
      False{}

def is_one(h: Hook) -> Bool:
  match h:
    case H1{}:
      True{}
    case _:
      False{}

def leq_two(a: Attempts) -> Bool:
  match a:
    case A0{}:
      True{}
    case A1{}:
      True{}
    case A2{}:
      True{}
    case A3{}:
      False{}

def at_or_past_max(a: Attempts) -> Bool:
  match a:
    case A0{}:
      False{}
    case A1{}:
      False{}
    case _:
      True{}

def succ(a: Attempts) -> Attempts:
  match a:
    case A0{}:
      A1{}
    case A1{}:
      A2{}
    case A2{}:
      A3{}
    case A3{}:
      A3{}

def pred(a: Attempts) -> Attempts:
  match a:
    case A0{}:
      A0{}
    case A1{}:
      A0{}
    case A2{}:
      A1{}
    case A3{}:
      A2{}

def real_owner(w: Worker) -> Owner:
  match w:
    case Worker1{}:
      W1{}
    case Worker2{}:
      W2{}

def claim_result(attempted: Attempts, w: Worker) -> World:
  match attempted:
    case A0{}:
      World{Running{}, A1{}, real_owner(w), Live{}, H0{}, RowOpen{}}
    case A1{}:
      World{Running{}, A2{}, real_owner(w), Live{}, H0{}, RowOpen{}}
    case _:
      World{Failed{}, A3{}, NoOwner{}, Dead{}, H1{}, RowSettled{}}

def fail_result(a: Attempts) -> World:
  match a:
    case A0{}:
      World{Pending{}, a, NoOwner{}, Dead{}, H0{}, RowOpen{}}
    case A1{}:
      World{Pending{}, a, NoOwner{}, Dead{}, H0{}, RowOpen{}}
    case _:
      World{Failed{}, a, NoOwner{}, Dead{}, H1{}, RowSettled{}}

def defer_result(a: Attempts) -> World:
  World{Pending{}, pred(a), NoOwner{}, Dead{}, H0{}, RowOpen{}}

def apply_claim(w: World, who: Worker) -> World:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      match st:
        case Pending{}:
          claim_result(attempts, who)
        case Running{}:
          match lease:
            case Dead{}:
              claim_result(attempts, who)
            case _:
              w
        case _:
          w

def apply_succeed(w: World, who: Worker) -> World:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      match st owner who:
        case Running{} W1{} Worker1{}:
          World{Succeeded{}, attempts, NoOwner{}, Dead{}, H0{}, RowSettled{}}
        case Running{} W2{} Worker2{}:
          World{Succeeded{}, attempts, NoOwner{}, Dead{}, H0{}, RowSettled{}}
        case _ _ _:
          w

def apply_fail(w: World, who: Worker) -> World:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      match st owner who:
        case Running{} W1{} Worker1{}:
          fail_result(attempts)
        case Running{} W2{} Worker2{}:
          fail_result(attempts)
        case _ _ _:
          w

def apply_release_kind(w: World, who: Worker) -> World:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      match st owner who:
        case Running{} W1{} Worker1{}:
          defer_result(attempts)
        case Running{} W2{} Worker2{}:
          defer_result(attempts)
        case _ _ _:
          w

def apply_expire(w: World) -> World:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      match st:
        case Running{}:
          World{Running{}, attempts, owner, Dead{}, H0{}, RowOpen{}}
        case _:
          w

def apply_renew(w: World, who: Worker) -> World:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      match st owner who:
        case Running{} W1{} Worker1{}:
          World{Running{}, attempts, owner, Live{}, H0{}, RowOpen{}}
        case Running{} W2{} Worker2{}:
          World{Running{}, attempts, owner, Live{}, H0{}, RowOpen{}}
        case _ _ _:
          w

def step(w: World, e: JobEvent) -> World:
  match e:
    case Claim{who}:
      apply_claim(w, who)
    case Succeed{who}:
      apply_succeed(w, who)
    case FailJob{who}:
      apply_fail(w, who)
    case DeferJob{who}:
      apply_release_kind(w, who)
    case ReleaseJob{who}:
      apply_release_kind(w, who)
    case ExpireLease{}:
      apply_expire(w)
    case RenewLease{who}:
      apply_renew(w, who)

def run(es: List<&2, JobEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def fresh_world() -> World:
  World{Pending{}, A0{}, NoOwner{}, Dead{}, H0{}, RowOpen{}}

def stuck_world() -> World:
  World{Running{}, A2{}, W1{}, Dead{}, H0{}, RowOpen{}}

def job_st(w: World) -> St:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      st

def job_attempts(w: World) -> Attempts:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      attempts

def job_owner(w: World) -> Owner:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      owner

def job_lease(w: World) -> Lease:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      lease

def job_hook(w: World) -> Hook:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      hook

def job_row(w: World) -> RowState:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      row

def active_owner(+w: World, who: Worker) -> Bool:
  Bool.and(is_running(job_st(w)), owned_by(job_owner(w), who))

def st_eq(a: St, b: St) -> Bool:
  match a b:
    case Pending{} Pending{}:
      True{}
    case Running{} Running{}:
      True{}
    case Succeeded{} Succeeded{}:
      True{}
    case Failed{} Failed{}:
      True{}
    case _ _:
      False{}

def owner_eq(a: Owner, b: Owner) -> Bool:
  match a b:
    case NoOwner{} NoOwner{}:
      True{}
    case W1{} W1{}:
      True{}
    case W2{} W2{}:
      True{}
    case _ _:
      False{}

def lease_eq(a: Lease, b: Lease) -> Bool:
  match a b:
    case Dead{} Dead{}:
      True{}
    case Live{} Live{}:
      True{}
    case _ _:
      False{}

def attempts_eq(a: Attempts, b: Attempts) -> Bool:
  match a b:
    case A0{} A0{}:
      True{}
    case A1{} A1{}:
      True{}
    case A2{} A2{}:
      True{}
    case A3{} A3{}:
      True{}
    case _ _:
      False{}

def hook_eq(a: Hook, b: Hook) -> Bool:
  match a b:
    case H0{} H0{}:
      True{}
    case H1{} H1{}:
      True{}
    case _ _:
      False{}

def row_eq(a: RowState, b: RowState) -> Bool:
  match a b:
    case RowOpen{} RowOpen{}:
      True{}
    case RowSettled{} RowSettled{}:
      True{}
    case _ _:
      False{}

def world_eq(+a: World, +b: World) -> Bool:
  match a b:
    case World{st1, attempts1, owner1, lease1, hook1, row1} World{st2, attempts2, owner2, lease2, hook2, row2}:
      and4(st_eq(st1, st2), attempts_eq(attempts1, attempts2), owner_eq(owner1, owner2), Bool.and(lease_eq(lease1, lease2), Bool.and(hook_eq(hook1, hook2), row_eq(row1, row2))))

def stale_noop(+w: World, +who: Worker) -> Bool:
  implies(Bool.not(active_owner(w, who)), and4(world_eq(step(w, Succeed{who}), w), world_eq(step(w, FailJob{who}), w), world_eq(step(w, DeferJob{who}), w), world_eq(step(w, ReleaseJob{who}), w)))

def ran_final_failure(+w: World) -> Bool:
  Bool.and(is_failed(job_st(w)), Bool.and(is_one(job_hook(w)), row_settled(job_row(w))))

def attempts_ok(w: World) -> Bool:
  match w:
    case World{st, attempts, owner, lease, hook, row}:
      match st:
        case Pending{}:
          leq_two(attempts)
        case Running{}:
          leq_two(attempts)
        case _:
          True{}

def shape_pending(+w: World) -> Bool:
  implies(is_pending(job_st(w)), and4(owner_none(job_owner(w)), lease_dead(job_lease(w)), row_open(job_row(w)), is_zero(job_hook(w))))

def shape_running(+w: World) -> Bool:
  implies(is_running(job_st(w)), and3(owner_some(job_owner(w)), row_open(job_row(w)), is_zero(job_hook(w))))

def shape_succeeded(+w: World) -> Bool:
  implies(is_succeeded(job_st(w)), and4(owner_none(job_owner(w)), lease_dead(job_lease(w)), row_settled(job_row(w)), is_zero(job_hook(w))))

def shape_failed(+w: World) -> Bool:
  implies(is_failed(job_st(w)), and4(owner_none(job_owner(w)), lease_dead(job_lease(w)), row_settled(job_row(w)), is_one(job_hook(w))))

def shape_ok(+w: World) -> Bool:
  Bool.and(shape_pending(w), Bool.and(shape_running(w), Bool.and(shape_succeeded(w), shape_failed(w))))

def inv(+w: World) -> Bool:
  Bool.and(attempts_ok(w), shape_ok(w))
