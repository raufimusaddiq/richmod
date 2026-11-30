import Base
import ./MODEL.bend as M
import ./CASES.bend as C

def l_name(e: M.LoadEvent) -> String:
  match e:
    case M.LStart{}:
      "L"
    case M.LRefresh{}:
      "R"
    case M.LRetry{}:
      "T"
    case M.LKey{}:
      "K"
    case M.LOk{id}:
      match id:
        case M.G1{}:
          "1"
        case M.G2{}:
          "2"
        case M.G3{}:
          "3"
        case _:
          "9"
    case M.LErr{id}:
      match id:
        case M.G1{}:
          "a"
        case M.G2{}:
          "b"
        case M.G3{}:
          "c"
        case _:
          "z"
    case M.LUnmount{}:
      "U"

def d_name(e: M.DrawerEvent) -> String:
  match e:
    case M.DOpen{key, seed}:
      match key seed:
        case M.KOne{} M.DTwo{}:
          "Q"
        case M.KOne{} _:
          "O"
        case M.KTwo{} _:
          "P"
        case _ _:
          "o"
    case M.DOk{id}:
      match id:
        case M.G1{}:
          "1"
        case M.G2{}:
          "2"
        case M.G3{}:
          "3"
        case _:
          "9"
    case M.DErr{id}:
      match id:
        case M.G1{}:
          "a"
        case M.G2{}:
          "b"
        case M.G3{}:
          "c"
        case _:
          "z"
    case M.DRetry{}:
      "R"
    case M.DClose{}:
      "C"
    case M.DUnmount{}:
      "U"

def b_name(e: M.BusyEvent) -> String:
  match e:
    case M.BBegin{}:
      "B"
    case M.BEnd{token}:
      "E"
    case M.BUnmount{}:
      "U"

def l_letters(es: List<&2, M.LoadEvent>) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      match rest:
        case Nil{}:
          l_name(e)
        case _:
          l_name(e) ++ " " ++ l_letters(rest)

def d_letters(es: List<&2, M.DrawerEvent>) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      match rest:
        case Nil{}:
          d_name(e)
        case _:
          d_name(e) ++ " " ++ d_letters(rest)

def b_letters(es: List<&2, M.BusyEvent>) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      match rest:
        case Nil{}:
          b_name(e)
        case _:
          b_name(e) ++ " " ++ b_letters(rest)

def l_rows(cs: List<&2, C.LoadCase>) -> String:
  match cs:
    case Nil{}:
      ""
    case Con{c, rest}:
      match c:
        case C.LoadCase{name, +es}:
          "load|" ++ name ++ "|" ++ l_letters(es) ++ "\n" ++ l_rows(rest)

def d_rows(cs: List<&2, C.DrawerCase>) -> String:
  match cs:
    case Nil{}:
      ""
    case Con{c, rest}:
      match c:
        case C.DrawerCase{name, +es}:
          "drawer|" ++ name ++ "|" ++ d_letters(es) ++ "\n" ++ d_rows(rest)

def b_rows(cs: List<&2, C.BusyCase>) -> String:
  match cs:
    case Nil{}:
      ""
    case Con{c, rest}:
      match c:
        case C.BusyCase{name, +es}:
          "busy|" ++ name ++ "|" ++ b_letters(es) ++ "\n" ++ b_rows(rest)

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(l_rows(C.l_cases()))
    IO.print(d_rows(C.d_cases()))
    IO.print(b_rows(C.b_cases()))
