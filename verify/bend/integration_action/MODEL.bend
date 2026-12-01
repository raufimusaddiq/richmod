import Base

type Act is Data:
  ActNone{}
  ActOpen{}
  ActResolved{}
  ActDismissed{}
  ActExpired{}

type Src is Data:
  SRecv{}
  SProc{}
  SFail{}
  SDone{}
  SIgnore{}

type St is Data:
  St{act: Act, src: Src}

type Ev is Data:
  EvSweep{}
  EvUserResolve{}
  EvAutoResolve{}
  EvSourceRefail{}

def act_of(s: St) -> Act:
  match s:
    case St{a, x}:
      a

def src_of(s: St) -> Src:
  match s:
    case St{a, x}:
      x

def set_act(a: Act, s: St) -> St:
  match s:
    case St{_, x}:
      St{a, x}

def set_src(x: Src, s: St) -> St:
  match s:
    case St{a, _}:
      St{a, x}

def act_same(a: Act, b: Act) -> Bool:
  match a b:
    case ActNone{} ActNone{}:
      True{}
    case ActOpen{} ActOpen{}:
      True{}
    case ActResolved{} ActResolved{}:
      True{}
    case ActDismissed{} ActDismissed{}:
      True{}
    case ActExpired{} ActExpired{}:
      True{}
    case _ _:
      False{}

def src_same(a: Src, b: Src) -> Bool:
  match a b:
    case SRecv{} SRecv{}:
      True{}
    case SProc{} SProc{}:
      True{}
    case SFail{} SFail{}:
      True{}
    case SDone{} SDone{}:
      True{}
    case SIgnore{} SIgnore{}:
      True{}
    case _ _:
      False{}

def st_same(a: St, b: St) -> Bool:
  match a b:
    case St{a1, x1} St{a2, x2}:
      Bool.and(act_same(a1, a2), src_same(x1, x2))

def settled(a: Act) -> Bool:
  match a:
    case ActResolved{}:
      True{}
    case ActDismissed{}:
      True{}
    case ActExpired{}:
      True{}
    case _:
      False{}

def live_source(x: Src) -> Bool:
  match x:
    case SRecv{}:
      True{}
    case SProc{}:
      True{}
    case SFail{}:
      True{}
    case _:
      False{}

def step(e: Ev, s: St) -> St:
  match e:
    case EvSweep{}:
      match s:
        case St{ActNone{}, SRecv{}}:
          set_act(ActOpen{}, s)
        case St{ActNone{}, SProc{}}:
          set_act(ActOpen{}, s)
        case St{ActNone{}, SFail{}}:
          set_act(ActOpen{}, s)
        case _:
          s
    case EvUserResolve{}:
      match s:
        case St{ActOpen{}, SRecv{}}:
          set_src(SIgnore{}, set_act(ActResolved{}, s))
        case St{ActOpen{}, SProc{}}:
          set_src(SIgnore{}, set_act(ActResolved{}, s))
        case St{ActOpen{}, SFail{}}:
          set_src(SIgnore{}, set_act(ActResolved{}, s))
        case St{ActOpen{}, x}:
          set_act(ActResolved{}, s)
        case _:
          s
    case EvAutoResolve{}:
      match s:
        case St{ActOpen{}, x}:
          set_act(ActResolved{}, s)
        case _:
          s
    case EvSourceRefail{}:
      match s:
        case St{a, SIgnore{}}:
          set_src(SFail{}, s)
        case _:
          s

def revives_source(e: Ev) -> Bool:
  match e:
    case EvSourceRefail{}:
      True{}
    case _:
      False{}
