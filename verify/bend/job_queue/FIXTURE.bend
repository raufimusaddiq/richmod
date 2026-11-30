import Base
import ./MODEL.bend as M

def show_st(s: M.St) -> String:
  match s:
    case M.Pending{}:
      "PENDING"
    case M.Running{}:
      "RUNNING"
    case M.Succeeded{}:
      "SUCCEEDED"
    case M.Failed{}:
      "FAILED"

def show_attempts(a: M.Attempts) -> String:
  match a:
    case M.A0{}:
      "0"
    case M.A1{}:
      "1"
    case M.A2{}:
      "2"
    case M.A3{}:
      "3"

def show_owner(o: M.Owner) -> String:
  match o:
    case M.NoOwner{}:
      "-"
    case M.W1{}:
      "w1"
    case M.W2{}:
      "w2"

def show_lease(l: M.Lease) -> String:
  match l:
    case M.Dead{}:
      "dead"
    case M.Live{}:
      "live"

def show_hook(h: M.Hook) -> String:
  match h:
    case M.H0{}:
      "0"
    case M.H1{}:
      "1"

def show_row(r: M.RowState) -> String:
  match r:
    case M.RowOpen{}:
      "open"
    case M.RowSettled{}:
      "settled"

def show_world(+w: M.World) -> String:
  show_st(M.job_st(w)) ++ "/" ++ show_attempts(M.job_attempts(w)) ++ "/" ++ show_owner(M.job_owner(w)) ++ "/" ++ show_lease(M.job_lease(w)) ++ "/" ++ show_hook(M.job_hook(w)) ++ "/" ++ show_row(M.job_row(w))

def show_event(e: M.JobEvent) -> String:
  match e:
    case M.Claim{M.Worker1{}}:
      "C1"
    case M.Claim{M.Worker2{}}:
      "C2"
    case M.Succeed{M.Worker1{}}:
      "S1"
    case M.Succeed{M.Worker2{}}:
      "S2"
    case M.FailJob{M.Worker1{}}:
      "F1"
    case M.FailJob{M.Worker2{}}:
      "F2"
    case M.DeferJob{M.Worker1{}}:
      "D1"
    case M.DeferJob{M.Worker2{}}:
      "D2"
    case M.ReleaseJob{M.Worker1{}}:
      "R1"
    case M.ReleaseJob{M.Worker2{}}:
      "R2"
    case M.ExpireLease{}:
      "X"
    case M.RenewLease{M.Worker1{}}:
      "N1"
    case M.RenewLease{M.Worker2{}}:
      "N2"

def show_events(es: List<&2, M.JobEvent>) -> String:
  match es:
    case Nil{}:
      ""
    case h <> t:
      match t:
        case Nil{}:
          show_event(h)
        case th <> tt:
          show_event(h) ++ "," ++ show_events(th <> tt)

def pick(r: Nat) -> M.JobEvent:
  match r:
    case 0n:
      M.Claim{M.Worker1{}}
    case 1n:
      M.Claim{M.Worker2{}}
    case 2n:
      M.Succeed{M.Worker1{}}
    case 3n:
      M.Succeed{M.Worker2{}}
    case 4n:
      M.FailJob{M.Worker1{}}
    case 5n:
      M.FailJob{M.Worker2{}}
    case 6n:
      M.DeferJob{M.Worker1{}}
    case 7n:
      M.DeferJob{M.Worker2{}}
    case 8n:
      M.ReleaseJob{M.Worker1{}}
    case 9n:
      M.ReleaseJob{M.Worker2{}}
    case 10n:
      M.ExpireLease{}
    case 11n:
      M.RenewLease{M.Worker1{}}
    case _:
      M.RenewLease{M.Worker2{}}

def next_seed(seed: Nat) -> Nat:
  Nat.mod(Nat.add(Nat.mul(seed, 37n), 11n), 251n)

def generate(n: Nat, +seed: Nat) -> List<&2, M.JobEvent>:
  match n:
    case 0n:
      Nil{}
    case 1n+p:
      pick(Nat.mod(seed, 13n)) <> generate(p, next_seed(seed))

def line(+es: List<&2, M.JobEvent>) -> String:
  show_events(es) ++ "|" ++ show_world(M.run(es, M.fresh_world())) ++ "\n"

def lines(n: Nat, +seed: Nat) -> String:
  match n:
    case 0n:
      ""
    case 1n+p:
      line(generate(7n, seed)) ++ lines(p, next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(seed)))))))))

def reclaim_past_max() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.Claim{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}]

def stale_after_reclaim() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}, M.Succeed{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.DeferJob{M.Worker1{}}, M.ReleaseJob{M.Worker1{}}, M.Succeed{M.Worker2{}}]

def defer_and_reclaim() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.DeferJob{M.Worker1{}}, M.Claim{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}, M.Succeed{M.Worker2{}}]

def release_and_reclaim() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.ReleaseJob{M.Worker1{}}, M.Claim{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}]

def renew_blocks_reclaim() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.ExpireLease{}, M.RenewLease{M.Worker1{}}, M.Claim{M.Worker2{}}, M.Succeed{M.Worker1{}}]

def stale_renew_changes_nothing() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.ExpireLease{}, M.RenewLease{M.Worker2{}}, M.Claim{M.Worker2{}}]

def success_absorbing() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.Succeed{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}, M.FailJob{M.Worker2{}}]

def failure_absorbing() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.Claim{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.ExpireLease{}, M.Claim{M.Worker2{}}, M.Succeed{M.Worker2{}}]

def direct_final_failure() -> List<&2, M.JobEvent>:
  [M.Claim{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.Claim{M.Worker1{}}, M.FailJob{M.Worker1{}}, M.FailJob{M.Worker2{}}]

def table() -> String:
  line(reclaim_past_max()) ++ line(stale_after_reclaim()) ++ line(defer_and_reclaim()) ++ line(release_and_reclaim()) ++ line(renew_blocks_reclaim()) ++ line(stale_renew_changes_nothing()) ++ line(success_absorbing()) ++ line(failure_absorbing()) ++ line(direct_final_failure()) ++ lines(50n, 7n)

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())