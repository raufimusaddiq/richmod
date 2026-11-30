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

def line(name: String, +src: M.Src, +doc: M.Doc, +f: M.Facts) -> String:
  name ++ ": src " ++ show_src(src) ++ " doc " ++ show_doc(doc) ++ " pending " ++ show_bool(M.fact_pend(f)) ++ " accepted " ++ show_bool(M.fact_acc(f)) ++ " rejected " ++ show_bool(M.fact_rej(f)) ++ " => src " ++ show_src(M.refresh_src(f, src)) ++ " doc " ++ show_doc(M.refresh_doc(f, doc)) ++ "\n"

def album_line(name: String, +a: M.Album) -> String:
  name ++ ": ignored " ++ show_bool(M.page_ignored(M.album_add(a))) ++ " records " ++ show_bool(M.page_creates_transaction(M.album_add(a))) ++ "\n"

def report() -> String:
  line("failed source with rejected facts", M.SFail{}, M.DClass{}, M.Facts{False{}, False{}, True{}}) ++ line("failed source with pending facts", M.SFail{}, M.DClass{}, M.Facts{True{}, False{}, False{}}) ++ line("dismissed wealth document", M.SReview{}, M.DReview{}, M.Facts{False{}, False{}, True{}}) ++ line("accepted wins over rejected", M.SFail{}, M.DClass{}, M.Facts{False{}, True{}, True{}}) ++ album_line("tenth album page", M.A9{}) ++ album_line("eleventh album page", M.A10{})

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(report())
