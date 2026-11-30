import Base
import ./MODEL.bend as M

def show_card(c: M.Card) -> String:
  match c:
    case M.QueuedActive{}:
      "QUEUED:ACTIVE"
    case M.QueuedExpired{}:
      "QUEUED:EXPIRED"
    case M.PendingActive{}:
      "PENDING:ACTIVE"
    case M.Sending{}:
      "PENDING:ACTIVE"
    case M.PendingClosed{}:
      "PENDING:CLOSED"
    case M.SentActive{}:
      "SENT:ACTIVE"
    case M.SentClosed{}:
      "SENT:CLOSED"
    case M.ExpiredOpen{}:
      "EXPIRED:ACTIVE"
    case M.ExpiredRevivable{}:
      "EXPIRED:EXPIRED"
    case M.ExpiredUnsent{}:
      "EXPIRED:EXPIRED"
    case M.ExpiredClosed{}:
      "EXPIRED:CLOSED"
    case M.Gone{}:
      "GONE:ANY"

def show_cards(s: List<&2, M.Card>) -> String:
  match s:
    case Nil{}:
      ""
    case h <> t:
      match t:
        case Nil{}:
          show_card(h)
        case th <> tt:
          show_card(h) ++ "," ++ show_cards(th <> tt)

def show_touch(k: M.Touch) -> String:
  match k:
    case M.TDeliver{}:
      "D"
    case M.TFail{}:
      "F"
    case M.TClose{}:
      "C"
    case M.TExpire{}:
      "X"
    case M.TExpireCopy{}:
      "Y"
    case M.TClaim{}:
      "K"

def show_event(e: M.CardEvent) -> String:
  match e:
    case M.Admit{}:
      "A"
    case M.Act{k, i}:
      show_touch(k) ++ Nat.show(i)
    case M.Sweep{}:
      "S"
    case M.Renew{i}:
      "R" ++ Nat.show(i)
    case M.Continue{i}:
      "B" ++ Nat.show(i)

def show_events(es: List<&2, M.CardEvent>) -> String:
  match es:
    case Nil{}:
      ""
    case h <> t:
      match t:
        case Nil{}:
          show_event(h)
        case th <> tt:
          show_event(h) ++ "," ++ show_events(th <> tt)

def act(k: M.Touch, i: Nat) -> M.CardEvent:
  M.Act{k, i}

def pick(r: Nat, i: Nat) -> M.CardEvent:
  match r:
    case 0n:
      M.Admit{}
    case 1n:
      M.Admit{}
    case 2n:
      M.Admit{}
    case 3n:
      M.Admit{}
    case 4n:
      act(M.TDeliver{}, i)
    case 5n:
      act(M.TDeliver{}, i)
    case 6n:
      act(M.TDeliver{}, i)
    case 7n:
      act(M.TFail{}, i)
    case 8n:
      act(M.TClose{}, i)
    case 9n:
      act(M.TClose{}, i)
    case 10n:
      act(M.TExpire{}, i)
    case 11n:
      act(M.TExpireCopy{}, i)
    case 12n:
      M.Sweep{}
    case 13n:
      M.Renew{i}
    case 14n:
      M.Renew{i}
    case 15n:
      M.Continue{i}
    case 16n:
      act(M.TClaim{}, i)
    case 17n:
      act(M.TClaim{}, i)
    case _:
      act(M.TDeliver{}, i)

def next_seed(+seed: Nat) -> Nat:
  Nat.mod(Nat.add(Nat.mul(seed, 37n), 11n), 251n)

def generate(n: Nat, +seed: Nat) -> List<&2, M.CardEvent>:
  match n:
    case 0n:
      Nil{}
    case 1n+p:
      pick(Nat.mod(seed, 18n), Nat.mod(Nat.div(seed, 18n), 3n)) <> generate(p, next_seed(seed))

def sequence(+seed: Nat) -> List<&2, M.CardEvent>:
  M.Admit{} <> M.Admit{} <> generate(7n, seed)

def line(+es: List<&2, M.CardEvent>) -> String:
  show_events(es) ++ "|" ++ show_cards(M.run(es, Nil{})) ++ "\n"

def lines(n: Nat, +seed: Nat) -> String:
  match n:
    case 0n:
      ""
    case 1n+p:
      line(sequence(seed)) ++ lines(p, next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(next_seed(seed))))))))

def renew_beside_live() -> List<&2, M.CardEvent>:
  [M.Admit{}, act(M.TDeliver{}, 0n), act(M.TExpireCopy{}, 0n), M.Admit{}, act(M.TDeliver{}, 1n), M.Renew{0n}]

def renew_after_request_expiry() -> List<&2, M.CardEvent>:
  [M.Admit{}, act(M.TDeliver{}, 0n), act(M.TExpire{}, 0n), M.Admit{}, M.Renew{0n}]

def continue_beside_released() -> List<&2, M.CardEvent>:
  [M.Admit{}, act(M.TDeliver{}, 0n), M.Admit{}, M.Continue{0n}]

def fifo_release() -> List<&2, M.CardEvent>:
  [M.Admit{}, M.Admit{}, M.Admit{}, act(M.TClose{}, 0n), act(M.TDeliver{}, 1n), act(M.TFail{}, 1n), act(M.TClose{}, 1n)]

def late_bind_yields_to_revived() -> List<&2, M.CardEvent>:
  [M.Admit{}, act(M.TDeliver{}, 0n), act(M.TExpireCopy{}, 0n), M.Admit{}, act(M.TClaim{}, 1n), M.Renew{0n}, act(M.TDeliver{}, 1n)]

def late_bind_yields_to_continued() -> List<&2, M.CardEvent>:
  [M.Admit{}, act(M.TDeliver{}, 0n), act(M.TExpireCopy{}, 0n), M.Admit{}, act(M.TClaim{}, 1n), M.Renew{0n}, M.Continue{0n}, act(M.TDeliver{}, 1n)]

def late_send_fails_beside_revived() -> List<&2, M.CardEvent>:
  [M.Admit{}, act(M.TDeliver{}, 0n), act(M.TExpireCopy{}, 0n), M.Admit{}, act(M.TClaim{}, 1n), M.Renew{0n}, act(M.TFail{}, 1n)]

def claimed_send_binds_alone() -> List<&2, M.CardEvent>:
  [M.Admit{}, M.Admit{}, act(M.TClaim{}, 0n), act(M.TDeliver{}, 0n), act(M.TClose{}, 0n)]

def table() -> String:
  line(renew_beside_live()) ++ line(renew_after_request_expiry()) ++ line(continue_beside_released()) ++ line(fifo_release()) ++ line(late_bind_yields_to_revived()) ++ line(late_bind_yields_to_continued()) ++ line(late_send_fails_beside_revived()) ++ line(claimed_send_binds_alone()) ++ lines(60n, 5n)

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())
