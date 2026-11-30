import Base

type Src is Data:
  SRecv{}
  SProc{}
  SDone{}
  SReview{}
  SIgnore{}
  SFail{}

type Doc is Data:
  DRecv{}
  DClass{}
  DExtr{}
  DReview{}
  DFail{}

type Facts is Data:
  Facts{pend: Bool, acc: Bool, rej: Bool}

def fact_pend(f: Facts) -> Bool:
  match f:
    case Facts{p, a, r}:
      p

def fact_acc(f: Facts) -> Bool:
  match f:
    case Facts{p, a, r}:
      a

def fact_rej(f: Facts) -> Bool:
  match f:
    case Facts{p, a, r}:
      r

def refresh_unfailed(f: Facts, src: Src) -> Src:
  match f:
    case Facts{p, a, r}:
      match p:
        case True{}:
          SReview{}
        case False{}:
          match a:
            case True{}:
              SDone{}
            case False{}:
              match r:
                case True{}:
                  SIgnore{}
                case False{}:
                  match src:
                    case SIgnore{}:
                      SIgnore{}
                    case _:
                      SDone{}

def refresh_src(f: Facts, src: Src) -> Src:
  match f:
    case Facts{p, a, r}:
      match a:
        case False{}:
          match src:
            case SFail{}:
              SFail{}
            case _:
              refresh_unfailed(Facts{p, False{}, r}, src)
        case True{}:
          match src:
            case SFail{}:
              refresh_unfailed(Facts{p, True{}, r}, SProc{})
            case _:
              refresh_unfailed(Facts{p, True{}, r}, src)

def refresh_doc(f: Facts, doc: Doc) -> Doc:
  match f:
    case Facts{p, a, r}:
      match p:
        case True{}:
          match doc:
            case DReview{}:
              DReview{}
            case DExtr{}:
              DReview{}
            case other:
              other
        case False{}:
          match doc:
            case DReview{}:
              DExtr{}
            case DExtr{}:
              DExtr{}
            case other:
              other

def is_review(s: Src) -> Bool:
  match s:
    case SReview{}:
      True{}
    case _:
      False{}

def doc_is_review(d: Doc) -> Bool:
  match d:
    case DReview{}:
      True{}
    case _:
      False{}

def is_extracted(d: Doc) -> Bool:
  match d:
    case DExtr{}:
      True{}
    case _:
      False{}

def is_done(s: Src) -> Bool:
  match s:
    case SDone{}:
      True{}
    case _:
      False{}

def is_fail(s: Src) -> Bool:
  match s:
    case SFail{}:
      True{}
    case _:
      False{}

def is_ignore(s: Src) -> Bool:
  match s:
    case SIgnore{}:
      True{}
    case _:
      False{}

def in_doc_filter(d: Doc) -> Bool:
  match d:
    case DReview{}:
      True{}
    case DExtr{}:
      True{}
    case _:
      False{}

def is_settled(s: Src) -> Bool:
  match s:
    case SDone{}:
      True{}
    case SReview{}:
      True{}
    case SIgnore{}:
      True{}
    case SFail{}:
      True{}
    case _:
      False{}

def src_same(a: Src, b: Src) -> Bool:
  match a b:
    case SRecv{} SRecv{}:
      True{}
    case SProc{} SProc{}:
      True{}
    case SDone{} SDone{}:
      True{}
    case SReview{} SReview{}:
      True{}
    case SIgnore{} SIgnore{}:
      True{}
    case SFail{} SFail{}:
      True{}
    case _ _:
      False{}

def doc_same(a: Doc, b: Doc) -> Bool:
  match a b:
    case DRecv{} DRecv{}:
      True{}
    case DClass{} DClass{}:
      True{}
    case DExtr{} DExtr{}:
      True{}
    case DReview{} DReview{}:
      True{}
    case DFail{} DFail{}:
      True{}
    case _ _:
      False{}

def is_blank_facts(f: Facts) -> Bool:
  match f:
    case Facts{p, a, r}:
      Bool.and(Bool.not(p), Bool.and(Bool.not(a), Bool.not(r)))

type Ev is Data:
  EvClassify{}
  EvAcceptEvidence{}
  EvRejectProposal{}
  EvOpenReview{}
  EvResolveReview{}
  EvIgnoreDocument{}
  EvFail{}
  EvIgnoreFailed{}
  EvQueueDrained{}

type Life is Data:
  Life{src: Src, doc: Doc, facts: Facts}

def is_ignore_failed(e: Ev) -> Bool:
  match e:
    case EvIgnoreFailed{}:
      True{}
    case _:
      False{}

def is_explicit_ignore(e: Ev) -> Bool:
  match e:
    case EvIgnoreFailed{}:
      True{}
    case EvIgnoreDocument{}:
      True{}
    case _:
      False{}

def adds_accept(e: Ev) -> Bool:
  match e:
    case EvAcceptEvidence{}:
      True{}
    case _:
      False{}

def is_fail_event(e: Ev) -> Bool:
  match e:
    case EvFail{}:
      True{}
    case _:
      False{}

def life_src(l: Life) -> Src:
  match l:
    case Life{src, doc, facts}:
      src

def life_doc(l: Life) -> Doc:
  match l:
    case Life{src, doc, facts}:
      doc

def life_facts(l: Life) -> Facts:
  match l:
    case Life{src, doc, facts}:
      facts

def life_is_fail(l: Life) -> Bool:
  match l:
    case Life{src, doc, facts}:
      is_fail(src)

def event_allowed(e: Ev, f: Facts) -> Bool:
  match e:
    case EvFail{}:
      is_blank_facts(f)
    case _:
      True{}

def set_life(+f: Facts, doc: Doc, src: Src) -> Life:
  Life{src, refresh_doc(f, doc), f}

def with_accept(f: Facts) -> Facts:
  match f:
    case Facts{p, a, r}:
      Facts{p, True{}, r}

def with_reject(f: Facts) -> Facts:
  match f:
    case Facts{p, a, r}:
      Facts{p, a, True{}}

def with_open(f: Facts) -> Facts:
  match f:
    case Facts{p, a, r}:
      Facts{True{}, a, r}

def with_resolve(f: Facts) -> Facts:
  match f:
    case Facts{p, a, r}:
      Facts{False{}, a, r}

def step_fail(l: Life) -> Life:
  match l:
    case Life{src, doc, facts}:
      match facts:
        case Facts{p, a, r}:
          match p:
            case True{}:
              Life{src, doc, facts}
            case False{}:
              match a:
                case True{}:
                  Life{src, doc, facts}
                case False{}:
                  match r:
                    case True{}:
                      Life{src, doc, facts}
                    case False{}:
                      Life{SFail{}, DFail{}, facts}

def step(e: Ev, l: Life) -> Life:
  match e:
    case EvClassify{}:
      match l:
        case Life{src, doc, facts}:
          Life{src, DClass{}, facts}
    case EvAcceptEvidence{}:
      match l:
        case Life{src, doc, +facts}:
          set_life(with_accept(facts), doc, refresh_src(with_accept(facts), src))
    case EvRejectProposal{}:
      match l:
        case Life{src, doc, +facts}:
          set_life(with_reject(facts), doc, refresh_src(with_reject(facts), src))
    case EvOpenReview{}:
      match l:
        case Life{src, doc, +facts}:
          set_life(with_open(facts), doc, refresh_src(with_open(facts), src))
    case EvResolveReview{}:
      match l:
        case Life{src, doc, +facts}:
          set_life(with_resolve(facts), doc, refresh_src(with_resolve(facts), src))
    case EvIgnoreDocument{}:
      match l:
        case Life{src, doc, +facts}:
          set_life(facts, doc, refresh_src(facts, SIgnore{}))
    case EvFail{}:
      step_fail(l)
    case EvIgnoreFailed{}:
      match l:
        case Life{src, doc, facts}:
          Life{SIgnore{}, doc, facts}
    case EvQueueDrained{}:
      match l:
        case Life{src, doc, +facts}:
          Life{refresh_src(facts, src), refresh_doc(facts, doc), facts}

type Album is Data:
  A0{}
  A1{}
  A2{}
  A3{}
  A4{}
  A5{}
  A6{}
  A7{}
  A8{}
  A9{}
  A10{}
  AOver{}

type PageResult is Data:
  PageAdded{id: Album}
  PageIgnored{id: Album}

def album_add(a: Album) -> PageResult:
  match a:
    case A0{}:
      PageAdded{A1{}}
    case A1{}:
      PageAdded{A2{}}
    case A2{}:
      PageAdded{A3{}}
    case A3{}:
      PageAdded{A4{}}
    case A4{}:
      PageAdded{A5{}}
    case A5{}:
      PageAdded{A6{}}
    case A6{}:
      PageAdded{A7{}}
    case A7{}:
      PageAdded{A8{}}
    case A8{}:
      PageAdded{A9{}}
    case A9{}:
      PageAdded{A10{}}
    case A10{}:
      PageIgnored{A10{}}
    case AOver{}:
      PageIgnored{AOver{}}

def page_ignored(r: PageResult) -> Bool:
  match r:
    case PageAdded{a}:
      False{}
    case PageIgnored{a}:
      True{}

def page_creates_transaction(r: PageResult) -> Bool:
  match r:
    case PageAdded{a}:
      True{}
    case PageIgnored{a}:
      False{}

def album_at_limit(a: Album) -> Bool:
  match a:
    case A10{}:
      True{}
    case AOver{}:
      True{}
    case _:
      False{}
