import Base
import ./MODEL.bend as M

def show_src(s: M.Src) -> String:
  match s:
    case M.SRecv{}:
      "RECEIVED"
    case M.SProc{}:
      "PROCESSING"
    case M.SDone{}:
      "PROCESSED"
    case M.SReview{}:
      "NEEDS_REVIEW"
    case M.SIgnore{}:
      "IGNORED"
    case M.SFail{}:
      "FAILED"

def show_doc(d: M.Doc) -> String:
  match d:
    case M.DRecv{}:
      "RECEIVED"
    case M.DClass{}:
      "CLASSIFIED"
    case M.DExtr{}:
      "EXTRACTED"
    case M.DReview{}:
      "NEEDS_REVIEW"
    case M.DFail{}:
      "FAILED"

def show_bool(b: Bool) -> String:
  match b:
    case False{}:
      "false"
    case True{}:
      "true"

def row(+src: M.Src, +doc: M.Doc, +pend: Bool, +acc: Bool, +rej: Bool) -> String:
  show_src(src) ++ " " ++ show_doc(doc) ++ " " ++ show_bool(pend) ++ " " ++ show_bool(acc) ++ " " ++ show_bool(rej) ++ " " ++ show_src(M.refresh_src((M.Facts{pend, acc, rej} : M.Facts), src)) ++ " " ++ show_doc(M.refresh_doc((M.Facts{pend, acc, rej} : M.Facts), doc)) ++ "\n"

def srcs(+doc: M.Doc, +pend: Bool, +acc: Bool, +rej: Bool) -> String:
  row(M.SRecv{}, doc, pend, acc, rej) ++ row(M.SProc{}, doc, pend, acc, rej) ++ row(M.SDone{}, doc, pend, acc, rej) ++ row(M.SReview{}, doc, pend, acc, rej) ++ row(M.SIgnore{}, doc, pend, acc, rej) ++ row(M.SFail{}, doc, pend, acc, rej)

def docs(+pend: Bool, +acc: Bool, +rej: Bool) -> String:
  srcs(M.DRecv{}, pend, acc, rej) ++ srcs(M.DClass{}, pend, acc, rej) ++ srcs(M.DExtr{}, pend, acc, rej) ++ srcs(M.DReview{}, pend, acc, rej) ++ srcs(M.DFail{}, pend, acc, rej)

def rejs(+pend: Bool, +acc: Bool) -> String:
  docs(pend, acc, False{}) ++ docs(pend, acc, True{})

def accs(+pend: Bool) -> String:
  rejs(pend, False{}) ++ rejs(pend, True{})

def table() -> String:
  accs(False{}) ++ accs(True{})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(table())
