import Base

type TxSt is Data:
  TxNR{}
  TxCF{}
  TxVD{}

type ItemSt is Data:
  ItemLive{}
  ItemRes{}
  ItemCanc{}
  ItemExp{}

type ReqSt is Data:
  ReqLive{}
  ReqRes{}
  ReqCanc{}
  ReqExp{}

type ConvSt is Data:
  ConvNone{}
  ConvAwait{}
  ConvMerchant{}
  ConvRes{}

type SrcSt is Data:
  SrcRecv{}
  SrcDone{}
  SrcReview{}
  SrcFail{}
  SrcIgnore{}

type MergeSt is Data:
  MergeNone{}
  MergeTarget{}
  MergeSource{}

type SalSt is Data:
  SalNone{}
  SalCF{}
  SalVD{}

type CardSt is Data:
  CardNone{}
  CardQueued{}
  CardLive{}

type World is Data:
  World{tx: TxSt, item: ItemSt, req: ReqSt, conv: ConvSt, src: SrcSt, merge: MergeSt, sal: SalSt, card: CardSt}

type GoEvent is Data:
  ConfirmReview{}
  RejectReview{}
  MergeDuplicate{}
  Unmerge{}
  VoidWeb{}
  ReopenReview{}
  AskMerchant{}
  AnswerMerchant{}
  MarkSalary{}
  ResolveCycle{}
  ExpireRequest{}
  ReviveCard{}
  ReleaseCard{}
  ExpireCopy{}
  SourceFailure{}
  RefreshSource{}

def tx_of(+w: World) -> TxSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      tx

def item_of(+w: World) -> ItemSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      item

def req_of(+w: World) -> ReqSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      req

def conv_of(+w: World) -> ConvSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      conv

def src_of(+w: World) -> SrcSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      src

def merge_of(+w: World) -> MergeSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      merge

def sal_of(+w: World) -> SalSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      sal

def card_of(+w: World) -> CardSt:
  match w:
    case World{tx, item, req, conv, src, merge, sal, card}:
      card

def with_tx(+w: World, +v: TxSt) -> World:
  match v:
    case TxNR{}:
      World{TxNR{}, item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case TxCF{}:
      World{TxCF{}, item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case TxVD{}:
      World{TxVD{}, item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}

def with_item(+w: World, +v: ItemSt) -> World:
  match v:
    case ItemLive{}:
      World{tx_of(w), ItemLive{}, req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ItemRes{}:
      World{tx_of(w), ItemRes{}, req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ItemCanc{}:
      World{tx_of(w), ItemCanc{}, req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ItemExp{}:
      World{tx_of(w), ItemExp{}, req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}

def with_req(+w: World, +v: ReqSt) -> World:
  match v:
    case ReqLive{}:
      World{tx_of(w), item_of(w), ReqLive{}, conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ReqRes{}:
      World{tx_of(w), item_of(w), ReqRes{}, conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ReqCanc{}:
      World{tx_of(w), item_of(w), ReqCanc{}, conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ReqExp{}:
      World{tx_of(w), item_of(w), ReqExp{}, conv_of(w), src_of(w), merge_of(w), sal_of(w), card_of(w)}

def with_conv(+w: World, +v: ConvSt) -> World:
  match v:
    case ConvNone{}:
      World{tx_of(w), item_of(w), req_of(w), ConvNone{}, src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ConvAwait{}:
      World{tx_of(w), item_of(w), req_of(w), ConvAwait{}, src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ConvMerchant{}:
      World{tx_of(w), item_of(w), req_of(w), ConvMerchant{}, src_of(w), merge_of(w), sal_of(w), card_of(w)}
    case ConvRes{}:
      World{tx_of(w), item_of(w), req_of(w), ConvRes{}, src_of(w), merge_of(w), sal_of(w), card_of(w)}

def with_src(+w: World, +v: SrcSt) -> World:
  match v:
    case SrcRecv{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), SrcRecv{}, merge_of(w), sal_of(w), card_of(w)}
    case SrcDone{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), SrcDone{}, merge_of(w), sal_of(w), card_of(w)}
    case SrcReview{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), SrcReview{}, merge_of(w), sal_of(w), card_of(w)}
    case SrcFail{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), SrcFail{}, merge_of(w), sal_of(w), card_of(w)}
    case SrcIgnore{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), SrcIgnore{}, merge_of(w), sal_of(w), card_of(w)}

def with_merge(+w: World, +v: MergeSt) -> World:
  match v:
    case MergeNone{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), MergeNone{}, sal_of(w), card_of(w)}
    case MergeTarget{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), MergeTarget{}, sal_of(w), card_of(w)}
    case MergeSource{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), MergeSource{}, sal_of(w), card_of(w)}

def with_sal(+w: World, +v: SalSt) -> World:
  match v:
    case SalNone{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), SalNone{}, card_of(w)}
    case SalCF{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), SalCF{}, card_of(w)}
    case SalVD{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), SalVD{}, card_of(w)}

def with_card(+w: World, +v: CardSt) -> World:
  match v:
    case CardNone{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), CardNone{}}
    case CardQueued{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), CardQueued{}}
    case CardLive{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), CardLive{}}

def tx_nr(t: TxSt) -> Bool:
  match t:
    case TxNR{}:
      True{}
    case _:
      False{}

def tx_cf(t: TxSt) -> Bool:
  match t:
    case TxCF{}:
      True{}
    case _:
      False{}

def tx_vd(t: TxSt) -> Bool:
  match t:
    case TxVD{}:
      True{}
    case _:
      False{}

def item_live(i: ItemSt) -> Bool:
  match i:
    case ItemLive{}:
      True{}
    case _:
      False{}

def req_live(r: ReqSt) -> Bool:
  match r:
    case ReqLive{}:
      True{}
    case _:
      False{}

def req_openable(r: ReqSt) -> Bool:
  match r:
    case ReqLive{}:
      True{}
    case ReqExp{}:
      True{}
    case _:
      False{}

def conv_await(c: ConvSt) -> Bool:
  match c:
    case ConvAwait{}:
      True{}
    case _:
      False{}

def conv_merchant(c: ConvSt) -> Bool:
  match c:
    case ConvMerchant{}:
      True{}
    case _:
      False{}

def conv_open(c: ConvSt) -> Bool:
  match c:
    case ConvAwait{}:
      True{}
    case ConvMerchant{}:
      True{}
    case _:
      False{}

def src_review(s: SrcSt) -> Bool:
  match s:
    case SrcReview{}:
      True{}
    case _:
      False{}

def src_fail(s: SrcSt) -> Bool:
  match s:
    case SrcFail{}:
      True{}
    case _:
      False{}

def src_done(s: SrcSt) -> Bool:
  match s:
    case SrcDone{}:
      True{}
    case _:
      False{}

def src_ignore(s: SrcSt) -> Bool:
  match s:
    case SrcIgnore{}:
      True{}
    case _:
      False{}

def merge_target(m: MergeSt) -> Bool:
  match m:
    case MergeTarget{}:
      True{}
    case _:
      False{}

def merge_source(m: MergeSt) -> Bool:
  match m:
    case MergeSource{}:
      True{}
    case _:
      False{}

def sal_cf(s: SalSt) -> Bool:
  match s:
    case SalCF{}:
      True{}
    case _:
      False{}

def sal_vd(s: SalSt) -> Bool:
  match s:
    case SalVD{}:
      True{}
    case _:
      False{}

def sal_none(s: SalSt) -> Bool:
  match s:
    case SalNone{}:
      True{}
    case _:
      False{}

def card_live(c: CardSt) -> Bool:
  match c:
    case CardLive{}:
      True{}
    case _:
      False{}

def card_queued(c: CardSt) -> Bool:
  match c:
    case CardQueued{}:
      True{}
    case _:
      False{}

def card_none(c: CardSt) -> Bool:
  match c:
    case CardNone{}:
      True{}
    case _:
      False{}

def not2(a: Bool) -> Bool:
  Bool.not(a)

def and2(a: Bool, b: Bool) -> Bool:
  Bool.and(a, b)

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def when(+c: Bool, +yes: World, +no: World) -> World:
  match c:
    case False{}:
      no
    case True{}:
      yes

def fresh_world() -> World:
  World{TxNR{}, ItemLive{}, ReqLive{}, ConvAwait{}, SrcReview{}, MergeNone{}, SalNone{}, CardNone{}}

def sal_after_confirm(s: SalSt) -> SalSt:
  match s:
    case SalVD{}:
      SalCF{}
    case _:
      s

def src_after_reject(s: SrcSt) -> SrcSt:
  match s:
    case SrcFail{}:
      SrcFail{}
    case _:
      SrcIgnore{}

def item_after_void_sal(s: SalSt, +w: World) -> ItemSt:
  match s:
    case SalCF{}:
      ItemRes{}
    case _:
      item_of(w)

def req_after_void_sal(s: SalSt, +w: World) -> ReqSt:
  match s:
    case SalCF{}:
      ReqRes{}
    case _:
      req_of(w)

def item_after_void(+w: World) -> ItemSt:
  item_after_void_sal(sal_of(w), w)

def req_after_void(+w: World) -> ReqSt:
  req_after_void_sal(sal_of(w), w)

def src_unfailed_tx(t: TxSt) -> SrcSt:
  match t:
    case TxCF{}:
      SrcDone{}
    case TxVD{}:
      SrcIgnore{}
    case TxNR{}:
      SrcReview{}

def src_unfailed_live(+c: Bool, +w: World) -> SrcSt:
  match c:
    case True{}:
      SrcReview{}
    case False{}:
      src_unfailed_tx(tx_of(w))

def src_unfailed(+w: World) -> SrcSt:
  src_unfailed_live(Bool.and(item_live(item_of(w)), Bool.not(tx_cf(tx_of(w)))), w)

def src_failed_under(t: TxSt) -> Bool:
  match t:
    case TxCF{}:
      False{}
    case _:
      True{}

def src_after_refresh_fail(+c: Bool, +w: World) -> SrcSt:
  match c:
    case True{}:
      SrcFail{}
    case False{}:
      src_unfailed(w)

def src_after_refresh_src(s: SrcSt, +w: World) -> SrcSt:
  match s:
    case SrcFail{}:
      src_after_refresh_fail(src_failed_under(tx_of(w)), w)
    case _:
      src_unfailed(w)

def src_after_refresh(+w: World) -> SrcSt:
  src_after_refresh_src(src_of(w), w)

def confirm_review(+w: World) -> World:
  when(and2(tx_nr(tx_of(w)), item_live(item_of(w))),
    with_card(with_sal(with_src(with_conv(with_req(with_item(with_tx(w, TxCF{}), ItemRes{}), ReqRes{}), ConvRes{}), SrcDone{}), sal_after_confirm(sal_of(w))), CardNone{}),
    w)

def reject_review(+w: World) -> World:
  when(and2(tx_nr(tx_of(w)), not2(merge_target(merge_of(w)))),
    with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), ItemRes{}), ReqCanc{}), ConvRes{}), src_after_reject(src_of(w))), CardNone{}),
    w)

def merge_duplicate(+w: World) -> World:
  when(and3(tx_nr(tx_of(w)), not2(merge_target(merge_of(w))), sal_none(sal_of(w))),
    with_merge(with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), ItemRes{}), ReqCanc{}), ConvRes{}), SrcDone{}), CardNone{}), MergeSource{}),
    w)

def unmerge(+w: World) -> World:
  when(and2(merge_source(merge_of(w)), tx_vd(tx_of(w))),
    with_merge(with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxNR{}), ItemLive{}), ReqLive{}), ConvRes{}), SrcReview{}), CardNone{}), MergeNone{}),
    w)

def void_web(+w: World) -> World:
  when(and3(tx_cf(tx_of(w)), Bool.or(not2(item_live(item_of(w))), sal_cf(sal_of(w))), not2(merge_target(merge_of(w)))),
    with_sal(with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), item_after_void(w)), req_after_void(w)), ConvRes{}), src_of(w)), CardNone{}), SalVD{}),
    w)

def reopen_review(+w: World) -> World:
  when(and3(tx_cf(tx_of(w)), not2(item_live(item_of(w))), and2(not2(merge_target(merge_of(w))), not2(sal_cf(sal_of(w))))),
    with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxNR{}), ItemLive{}), ReqLive{}), ConvRes{}), SrcReview{}), CardNone{}),
    w)

def ask_merchant(+w: World) -> World:
  when(and3(tx_cf(tx_of(w)), not2(item_live(item_of(w))), not2(conv_open(conv_of(w)))),
    with_conv(w, ConvMerchant{}),
    w)

def answer_merchant(+w: World) -> World:
  when(and2(conv_merchant(conv_of(w)), tx_cf(tx_of(w))),
    with_conv(w, ConvRes{}),
    w)

def mark_salary(+w: World) -> World:
  when(and3(tx_cf(tx_of(w)), sal_none(sal_of(w)), not2(item_live(item_of(w)))),
    with_card(with_conv(with_req(with_item(with_sal(w, SalCF{}), ItemLive{}), ReqLive{}), ConvAwait{}), CardLive{}),
    w)

def resolve_cycle(+w: World) -> World:
  when(and3(item_live(item_of(w)), tx_cf(tx_of(w)), sal_cf(sal_of(w))),
    with_src(with_card(with_conv(with_req(with_item(w, ItemRes{}), ReqRes{}), ConvRes{}), CardNone{}), SrcDone{}),
    w)

def expire_request(+w: World) -> World:
  when(and2(req_live(req_of(w)), card_live(card_of(w))),
    with_card(with_req(w, ReqExp{}), CardNone{}),
    w)

def revive_card(+w: World) -> World:
  when(and3(item_live(item_of(w)), req_openable(req_of(w)), and2(not2(card_queued(card_of(w))), not2(merge_source(merge_of(w))))),
    with_card(with_req(w, ReqLive{}), CardLive{}),
    w)

def release_card(+w: World) -> World:
  when(and3(card_queued(card_of(w)), req_live(req_of(w)), item_live(item_of(w))),
    with_card(w, CardLive{}),
    w)

def expire_copy(+w: World) -> World:
  when(not2(card_none(card_of(w))),
    with_card(w, CardNone{}),
    w)

def source_failure(+w: World) -> World:
  when(and2(src_review(src_of(w)), not2(tx_cf(tx_of(w)))),
    with_src(w, SrcFail{}),
    w)

def refresh_source(+w: World) -> World:
  with_src(w, src_after_refresh(w))

def step(+w: World, e: GoEvent) -> World:
  match e:
    case ConfirmReview{}:
      confirm_review(w)
    case RejectReview{}:
      reject_review(w)
    case MergeDuplicate{}:
      merge_duplicate(w)
    case Unmerge{}:
      unmerge(w)
    case VoidWeb{}:
      void_web(w)
    case ReopenReview{}:
      reopen_review(w)
    case AskMerchant{}:
      ask_merchant(w)
    case AnswerMerchant{}:
      answer_merchant(w)
    case MarkSalary{}:
      mark_salary(w)
    case ResolveCycle{}:
      resolve_cycle(w)
    case ExpireRequest{}:
      expire_request(w)
    case ReviveCard{}:
      revive_card(w)
    case ReleaseCard{}:
      release_card(w)
    case ExpireCopy{}:
      expire_copy(w)
    case SourceFailure{}:
      source_failure(w)
    case RefreshSource{}:
      refresh_source(w)

def run(es: List<&2, GoEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def law_void_closed(+w: World) -> Bool:
  implies(tx_vd(tx_of(w)),
    Bool.and(not2(item_live(item_of(w))),
      Bool.and(not2(req_live(req_of(w))),
        Bool.and(not2(conv_open(conv_of(w))), card_none(card_of(w))))))

def law_needs_review_path(+w: World) -> Bool:
  implies(tx_nr(tx_of(w)), Bool.and(item_live(item_of(w)), req_openable(req_of(w))))

def law_confirmed_clean(+w: World) -> Bool:
  implies(tx_cf(tx_of(w)),
    Bool.and(Bool.or(not2(item_live(item_of(w))), sal_cf(sal_of(w))),
      Bool.or(not2(conv_await(conv_of(w))), item_live(item_of(w)))))

def law_source_agree(+w: World) -> Bool:
  Bool.and(implies(tx_cf(tx_of(w)), not2(src_fail(src_of(w)))),
    Bool.and(implies(src_review(src_of(w)), Bool.and(item_live(item_of(w)), not2(tx_cf(tx_of(w))))),
      implies(src_done(src_of(w)), Bool.or(not2(item_live(item_of(w))), sal_cf(sal_of(w))))))

def law_merge_source_closed(+w: World) -> Bool:
  Bool.and(implies(merge_source(merge_of(w)),
      Bool.and(tx_vd(tx_of(w)),
        Bool.and(not2(item_live(item_of(w))),
          Bool.and(not2(req_live(req_of(w))),
            Bool.and(not2(conv_open(conv_of(w))),
              Bool.and(card_none(card_of(w)), sal_none(sal_of(w)))))))),
    implies(merge_target(merge_of(w)), not2(tx_vd(tx_of(w)))))

def law_salary_follows(+w: World) -> Bool:
  Bool.and(implies(sal_cf(sal_of(w)), tx_cf(tx_of(w))),
    implies(sal_vd(sal_of(w)), tx_vd(tx_of(w))))

def law_card_chain(+w: World) -> Bool:
  Bool.and(implies(card_live(card_of(w)), req_live(req_of(w))),
    Bool.and(implies(card_live(card_of(w)), item_live(item_of(w))),
      Bool.and(implies(card_live(card_of(w)), not2(merge_source(merge_of(w)))),
        implies(card_queued(card_of(w)), req_live(req_of(w))))))

def law_item_request(+w: World) -> Bool:
  Bool.and(implies(item_live(item_of(w)), req_openable(req_of(w))),
    Bool.and(implies(req_live(req_of(w)), item_live(item_of(w))),
      Bool.and(implies(conv_await(conv_of(w)), item_live(item_of(w))),
        implies(conv_merchant(conv_of(w)), tx_cf(tx_of(w))))))

def inv(+w: World) -> Bool:
  Bool.and(law_void_closed(w),
    Bool.and(law_needs_review_path(w),
      Bool.and(law_confirmed_clean(w),
        Bool.and(law_source_agree(w),
          Bool.and(law_merge_source_closed(w),
            Bool.and(law_salary_follows(w),
              Bool.and(law_card_chain(w), law_item_request(w))))))))

def law_ok(+w: World, +e: GoEvent) -> Bool:
  implies(inv(w), inv(step(w, e)))

def all_events_ok(+w: World) -> Bool:
  Bool.and(law_ok(w, ConfirmReview{}),
    Bool.and(law_ok(w, RejectReview{}),
      Bool.and(law_ok(w, MergeDuplicate{}),
        Bool.and(law_ok(w, Unmerge{}),
          Bool.and(law_ok(w, VoidWeb{}),
            Bool.and(law_ok(w, ReopenReview{}),
              Bool.and(law_ok(w, AskMerchant{}),
                Bool.and(law_ok(w, AnswerMerchant{}),
                  Bool.and(law_ok(w, MarkSalary{}),
                    Bool.and(law_ok(w, ResolveCycle{}),
                      Bool.and(law_ok(w, ExpireRequest{}),
                        Bool.and(law_ok(w, ReviveCard{}),
                          Bool.and(law_ok(w, ReleaseCard{}),
                            Bool.and(law_ok(w, ExpireCopy{}),
                              Bool.and(law_ok(w, SourceFailure{}),
                                law_ok(w, RefreshSource{}))))))))))))))))
