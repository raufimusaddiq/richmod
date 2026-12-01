import Base

type X is Data:
  XP{}
  XR{}
  XA{}
  XI{}

type W is Data:
  WN{}
  WP{}
  WC{}
  WA{}
  WD{}

type It is Data:
  In{}
  If{}
  Itx{}
  Iw{}

type St is Data:
  St{x: X, w: W, i: It}

type Ev is Data:
  EvWorkerReview{}
  EvWorkerWealth{}
  EvTrxReview{}
  EvAutoApply{}
  EvWorkerIgnore{}
  EvResolveEntities{}
  EvReviewIgnore{}
  EvWealthApplyUI{}
  EvWealthResolve{}
  EvWealthDismiss{}
  EvTrxApply{}
  EvTrxIgnore{}
  EvReopenW{}
  EvReopenF{}

def x_of(s: St) -> X:
  match s:
    case St{a, w, i}:
      a

def w_of(s: St) -> W:
  match s:
    case St{a, w, i}:
      w

def i_of(s: St) -> It:
  match s:
    case St{a, w, i}:
      i

def set_x(a: X, s: St) -> St:
  match s:
    case St{_, w, i}:
      St{a, w, i}

def set_w(w: W, s: St) -> St:
  match s:
    case St{a, _, i}:
      St{a, w, i}

def set_i(i: It, s: St) -> St:
  match s:
    case St{a, w, _}:
      St{a, w, i}

def x_same(a: X, b: X) -> Bool:
  match a b:
    case XP{} XP{}:
      True{}
    case XR{} XR{}:
      True{}
    case XA{} XA{}:
      True{}
    case XI{} XI{}:
      True{}
    case _ _:
      False{}

def w_same(a: W, b: W) -> Bool:
  match a b:
    case WN{} WN{}:
      True{}
    case WP{} WP{}:
      True{}
    case WC{} WC{}:
      True{}
    case WA{} WA{}:
      True{}
    case WD{} WD{}:
      True{}
    case _ _:
      False{}

def i_same(a: It, b: It) -> Bool:
  match a b:
    case In{} In{}:
      True{}
    case If{} If{}:
      True{}
    case Itx{} Itx{}:
      True{}
    case Iw{} Iw{}:
      True{}
    case _ _:
      False{}

def st_same(a: St, b: St) -> Bool:
  match a b:
    case St{x1, w1, i1} St{x2, w2, i2}:
      Bool.and(x_same(x1, x2), Bool.and(w_same(w1, w2), i_same(i1, i2)))

def terminal(x: X) -> Bool:
  match x:
    case XA{}:
      True{}
    case XI{}:
      True{}
    case _:
      False{}

def open_item(s: St) -> St:
  match s:
    case St{a, w, In{}}:
      set_i(If{}, s)
    case _:
      s

def wealth_item(s: St) -> St:
  match s:
    case St{a, w, In{}}:
      set_i(Iw{}, s)
    case _:
      s

def reopen_x(s: St) -> St:
  match s:
    case St{XA{}, w, i}:
      set_x(XR{}, s)
    case St{XI{}, w, i}:
      set_x(XR{}, s)
    case _:
      s

def financial_apply(s: St) -> St:
  match s:
    case St{XP{}, w, i}:
      set_x(XA{}, s)
    case St{XR{}, w, i}:
      set_x(XA{}, s)
    case _:
      s

def step(e: Ev, s: St) -> St:
  match e:
    case EvWorkerReview{}:
      match s:
        case St{XP{}, w, i}:
          open_item(set_x(XR{}, s))
        case _:
          s
    case EvWorkerWealth{}:
      match s:
        case St{XP{}, WN{}, i}:
          wealth_item(set_w(WP{}, set_x(XR{}, s)))
        case St{XP{}, w, i}:
          wealth_item(set_x(XR{}, s))
        case _:
          s
    case EvTrxReview{}:
      match s:
        case St{XP{}, w, i}:
          open_item(set_x(XR{}, s))
        case _:
          s
    case EvAutoApply{}:
      match s:
        case St{XP{}, w, i}:
          set_w(WC{}, set_x(XA{}, s))
        case _:
          s
    case EvWorkerIgnore{}:
      match s:
        case St{XP{}, w, i}:
          set_x(XI{}, s)
        case _:
          s
    case EvResolveEntities{}:
      match s:
        case St{XR{}, w, If{}}:
          set_i(In{}, set_x(XP{}, s))
        case _:
          s
    case EvReviewIgnore{}:
      match s:
        case St{XR{}, w, If{}}:
          set_i(In{}, set_x(XI{}, s))
        case St{XR{}, w, Itx{}}:
          set_i(In{}, set_x(XI{}, s))
        case _:
          s
    case EvWealthApplyUI{}:
      match s:
        case St{a, WP{}, i}:
          set_i(In{}, set_w(WA{}, financial_apply(s)))
        case St{a, WC{}, i}:
          set_i(In{}, set_w(WA{}, financial_apply(s)))
        case _:
          s
    case EvWealthResolve{}:
      match s:
        case St{XP{}, WP{}, i}:
          set_i(In{}, set_w(WC{}, set_x(XA{}, s)))
        case St{XR{}, WP{}, i}:
          set_i(In{}, set_w(WC{}, set_x(XA{}, s)))
        case St{a, WP{}, i}:
          set_i(In{}, set_w(WC{}, s))
        case _:
          s
    case EvWealthDismiss{}:
      match s:
        case St{XP{}, WP{}, i}:
          set_i(In{}, set_w(WD{}, set_x(XI{}, s)))
        case St{XR{}, WP{}, i}:
          set_i(In{}, set_w(WD{}, set_x(XI{}, s)))
        case St{a, WP{}, i}:
          set_i(In{}, set_w(WD{}, s))
        case _:
          s
    case EvTrxApply{}:
      match s:
        case St{XR{}, w, Itx{}}:
          set_i(In{}, set_x(XA{}, s))
        case St{a, w, Itx{}}:
          set_i(In{}, s)
        case _:
          s
    case EvTrxIgnore{}:
      match s:
        case St{XR{}, w, Itx{}}:
          set_i(In{}, set_x(XI{}, s))
        case St{a, w, Itx{}}:
          set_i(In{}, s)
        case _:
          s
    case EvReopenW{}:
      match s:
        case St{a, WC{}, i}:
          set_i(Iw{}, set_w(WP{}, reopen_x(s)))
        case St{a, WD{}, i}:
          set_i(Iw{}, set_w(WP{}, reopen_x(s)))
        case _:
          s
    case EvReopenF{}:
      match s:
        case St{XI{}, WN{}, i}:
          set_i(If{}, set_x(XR{}, s))
        case St{XR{}, WN{}, i}:
          set_i(If{}, set_x(XR{}, s))
        case _:
          s

def not_w(w: W) -> Bool:
  match w:
    case WN{}:
      False{}
    case _:
      True{}

def inv(s: St) -> Bool:
  match s:
    case St{+x, +w, +i}:
      Bool.and(
        Bool.or(Bool.not(terminal(x)), Bool.not(w_same(w, WP{}))),
        Bool.and(
          Bool.or(Bool.not(w_same(w, WP{})), x_same(x, XR{})),
          Bool.and(
            Bool.or(Bool.not(w_same(w, WP{})), i_same(i, Iw{})),
            Bool.and(
              Bool.or(x_same(x, XR{}), i_same(i, In{})),
              Bool.and(
                Bool.or(Bool.not(i_same(i, Iw{})), Bool.not(w_same(w, WN{}))),
                Bool.and(
                  Bool.or(Bool.not(w_same(w, WC{})), x_same(x, XA{})),
                  Bool.and(
                    Bool.or(Bool.not(w_same(w, WA{})), x_same(x, XA{})),
                    Bool.and(
                      Bool.or(Bool.not(w_same(w, WD{})), x_same(x, XI{})),
                      Bool.or(Bool.not(x_same(x, XR{})), Bool.not(i_same(i, In{})))
                    )
                  )
                )
              )
            )
          )
        )
      )

def reopens(e: Ev) -> Bool:
  match e:
    case EvReopenW{}:
      True{}
    case EvReopenF{}:
      True{}
    case _:
      False{}

def ignores_from_pending(e: Ev) -> Bool:
  match e:
    case EvWorkerIgnore{}:
      True{}
    case _:
      False{}

def unguarded_wealth_apply(s: St) -> St:
  match s:
    case St{a, WP{}, i}:
      set_x(XA{}, s)
    case St{a, WC{}, i}:
      set_x(XA{}, s)
    case _:
      s
