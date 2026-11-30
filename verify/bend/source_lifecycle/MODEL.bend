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

def refresh_src(f: Facts, src: Src) -> Src:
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
                    case SFail{}:
                      SFail{}
                    case _:
                      SDone{}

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
