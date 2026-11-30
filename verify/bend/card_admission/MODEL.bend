import Base

type Card is Data:
  QueuedActive{}
  QueuedExpired{}
  PendingActive{}
  Sending{}
  PendingClosed{}
  SentActive{}
  SentClosed{}
  ExpiredOpen{}
  ExpiredRevivable{}
  ExpiredUnsent{}
  ExpiredClosed{}
  Gone{}

type Cls is Data:
  CIdle{}
  CWait{}
  CPend{}
  CFly{}
  CSent{}

type Load is Data:
  LoadZero{}
  LoadOne{}
  LoadMany{}

type Sum is Data:
  Sum{pend: Load, fly: Load, sent: Load, wait: Bool}

type Op is Data:
  ODeliver{}
  OFail{}
  OClose{}
  OExpire{}
  OExpireCopy{}
  OClaim{}
  ORevive{}
  ODrop{}
  ODemote{}

type Touch is Data:
  TDeliver{}
  TFail{}
  TClose{}
  TExpire{}
  TExpireCopy{}
  TClaim{}

type CardEvent is Data:
  Admit{}
  Act{kind: Touch, at: Nat}
  Sweep{}
  Renew{at: Nat}
  Continue{at: Nat}

def implies(a: Bool, b: Bool) -> Bool:
  match a:
    case False{}:
      True{}
    case True{}:
      b

def either(a: Bool, b: Bool) -> Bool:
  match a:
    case True{}:
      True{}
    case False{}:
      b

def both(a: Bool, b: Bool) -> Bool:
  match a:
    case True{}:
      b
    case False{}:
      False{}

def negate(a: Bool) -> Bool:
  match a:
    case True{}:
      False{}
    case False{}:
      True{}

def cls(c: Card) -> Cls:
  match c:
    case QueuedActive{}:
      CWait{}
    case QueuedExpired{}:
      CWait{}
    case PendingActive{}:
      CPend{}
    case Sending{}:
      CFly{}
    case SentActive{}:
      CSent{}
    case other:
      CIdle{}

def bump(b: Bool, l: Load) -> Load:
  match b:
    case False{}:
      l
    case True{}:
      match l:
        case LoadZero{}:
          LoadOne{}
        case LoadOne{}:
          LoadMany{}
        case LoadMany{}:
          LoadMany{}

def nz(l: Load) -> Bool:
  match l:
    case LoadZero{}:
      False{}
    case LoadOne{}:
      True{}
    case LoadMany{}:
      True{}

def not_many(l: Load) -> Bool:
  match l:
    case LoadZero{}:
      True{}
    case LoadOne{}:
      True{}
    case LoadMany{}:
      False{}

def add(c: Cls, x: Sum) -> Sum:
  match c:
    case CIdle{}:
      x
    case CWait{}:
      match x:
        case Sum{p, f, s, w}:
          Sum{p, f, s, True{}}
    case CPend{}:
      match x:
        case Sum{p, f, s, w}:
          Sum{bump(True{}, p), f, s, w}
    case CFly{}:
      match x:
        case Sum{p, f, s, w}:
          Sum{p, bump(True{}, f), s, w}
    case CSent{}:
      match x:
        case Sum{p, f, s, w}:
          Sum{p, f, bump(True{}, s), w}

def empty_sum() -> Sum:
  Sum{LoadZero{}, LoadZero{}, LoadZero{}, False{}}

def sum(s: List<&2, Card>) -> Sum:
  match s:
    case Nil{}:
      empty_sum()
    case h <> t:
      add(cls(h), sum(t))

def live_any(x: Sum) -> Bool:
  match x:
    case Sum{p, f, s, w}:
      either(nz(p), either(nz(f), nz(s)))

def dem(x: Sum) -> Sum:
  match x:
    case Sum{p, f, s, w}:
      Sum{LoadZero{}, f, LoadZero{}, either(nz(p), either(nz(s), w))}

def safe(x: Sum) -> Bool:
  match x:
    case Sum{+p, +f, +s, w}:
      both(not_many(p), both(not_many(f), both(not_many(s), both(negate(both(nz(p), nz(s))), negate(both(nz(p), nz(f)))))))

def waiting_of(x: Sum) -> Bool:
  match x:
    case Sum{p, f, s, w}:
      w

def ok(+x: Sum) -> Bool:
  both(safe(x), either(live_any(x), negate(waiting_of(x))))

def apply(o: Op, c: Card, b: Bool) -> Card:
  match o:
    case ODeliver{}:
      match c:
        case PendingActive{}:
          match b:
            case True{}:
              QueuedActive{}
            case False{}:
              SentActive{}
        case Sending{}:
          match b:
            case True{}:
              QueuedActive{}
            case False{}:
              SentActive{}
        case PendingClosed{}:
          Gone{}
        case other:
          other
    case OFail{}:
      match c:
        case PendingActive{}:
          Gone{}
        case Sending{}:
          Gone{}
        case PendingClosed{}:
          Gone{}
        case other:
          other
    case OClose{}:
      match c:
        case QueuedActive{}:
          Gone{}
        case PendingActive{}:
          PendingClosed{}
        case Sending{}:
          PendingClosed{}
        case SentActive{}:
          SentClosed{}
        case ExpiredOpen{}:
          ExpiredClosed{}
        case other:
          other
    case OExpire{}:
      match c:
        case QueuedActive{}:
          QueuedExpired{}
        case PendingActive{}:
          ExpiredUnsent{}
        case Sending{}:
          ExpiredUnsent{}
        case SentActive{}:
          ExpiredRevivable{}
        case ExpiredOpen{}:
          ExpiredRevivable{}
        case other:
          other
    case OExpireCopy{}:
      match c:
        case SentActive{}:
          ExpiredOpen{}
        case other:
          other
    case OClaim{}:
      match c:
        case PendingActive{}:
          Sending{}
        case other:
          other
    case ORevive{}:
      match c:
        case ExpiredOpen{}:
          SentActive{}
        case ExpiredRevivable{}:
          SentActive{}
        case other:
          other
    case ODrop{}:
      Gone{}
    case ODemote{}:
      match c:
        case PendingActive{}:
          QueuedActive{}
        case SentActive{}:
          QueuedActive{}
        case other:
          other

def op_of(k: Touch) -> Op:
  match k:
    case TDeliver{}:
      ODeliver{}
    case TFail{}:
      OFail{}
    case TClose{}:
      OClose{}
    case TExpire{}:
      OExpire{}
    case TExpireCopy{}:
      OExpireCopy{}
    case TClaim{}:
      OClaim{}

def renewable(c: Card) -> Bool:
  match c:
    case ExpiredOpen{}:
      True{}
    case ExpiredRevivable{}:
      True{}
    case other:
      False{}

def sent_active(c: Card) -> Bool:
  match c:
    case SentActive{}:
      True{}
    case other:
      False{}

def is_live(c: Card) -> Bool:
  match c:
    case PendingActive{}:
      True{}
    case Sending{}:
      True{}
    case SentActive{}:
      True{}
    case other:
      False{}

def is_waiting(c: Card) -> Bool:
  match c:
    case QueuedActive{}:
      True{}
    case QueuedExpired{}:
      True{}
    case other:
      False{}

def request_active(c: Card) -> Bool:
  match c:
    case QueuedActive{}:
      True{}
    case PendingActive{}:
      True{}
    case Sending{}:
      True{}
    case SentActive{}:
      True{}
    case ExpiredOpen{}:
      True{}
    case other:
      False{}

def card_at(s: List<&2, Card>, i: Nat) -> Card:
  match s i:
    case Nil{} _:
      Gone{}
    case h <> t 0n:
      h
    case h <> t 1n+p:
      card_at(t, p)

def clear_at(s: List<&2, Card>, i: Nat) -> List<&2, Card>:
  match s i:
    case Nil{} _:
      Nil{}
    case h <> t 0n:
      Gone{} <> t
    case h <> t 1n+p:
      h <> clear_at(t, p)

def upd_at(o: Op, b: Bool, s: List<&2, Card>, i: Nat) -> List<&2, Card>:
  match s i:
    case Nil{} _:
      Nil{}
    case h <> t 0n:
      apply(o, h, b) <> t
    case h <> t 1n+p:
      h <> upd_at(o, b, t, p)

def demote_all(s: List<&2, Card>) -> List<&2, Card>:
  match s:
    case Nil{}:
      Nil{}
    case h <> t:
      apply(ODemote{}, h, False{}) <> demote_all(t)

def demote_except(s: List<&2, Card>, i: Nat) -> List<&2, Card>:
  match s i:
    case Nil{} _:
      Nil{}
    case h <> t 0n:
      h <> demote_all(t)
    case h <> t 1n+p:
      apply(ODemote{}, h, False{}) <> demote_except(t, p)

def promote_first(s: List<&2, Card>) -> List<&2, Card>:
  match s:
    case Nil{}:
      Nil{}
    case h <> t:
      match h:
        case QueuedActive{}:
          PendingActive{} <> t
        case QueuedExpired{}:
          PendingActive{} <> t
        case other:
          other <> promote_first(t)

def release_at(b: Bool, s: List<&2, Card>) -> List<&2, Card>:
  match b:
    case True{}:
      s
    case False{}:
      promote_first(s)

def release(+s: List<&2, Card>) -> List<&2, Card>:
  release_at(live_any(sum(s)), s)

def admitted_when(queue: Bool) -> Card:
  match queue:
    case True{}:
      QueuedActive{}
    case False{}:
      PendingActive{}

def admitted(+x: Sum) -> Card:
  admitted_when(either(live_any(x), waiting_of(x)))

def admit(+s: List<&2, Card>) -> List<&2, Card>:
  List.append(&2, Card, s, [admitted(sum(s))])

def busy(+s: List<&2, Card>, +i: Nat) -> Bool:
  live_any(sum(clear_at(s, i)))

def act(k: Touch, +s: List<&2, Card>, +i: Nat) -> List<&2, Card>:
  release(upd_at(op_of(k), busy(s, i), s, i))

def renew_with(r: Bool, +s: List<&2, Card>, +i: Nat) -> List<&2, Card>:
  match r:
    case True{}:
      demote_except(upd_at(ORevive{}, False{}, s, i), i)
    case False{}:
      s

def continue_with(r: Bool, +s: List<&2, Card>, +i: Nat) -> List<&2, Card>:
  match r:
    case True{}:
      List.append(&2, Card, demote_all(upd_at(ODrop{}, False{}, act(TClose{}, s, i), i)), [SentActive{}])
    case False{}:
      s

def step(e: CardEvent, +s: List<&2, Card>) -> List<&2, Card>:
  match e:
    case Admit{}:
      admit(s)
    case Act{k, +i}:
      act(k, s, i)
    case Sweep{}:
      release(s)
    case Renew{+i}:
      renew_with(renewable(card_at(s, i)), s, i)
    case Continue{+i}:
      continue_with(sent_active(card_at(s, i)), s, i)

def run(es: List<&2, CardEvent>, +s: List<&2, Card>) -> List<&2, Card>:
  match es:
    case Nil{}:
      s
    case e <> rest:
      run(rest, step(e, s))

def live_count(s: List<&2, Card>) -> Load:
  match s:
    case Nil{}:
      LoadZero{}
    case h <> t:
      bump(is_live(h), live_count(t))

def view(+x: Sum) -> Bool:
  match x:
    case Sum{+p, +f, +s, w}:
      both(not_many(f), both(implies(negate(nz(f)), both(both(not_many(p), not_many(s)), negate(both(nz(p), nz(s))))), both(implies(nz(f), both(negate(nz(p)), not_many(s))), either(either(nz(p), either(nz(f), nz(s))), negate(w)))))

def one_live_card(+s: List<&2, Card>) -> Bool:
  view(sum(s))

def waiting(s: List<&2, Card>) -> Bool:
  match s:
    case Nil{}:
      False{}
    case h <> t:
      either(is_waiting(h), waiting(t))
