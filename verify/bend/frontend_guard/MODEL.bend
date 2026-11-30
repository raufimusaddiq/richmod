import Base

type St is Data:
  StIdle{}
  StLoading{}
  StRefreshing{}
  StError{}
  StReady{}

type Dat is Data:
  DNil{}
  DOne{}
  DTwo{}
  DThree{}

type Gen is Data:
  G0{}
  G1{}
  G2{}
  G3{}
  G4{}
  G5{}
  G6{}
  G7{}

type Mount is Data:
  MLive{}
  MGone{}

type Seen is Data:
  Seen0{}
  Seen1{}

type DSt is Data:
  DClosed{}
  DLoading{}
  DReady{}
  DError{}

type Key is Data:
  KNone{}
  KOne{}
  KTwo{}

type LiveVal is Data:
  LvNone{}
  LvYes{}

type Out is Data:
  BFree{}
  BHeld{}

type Tok is Data:
  T0{}
  T1{}
  T2{}
  T3{}

type LoadWorld is Data:
  LoadWorld{st: St, dat: Dat, gen: Gen, mount: Mount, seen: Seen}

type LoadEvent is Data:
  LStart{}
  LRefresh{}
  LRetry{}
  LKey{}
  LOk{id: Gen}
  LErr{id: Gen}
  LUnmount{}

type DrawerWorld is Data:
  DrawerWorld{dst: DSt, dat: Dat, gen: Gen, key: Key, mount: Mount, live: LiveVal}

type DrawerEvent is Data:
  DOpen{key: Key, seed: Dat}
  DOk{id: Gen}
  DErr{id: Gen}
  DRetry{}
  DClose{}
  DUnmount{}

type BusyWorld is Data:
  BusyWorld{out: Out, tok: Tok, mount: Mount}

type BusyEvent is Data:
  BBegin{}
  BEnd{token: Tok}
  BUnmount{}

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def and4(a: Bool, b: Bool, c: Bool, d: Bool) -> Bool:
  Bool.and(a, Bool.and(b, Bool.and(c, d)))

def and6(a: Bool, b: Bool, c: Bool, d: Bool, e: Bool, f: Bool) -> Bool:
  Bool.and(a, Bool.and(b, Bool.and(c, Bool.and(d, Bool.and(e, f)))))

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def succg(g: Gen) -> Gen:
  match g:
    case G0{}:
      G1{}
    case G1{}:
      G2{}
    case G2{}:
      G3{}
    case G3{}:
      G4{}
    case G4{}:
      G5{}
    case G5{}:
      G6{}
    case G6{}:
      G7{}
    case G7{}:
      G7{}

def succb(t: Tok) -> Tok:
  match t:
    case T0{}:
      T1{}
    case T1{}:
      T2{}
    case T2{}:
      T3{}
    case T3{}:
      T3{}

def dat_of(g: Gen) -> Dat:
  match g:
    case G0{}:
      DNil{}
    case G1{}:
      DOne{}
    case G2{}:
      DTwo{}
    case _:
      DThree{}

def gen_eq(a: Gen, b: Gen) -> Bool:
  match a b:
    case G0{} G0{}:
      True{}
    case G1{} G1{}:
      True{}
    case G2{} G2{}:
      True{}
    case G3{} G3{}:
      True{}
    case G4{} G4{}:
      True{}
    case G5{} G5{}:
      True{}
    case G6{} G6{}:
      True{}
    case G7{} G7{}:
      True{}
    case _ _:
      False{}

def st_eq(a: St, b: St) -> Bool:
  match a b:
    case StIdle{} StIdle{}:
      True{}
    case StLoading{} StLoading{}:
      True{}
    case StRefreshing{} StRefreshing{}:
      True{}
    case StError{} StError{}:
      True{}
    case StReady{} StReady{}:
      True{}
    case _ _:
      False{}

def dat_eq(a: Dat, b: Dat) -> Bool:
  match a b:
    case DNil{} DNil{}:
      True{}
    case DOne{} DOne{}:
      True{}
    case DTwo{} DTwo{}:
      True{}
    case DThree{} DThree{}:
      True{}
    case _ _:
      False{}

def mount_eq(a: Mount, b: Mount) -> Bool:
  match a b:
    case MLive{} MLive{}:
      True{}
    case MGone{} MGone{}:
      True{}
    case _ _:
      False{}

def seen_eq(a: Seen, b: Seen) -> Bool:
  match a b:
    case Seen0{} Seen0{}:
      True{}
    case Seen1{} Seen1{}:
      True{}
    case _ _:
      False{}

def dst_eq(a: DSt, b: DSt) -> Bool:
  match a b:
    case DClosed{} DClosed{}:
      True{}
    case DLoading{} DLoading{}:
      True{}
    case DReady{} DReady{}:
      True{}
    case DError{} DError{}:
      True{}
    case _ _:
      False{}

def key_eq(a: Key, b: Key) -> Bool:
  match a b:
    case KNone{} KNone{}:
      True{}
    case KOne{} KOne{}:
      True{}
    case KTwo{} KTwo{}:
      True{}
    case _ _:
      False{}

def out_eq(a: Out, b: Out) -> Bool:
  match a b:
    case BFree{} BFree{}:
      True{}
    case BHeld{} BHeld{}:
      True{}
    case _ _:
      False{}

def tok_eq(a: Tok, b: Tok) -> Bool:
  match a b:
    case T0{} T0{}:
      True{}
    case T1{} T1{}:
      True{}
    case T2{} T2{}:
      True{}
    case T3{} T3{}:
      True{}
    case _ _:
      False{}

def is_nil(d: Dat) -> Bool:
  match d:
    case DNil{}:
      True{}
    case _:
      False{}

def is_some(d: Dat) -> Bool:
  Bool.not(is_nil(d))

def load_eq(+a: LoadWorld, +b: LoadWorld) -> Bool:
  match a b:
    case LoadWorld{st1, dat1, gen1, mount1, seen1} LoadWorld{st2, dat2, gen2, mount2, seen2}:
      and4(st_eq(st1, st2), dat_eq(dat1, dat2), gen_eq(gen1, gen2), Bool.and(mount_eq(mount1, mount2), seen_eq(seen1, seen2)))

def live_eq(a: LiveVal, b: LiveVal) -> Bool:
  match a b:
    case LvNone{} LvNone{}:
      True{}
    case LvYes{} LvYes{}:
      True{}
    case _ _:
      False{}

def drawer_eq(+a: DrawerWorld, +b: DrawerWorld) -> Bool:
  match a b:
    case DrawerWorld{dst1, dat1, gen1, key1, mount1, live1} DrawerWorld{dst2, dat2, gen2, key2, mount2, live2}:
      Bool.and(and4(dst_eq(dst1, dst2), dat_eq(dat1, dat2), gen_eq(gen1, gen2), Bool.and(key_eq(key1, key2), mount_eq(mount1, mount2))), live_eq(live1, live2))

def busy_eq(+a: BusyWorld, +b: BusyWorld) -> Bool:
  match a b:
    case BusyWorld{out1, tok1, mount1} BusyWorld{out2, tok2, mount2}:
      and3(out_eq(out1, out2), tok_eq(tok1, tok2), mount_eq(mount1, mount2))

def fresh_load() -> LoadWorld:
  LoadWorld{StIdle{}, DNil{}, G0{}, MLive{}, Seen0{}}

def fresh_drawer() -> DrawerWorld:
  DrawerWorld{DClosed{}, DNil{}, G0{}, KNone{}, MLive{}, LvNone{}}

def fresh_busy() -> BusyWorld:
  BusyWorld{BFree{}, T0{}, MLive{}}

def l_apply(+w: LoadWorld) -> LoadWorld:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match mount seen:
        case MGone{} Seen0{}:
          LoadWorld{st, dat, gen, MGone{}, Seen0{}}
        case MGone{} Seen1{}:
          LoadWorld{st, dat, gen, MGone{}, Seen1{}}
        case MLive{} Seen0{}:
          LoadWorld{StLoading{}, dat, succg(gen), MLive{}, Seen0{}}
        case MLive{} Seen1{}:
          LoadWorld{StRefreshing{}, dat, succg(gen), MLive{}, Seen1{}}
def load_ok_body(mount: Mount, g: Gen, i: Gen, st: St, dat: Dat, seen: Seen) -> LoadWorld:
  match mount g i:
    case MGone{} _ _:
      LoadWorld{st, dat, g, MGone{}, seen}
    case MLive{} G1{} G1{}:
      LoadWorld{StReady{}, DOne{}, g, MLive{}, Seen1{}}
    case MLive{} G2{} G2{}:
      LoadWorld{StReady{}, DTwo{}, g, MLive{}, Seen1{}}
    case MLive{} G3{} G3{}:
      LoadWorld{StReady{}, DThree{}, g, MLive{}, Seen1{}}
    case MLive{} G4{} G4{}:
      LoadWorld{StReady{}, DThree{}, g, MLive{}, Seen1{}}
    case MLive{} G5{} G5{}:
      LoadWorld{StReady{}, DThree{}, g, MLive{}, Seen1{}}
    case MLive{} G6{} G6{}:
      LoadWorld{StReady{}, DThree{}, g, MLive{}, Seen1{}}
    case MLive{} G7{} G7{}:
      LoadWorld{StReady{}, DThree{}, g, MLive{}, Seen1{}}
    case _ _ _:
      LoadWorld{st, dat, g, mount, seen}

def l_ok(+w: LoadWorld, id: Gen) -> LoadWorld:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      load_ok_body(mount, gen, id, st, dat, seen)
def load_err_body(mount: Mount, g: Gen, i: Gen, st: St, dat: Dat, seen: Seen) -> LoadWorld:
  match mount g i:
    case MGone{} _ _:
      LoadWorld{st, dat, g, MGone{}, seen}
    case MLive{} G1{} G1{}:
      LoadWorld{StError{}, dat, g, MLive{}, seen}
    case MLive{} G2{} G2{}:
      LoadWorld{StError{}, dat, g, MLive{}, seen}
    case MLive{} G3{} G3{}:
      LoadWorld{StError{}, dat, g, MLive{}, seen}
    case MLive{} G4{} G4{}:
      LoadWorld{StError{}, dat, g, MLive{}, seen}
    case MLive{} G5{} G5{}:
      LoadWorld{StError{}, dat, g, MLive{}, seen}
    case MLive{} G6{} G6{}:
      LoadWorld{StError{}, dat, g, MLive{}, seen}
    case MLive{} G7{} G7{}:
      LoadWorld{StError{}, dat, g, MLive{}, seen}
    case _ _ _:
      LoadWorld{st, dat, g, mount, seen}

def l_err(+w: LoadWorld, id: Gen) -> LoadWorld:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      load_err_body(mount, gen, id, st, dat, seen)
def l_unmount(+w: LoadWorld) -> LoadWorld:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match mount:
        case MGone{}:
          w
        case MLive{}:
          LoadWorld{st, dat, gen, MGone{}, seen}

def l_step(+w: LoadWorld, e: LoadEvent) -> LoadWorld:
  match e:
    case LStart{}:
      l_apply(w)
    case LRefresh{}:
      l_apply(w)
    case LRetry{}:
      l_apply(w)
    case LKey{}:
      l_apply(w)
    case LOk{id}:
      l_ok(w, id)
    case LErr{id}:
      l_err(w, id)
    case LUnmount{}:
      l_unmount(w)

def l_run(es: List<&2, LoadEvent>, +w: LoadWorld) -> LoadWorld:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      l_run(rest, l_step(w, e))

def idle_gen_ok(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match st:
        case StIdle{}:
          gen_eq(gen, G0{})
        case _:
          True{}

def idle_nil_ok(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match st:
        case StIdle{}:
          Bool.and(is_nil(dat), seen_eq(seen, Seen0{}))
        case _:
          True{}

def seen_is_data(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match seen:
        case Seen0{}:
          is_nil(dat)
        case Seen1{}:
          is_some(dat)

def data_is_seen(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match dat:
        case DNil{}:
          seen_eq(seen, Seen0{})
        case _:
          seen_eq(seen, Seen1{})

def loading_nil_ok(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match st:
        case StLoading{}:
          is_nil(dat)
        case _:
          True{}

def refreshing_some_ok(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match st:
        case StRefreshing{}:
          is_some(dat)
        case _:
          True{}

def ready_some_ok(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match st:
        case StReady{}:
          is_some(dat)
        case _:
          True{}

def l_error_has_request(+w: LoadWorld) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match st:
        case StError{}:
          Bool.not(gen_eq(gen, G0{}))
        case _:
          True{}
def inv_load(+w: LoadWorld) -> Bool:
  and4(idle_gen_ok(w), idle_nil_ok(w), seen_is_data(w), Bool.and(data_is_seen(w), Bool.and(loading_nil_ok(w), Bool.and(refreshing_some_ok(w), Bool.and(ready_some_ok(w), l_error_has_request(w))))))

def l_gen(+w: LoadWorld) -> Gen:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      gen

def l_dat(+w: LoadWorld) -> Dat:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      dat

def l_stale_ok_noop(+w: LoadWorld, +id: Gen) -> Bool:
  implies(Bool.not(gen_eq(l_gen(w), id)), load_eq(l_step(w, LOk{id}), w))

def l_stale_err_noop(+w: LoadWorld, +id: Gen) -> Bool:
  implies(Bool.not(gen_eq(l_gen(w), id)), load_eq(l_step(w, LErr{id}), w))

def l_unmounted_noop(+w: LoadWorld, +e: LoadEvent) -> Bool:
  match w:
    case LoadWorld{st, dat, gen, mount, seen}:
      match mount:
        case MGone{}:
          load_eq(l_step(w, e), w)
        case MLive{}:
          True{}

def l_start_keeps_data(+w: LoadWorld, +e: LoadEvent) -> Bool:
  match e:
    case LStart{}:
      dat_eq(l_dat(l_step(w, e)), l_dat(w))
    case LRefresh{}:
      dat_eq(l_dat(l_step(w, e)), l_dat(w))
    case LRetry{}:
      dat_eq(l_dat(l_step(w, e)), l_dat(w))
    case LKey{}:
      dat_eq(l_dat(l_step(w, e)), l_dat(w))
    case _:
      True{}

def d_open(+w: DrawerWorld, key: Key, seed: Dat) -> DrawerWorld:
  match w:
    case DrawerWorld{dst, dat, gen, key0, mount, live}:
      match mount:
        case MGone{}:
          DrawerWorld{dst, dat, gen, key0, MGone{}, live}
        case MLive{}:
          DrawerWorld{DLoading{}, seed, succg(gen), key, MLive{}, LvYes{}}

def drawer_ok_body(mount: Mount, live: LiveVal, g: Gen, i: Gen, key: Key, st: DSt, dat: Dat) -> DrawerWorld:
  match mount live g i:
    case MGone{} LvYes{} _ _:
      DrawerWorld{st, dat, g, key, MGone{}, LvYes{}}
    case MGone{} LvNone{} _ _:
      DrawerWorld{st, dat, g, key, MGone{}, LvNone{}}
    case MLive{} LvNone{} _ _:
      DrawerWorld{st, dat, g, key, MLive{}, LvNone{}}
    case MLive{} LvYes{} G1{} G1{}:
      DrawerWorld{DReady{}, DOne{}, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G2{} G2{}:
      DrawerWorld{DReady{}, DTwo{}, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G3{} G3{}:
      DrawerWorld{DReady{}, DThree{}, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G4{} G4{}:
      DrawerWorld{DReady{}, DThree{}, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G5{} G5{}:
      DrawerWorld{DReady{}, DThree{}, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G6{} G6{}:
      DrawerWorld{DReady{}, DThree{}, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G7{} G7{}:
      DrawerWorld{DReady{}, DThree{}, g, key, MLive{}, LvYes{}}
    case _ _ _ _:
      DrawerWorld{st, dat, g, key, mount, LvYes{}}

def d_ok(+w: DrawerWorld, id: Gen) -> DrawerWorld:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      drawer_ok_body(mount, live, gen, id, key, dst, dat)

def drawer_err_body(mount: Mount, live: LiveVal, g: Gen, i: Gen, key: Key, st: DSt, dat: Dat) -> DrawerWorld:
  match mount live g i:
    case MGone{} LvYes{} _ _:
      DrawerWorld{st, dat, g, key, MGone{}, LvYes{}}
    case MGone{} LvNone{} _ _:
      DrawerWorld{st, dat, g, key, MGone{}, LvNone{}}
    case MLive{} LvNone{} _ _:
      DrawerWorld{st, dat, g, key, MLive{}, LvNone{}}
    case MLive{} LvYes{} G1{} G1{}:
      DrawerWorld{DError{}, dat, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G2{} G2{}:
      DrawerWorld{DError{}, dat, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G3{} G3{}:
      DrawerWorld{DError{}, dat, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G4{} G4{}:
      DrawerWorld{DError{}, dat, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G5{} G5{}:
      DrawerWorld{DError{}, dat, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G6{} G6{}:
      DrawerWorld{DError{}, dat, g, key, MLive{}, LvYes{}}
    case MLive{} LvYes{} G7{} G7{}:
      DrawerWorld{DError{}, dat, g, key, MLive{}, LvYes{}}
    case _ _ _ _:
      DrawerWorld{st, dat, g, key, mount, LvYes{}}

def d_err(+w: DrawerWorld, id: Gen) -> DrawerWorld:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      drawer_err_body(mount, live, gen, id, key, dst, dat)
def d_retry(+w: DrawerWorld) -> DrawerWorld:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match key mount:
        case KNone{} MGone{}:
          DrawerWorld{dst, dat, gen, key, MGone{}, live}
        case KNone{} MLive{}:
          DrawerWorld{dst, dat, gen, key, MLive{}, live}
        case _ MGone{}:
          DrawerWorld{dst, dat, gen, key, MGone{}, live}
        case _ MLive{}:
          DrawerWorld{DLoading{}, dat, succg(gen), key, MLive{}, LvYes{}}
def d_close(+w: DrawerWorld) -> DrawerWorld:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match mount:
        case MGone{}:
          DrawerWorld{dst, dat, gen, key, MGone{}, live}
        case MLive{}:
          DrawerWorld{DClosed{}, DNil{}, gen, KNone{}, MLive{}, LvNone{}}

def d_unmount(+w: DrawerWorld) -> DrawerWorld:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match mount:
        case MGone{}:
          DrawerWorld{dst, dat, gen, key, MGone{}, live}
        case MLive{}:
          DrawerWorld{dst, dat, gen, key, MGone{}, LvNone{}}

def d_step(+w: DrawerWorld, e: DrawerEvent) -> DrawerWorld:
  match e:
    case DOpen{key, seed}:
      match key:
        case KNone{}:
          w
        case _:
          d_open(w, key, seed)
    case DOk{id}:
      d_ok(w, id)
    case DErr{id}:
      d_err(w, id)
    case DRetry{}:
      d_retry(w)
    case DClose{}:
      d_close(w)
    case DUnmount{}:
      d_unmount(w)

def d_run(es: List<&2, DrawerEvent>, +w: DrawerWorld) -> DrawerWorld:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      d_run(rest, d_step(w, e))

def drawer_key(+w: DrawerWorld) -> Key:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      key

def drawer_gen(+w: DrawerWorld) -> Gen:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      gen

def closed_ok(+w: DrawerWorld) -> Bool:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match dst:
        case DClosed{}:
          Bool.and(is_nil(dat), Bool.and(key_eq(key, KNone{}), live_eq(live, LvNone{})))
        case _:
          True{}

def opened_ok(+w: DrawerWorld) -> Bool:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match dst:
        case DClosed{}:
          True{}
        case _:
          Bool.and(Bool.not(key_eq(key, KNone{})), Bool.and(Bool.not(gen_eq(gen, G0{})), Bool.or(live_eq(live, LvYes{}), mount_eq(mount, MGone{}))))

def ready_data_ok(+w: DrawerWorld) -> Bool:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match dst:
        case DReady{}:
          is_some(dat)
        case _:
          True{}

def error_retry_ok(+w: DrawerWorld) -> Bool:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match dst:
        case DError{}:
          Bool.not(key_eq(key, KNone{}))
        case _:
          True{}

def started_ok(+w: DrawerWorld) -> Bool:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match gen:
        case G0{}:
          dst_eq(dst, DClosed{})
        case _:
          True{}

def inv_drawer(+w: DrawerWorld) -> Bool:
  and4(closed_ok(w), opened_ok(w), ready_data_ok(w), Bool.and(error_retry_ok(w), started_ok(w)))

def d_stale_ok_noop(+w: DrawerWorld, +id: Gen) -> Bool:
  implies(Bool.not(gen_eq(drawer_gen(w), id)), drawer_eq(d_step(w, DOk{id}), w))

def d_stale_err_noop(+w: DrawerWorld, +id: Gen) -> Bool:
  implies(Bool.not(gen_eq(drawer_gen(w), id)), drawer_eq(d_step(w, DErr{id}), w))

def d_unmounted_noop(+w: DrawerWorld, +e: DrawerEvent) -> Bool:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      match mount:
        case MGone{}:
          drawer_eq(d_step(w, e), w)
        case MLive{}:
          True{}

def d_dat(+w: DrawerWorld) -> Dat:
  match w:
    case DrawerWorld{dst, dat, gen, key, mount, live}:
      dat

def d_retry_keeps_data(+w: DrawerWorld) -> Bool:
  dat_eq(d_dat(d_step(w, DRetry{})), d_dat(w))

def b_begin(+w: BusyWorld) -> BusyWorld:
  match w:
    case BusyWorld{out, tok, mount}:
      match out mount:
        case _ MGone{}:
          w
        case BHeld{} MLive{}:
          w
        case BFree{} MLive{}:
          BusyWorld{BHeld{}, succb(tok), MLive{}}
def b_end(+w: BusyWorld, token: Tok) -> BusyWorld:
  match w:
    case BusyWorld{out, tok, mount}:
      match out mount:
        case _ MGone{}:
          w
        case BFree{} MLive{}:
          w
        case BHeld{} MLive{}:
          BusyWorld{BFree{}, tok, MLive{}}
def b_unmount(+w: BusyWorld) -> BusyWorld:
  match w:
    case BusyWorld{out, tok, mount}:
      match mount:
        case MGone{}:
          w
        case MLive{}:
          BusyWorld{out, tok, MGone{}}

def b_step(+w: BusyWorld, e: BusyEvent) -> BusyWorld:
  match e:
    case BBegin{}:
      b_begin(w)
    case BEnd{token}:
      b_end(w, token)
    case BUnmount{}:
      b_unmount(w)

def b_run(es: List<&2, BusyEvent>, +w: BusyWorld) -> BusyWorld:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      b_run(rest, b_step(w, e))

def is_busy(+w: BusyWorld) -> Bool:
  match w:
    case BusyWorld{out, tok, mount}:
      match out:
        case BFree{}:
          False{}
        case BHeld{}:
          True{}

def b_begin_refused(+w: BusyWorld) -> Bool:
  implies(is_busy(w), busy_eq(b_step(w, BBegin{}), w))

def b_end_free_noop(+w: BusyWorld, +token: Tok) -> Bool:
  implies(Bool.not(is_busy(w)), busy_eq(b_step(w, BEnd{token}), w))

def mount_tok(+w: BusyWorld) -> Tok:
  match w:
    case BusyWorld{out, tok, mount}:
      tok

def b_live(+w: BusyWorld) -> Bool:
  match w:
    case BusyWorld{out, tok, mount}:
      match mount:
        case MLive{}:
          True{}
        case MGone{}:
          False{}

def b_stale_end_would_clear(+w: BusyWorld, +token: Tok) -> Bool:
  implies(Bool.and(b_live(w), Bool.and(is_busy(w), Bool.not(tok_eq(token, mount_tok(w))))), Bool.not(is_busy(b_step(w, BEnd{token}))))

def b_unmounted_noop(+w: BusyWorld, +e: BusyEvent) -> Bool:
  match w:
    case BusyWorld{out, tok, mount}:
      match mount:
        case MGone{}:
          busy_eq(b_step(w, e), w)
        case MLive{}:
          True{}
