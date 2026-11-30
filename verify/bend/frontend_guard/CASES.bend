import Base
import ./MODEL.bend as M

type LoadCase is Data:
  LoadCase{name: String, es: List<&2, M.LoadEvent>}

type DrawerCase is Data:
  DrawerCase{name: String, es: List<&2, M.DrawerEvent>}

type BusyCase is Data:
  BusyCase{name: String, es: List<&2, M.BusyEvent>}

def l_cases() -> List<&2, LoadCase>:
  [
    LoadCase{"start-ok", [M.LStart{}, M.LOk{M.G1{}}]},
    LoadCase{"start-err", [M.LStart{}, M.LErr{M.G1{}}]},
    LoadCase{"ok-then-refresh", [M.LStart{}, M.LOk{M.G1{}}, M.LRefresh{}, M.LOk{M.G2{}}]},
    LoadCase{"refresh-fails", [M.LStart{}, M.LOk{M.G1{}}, M.LRefresh{}, M.LErr{M.G2{}}]},
    LoadCase{"late-stale-ok", [M.LStart{}, M.LRefresh{}, M.LOk{M.G2{}}, M.LOk{M.G1{}}]},
    LoadCase{"error-retry", [M.LStart{}, M.LErr{M.G1{}}, M.LRetry{}, M.LOk{M.G2{}}]},
    LoadCase{"error-retry-fails", [M.LStart{}, M.LErr{M.G1{}}, M.LRetry{}, M.LErr{M.G2{}}]},
    LoadCase{"stale-before-second", [M.LStart{}, M.LRefresh{}, M.LOk{M.G1{}}, M.LOk{M.G2{}}]},
    LoadCase{"key-change", [M.LStart{}, M.LOk{M.G1{}}, M.LKey{}, M.LOk{M.G2{}}]},
    LoadCase{"late-stale-err", [M.LStart{}, M.LKey{}, M.LErr{M.G2{}}, M.LErr{M.G1{}}]},
    LoadCase{"unmount-then-response", [M.LStart{}, M.LOk{M.G1{}}, M.LUnmount{}, M.LOk{M.G2{}}]},
    LoadCase{"unmount-then-start", [M.LStart{}, M.LOk{M.G1{}}, M.LUnmount{}, M.LRefresh{}, M.LOk{M.G2{}}]},
    LoadCase{"double-start", [M.LStart{}, M.LRefresh{}, M.LOk{M.G1{}}]},
    LoadCase{"error-then-refresh", [M.LStart{}, M.LOk{M.G1{}}, M.LRefresh{}, M.LErr{M.G2{}}, M.LRefresh{}, M.LOk{M.G3{}}]},
    LoadCase{"no-request-response", [M.LOk{M.G1{}}]},
    LoadCase{"stale-err-after-ready", [M.LStart{}, M.LRefresh{}, M.LOk{M.G2{}}, M.LErr{M.G1{}}]}
  ]

def d_cases() -> List<&2, DrawerCase>:
  [
    DrawerCase{"open-ok", [M.DOpen{M.KOne{}, M.DNil{}}, M.DOk{M.G1{}}]},
    DrawerCase{"open-err", [M.DOpen{M.KOne{}, M.DNil{}}, M.DErr{M.G1{}}]},
    DrawerCase{"open-err-retry", [M.DOpen{M.KOne{}, M.DNil{}}, M.DErr{M.G1{}}, M.DRetry{}, M.DOk{M.G2{}}]},
    DrawerCase{"open-close", [M.DOpen{M.KOne{}, M.DNil{}}, M.DOk{M.G1{}}, M.DClose{}]},
    DrawerCase{"close-then-stale", [M.DOpen{M.KOne{}, M.DNil{}}, M.DClose{}, M.DOk{M.G1{}}]},
    DrawerCase{"reopen-ok", [M.DOpen{M.KOne{}, M.DNil{}}, M.DClose{}, M.DOpen{M.KTwo{}, M.DNil{}}, M.DOk{M.G2{}}]},
    DrawerCase{"reopen-stale-first", [M.DOpen{M.KOne{}, M.DNil{}}, M.DClose{}, M.DOpen{M.KTwo{}, M.DNil{}}, M.DOk{M.G1{}}, M.DOk{M.G2{}}]},
    DrawerCase{"open-open", [M.DOpen{M.KOne{}, M.DNil{}}, M.DOpen{M.KTwo{}, M.DNil{}}, M.DOk{M.G1{}}]},
    DrawerCase{"open-open-ok2", [M.DOpen{M.KOne{}, M.DNil{}}, M.DOpen{M.KTwo{}, M.DNil{}}, M.DOk{M.G2{}}]},
    DrawerCase{"open-seeded", [M.DOpen{M.KOne{}, M.DTwo{}}, M.DErr{M.G1{}}]},
    DrawerCase{"unmount-then-ok", [M.DOpen{M.KOne{}, M.DNil{}}, M.DUnmount{}, M.DOk{M.G1{}}]},
    DrawerCase{"error-retry-error", [M.DOpen{M.KOne{}, M.DNil{}}, M.DErr{M.G1{}}, M.DRetry{}, M.DErr{M.G2{}}]},
    DrawerCase{"retry-from-closed", [M.DClose{}, M.DRetry{}]},
    DrawerCase{"error-then-open-other", [M.DOpen{M.KOne{}, M.DNil{}}, M.DErr{M.G1{}}, M.DOpen{M.KTwo{}, M.DNil{}}, M.DOk{M.G2{}}]}
  ]

def b_cases() -> List<&2, BusyCase>:
  [
    BusyCase{"begin-end", [M.BBegin{}, M.BEnd{M.T1{}}]},
    BusyCase{"begin-begin-end", [M.BBegin{}, M.BBegin{}, M.BEnd{M.T1{}}]},
    BusyCase{"begin-end-end", [M.BBegin{}, M.BEnd{M.T1{}}, M.BEnd{M.T1{}}]},
    BusyCase{"begin-end-begin-end", [M.BBegin{}, M.BEnd{M.T1{}}, M.BBegin{}, M.BEnd{M.T2{}}]},
    BusyCase{"begin-begin-end-end", [M.BBegin{}, M.BBegin{}, M.BEnd{M.T1{}}, M.BEnd{M.T1{}}]},
    BusyCase{"unmount-then-begin", [M.BBegin{}, M.BUnmount{}, M.BBegin{}, M.BEnd{M.T1{}}]}
  ]
