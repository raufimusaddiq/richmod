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
  CardExp{}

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
  TransferIgnore{}
  SalaryIgnore{}
  EvidenceDispute{}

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
    case CardExp{}:
      World{tx_of(w), item_of(w), req_of(w), conv_of(w), src_of(w), merge_of(w), sal_of(w), CardExp{}}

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

def card_exp(c: CardSt) -> Bool:
  match c:
    case CardExp{}:
      True{}
    case _:
      False{}

def card_open(c: CardSt) -> Bool:
  match c:
    case CardLive{}:
      True{}
    case CardQueued{}:
      True{}
    case _:
      False{}

def not2(a: Bool) -> Bool:
  Bool.not(a)

def and2(a: Bool, b: Bool) -> Bool:
  Bool.and(a, b)

def and3(a: Bool, b: Bool, c: Bool) -> Bool:
  Bool.and(a, Bool.and(b, c))

def and4(a: Bool, b: Bool, c: Bool, d: Bool) -> Bool:
  Bool.and(a, Bool.and(b, Bool.and(c, d)))

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def when(+c: Bool, +yes: World, +no: World) -> World:
  match c:
    case False{}:
      no
    case True{}:
      yes

def fresh_world() -> World:
  World{TxNR{}, ItemLive{}, ReqLive{}, ConvAwait{}, SrcReview{}, MergeNone{}, SalNone{}, CardLive{}}

def sal_after_void(s: SalSt) -> SalSt:
  match s:
    case SalCF{}:
      SalVD{}
    case _:
      s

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

def card_after_close(c: CardSt) -> CardSt:
  match c:
    case CardNone{}:
      CardNone{}
    case _:
      CardExp{}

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

def guard_confirm(+w: World) -> Bool:
  and3(tx_nr(tx_of(w)), item_live(item_of(w)), req_live(req_of(w)))

def confirm_review(+w: World) -> World:
  when(guard_confirm(w),
    with_card(with_sal(with_src(with_conv(with_req(with_item(with_tx(w, TxCF{}), ItemRes{}), ReqRes{}), ConvRes{}), SrcDone{}), sal_after_confirm(sal_of(w))), card_after_close(card_of(w))),
    w)

def guard_reject(+w: World) -> Bool:
  and3(tx_nr(tx_of(w)), req_live(req_of(w)), not2(merge_target(merge_of(w))))

def reject_review(+w: World) -> World:
  when(guard_reject(w),
    with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), ItemRes{}), ReqCanc{}), ConvRes{}), src_after_reject(src_of(w))), card_after_close(card_of(w))),
    w)

def guard_merge(+w: World) -> Bool:
  and4(tx_nr(tx_of(w)), req_live(req_of(w)), not2(merge_target(merge_of(w))), sal_none(sal_of(w)))

def merge_duplicate(+w: World) -> World:
  when(guard_merge(w),
    with_merge(with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), ItemRes{}), ReqCanc{}), ConvRes{}), SrcDone{}), card_after_close(card_of(w))), MergeSource{}),
    w)

def guard_unmerge(+w: World) -> Bool:
  and2(merge_source(merge_of(w)), tx_vd(tx_of(w)))

def unmerge(+w: World) -> World:
  when(guard_unmerge(w),
    with_merge(with_src(with_conv(with_req(with_item(with_tx(w, TxNR{}), ItemLive{}), ReqLive{}), ConvAwait{}), SrcReview{}), MergeNone{}),
    w)

def guard_void(+w: World) -> Bool:
  and3(tx_cf(tx_of(w)), Bool.or(not2(item_live(item_of(w))), sal_cf(sal_of(w))), not2(merge_target(merge_of(w))))

def void_web(+w: World) -> World:
  when(guard_void(w),
    with_sal(with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), item_after_void(w)), req_after_void(w)), ConvRes{}), src_of(w)), card_after_close(card_of(w))), sal_after_void(sal_of(w))),
    w)

def guard_reopen(+w: World) -> Bool:
  and4(tx_cf(tx_of(w)), not2(item_live(item_of(w))), not2(merge_target(merge_of(w))), not2(sal_cf(sal_of(w))))

def reopen_review(+w: World) -> World:
  when(guard_reopen(w),
    with_src(with_conv(with_req(with_item(with_tx(w, TxNR{}), ItemLive{}), ReqLive{}), ConvAwait{}), SrcReview{}),
    w)

def guard_ask(+w: World) -> Bool:
  and3(tx_cf(tx_of(w)), not2(item_live(item_of(w))), not2(conv_open(conv_of(w))))

def ask_merchant(+w: World) -> World:
  when(guard_ask(w),
    with_conv(w, ConvMerchant{}),
    w)

def guard_answer(+w: World) -> Bool:
  and2(conv_merchant(conv_of(w)), tx_cf(tx_of(w)))

def answer_merchant(+w: World) -> World:
  when(guard_answer(w),
    with_conv(w, ConvRes{}),
    w)

def guard_salary(+w: World) -> Bool:
  and3(tx_cf(tx_of(w)), sal_none(sal_of(w)), not2(item_live(item_of(w))))

def mark_salary(+w: World) -> World:
  when(guard_salary(w),
    with_sal(w, SalCF{}),
    w)

def guard_cycle(+w: World) -> Bool:
  and4(item_live(item_of(w)), req_live(req_of(w)), tx_cf(tx_of(w)), sal_cf(sal_of(w)))

def resolve_cycle(+w: World) -> World:
  when(guard_cycle(w),
    with_card(with_src(with_conv(with_req(with_item(w, ItemRes{}), ReqRes{}), ConvRes{}), SrcDone{}), card_after_close(card_of(w))),
    w)

def guard_expire(+w: World) -> Bool:
  and2(req_live(req_of(w)), card_live(card_of(w)))

def expire_request(+w: World) -> World:
  when(guard_expire(w),
    with_card(with_req(w, ReqExp{}), CardExp{}),
    w)

def guard_revive(+w: World) -> Bool:
  and4(card_exp(card_of(w)), item_live(item_of(w)), req_openable(req_of(w)), not2(merge_source(merge_of(w))))

def revive_card(+w: World) -> World:
  when(guard_revive(w),
    with_card(with_req(w, ReqLive{}), CardLive{}),
    w)

def guard_release(+w: World) -> Bool:
  and3(card_queued(card_of(w)), item_live(item_of(w)), req_openable(req_of(w)))

def release_card(+w: World) -> World:
  when(guard_release(w),
    with_card(with_req(w, ReqLive{}), CardLive{}),
    w)

def guard_copy(+w: World) -> Bool:
  card_live(card_of(w))

def expire_copy(+w: World) -> World:
  when(guard_copy(w),
    with_card(w, CardExp{}),
    w)

def guard_fail(+w: World) -> Bool:
  and2(src_review(src_of(w)), not2(tx_cf(tx_of(w))))

def source_failure(+w: World) -> World:
  when(guard_fail(w),
    with_src(w, SrcFail{}),
    w)

def refresh_source(+w: World) -> World:
  with_src(w, src_after_refresh(w))

def guard_transfer_ignore(+w: World) -> Bool:
  and4(tx_nr(tx_of(w)), Bool.and(item_live(item_of(w)), req_live(req_of(w))), sal_none(sal_of(w)), not2(merge_target(merge_of(w))))

def transfer_ignore(+w: World) -> World:
  when(guard_transfer_ignore(w),
    with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), ItemRes{}), ReqRes{}), ConvRes{}), src_after_reject(src_of(w))), card_after_close(card_of(w))),
    w)

def guard_salary_ignore(+w: World) -> Bool:
  and4(tx_nr(tx_of(w)), Bool.and(item_live(item_of(w)), req_live(req_of(w))), sal_vd(sal_of(w)), not2(merge_target(merge_of(w))))

def salary_ignore(+w: World) -> World:
  when(guard_salary_ignore(w),
    with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxVD{}), ItemRes{}), ReqRes{}), ConvRes{}), src_after_reject(src_of(w))), card_after_close(card_of(w))),
    w)

def guard_dispute(+w: World) -> Bool:
  and4(tx_cf(tx_of(w)), not2(item_live(item_of(w))), sal_none(sal_of(w)), not2(merge_target(merge_of(w))))

def evidence_dispute(+w: World) -> World:
  when(guard_dispute(w),
    with_card(with_src(with_conv(with_req(with_item(with_tx(w, TxNR{}), ItemLive{}), ReqLive{}), ConvAwait{}), SrcReview{}), CardNone{}),
    w)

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
    case TransferIgnore{}:
      transfer_ignore(w)
    case SalaryIgnore{}:
      salary_ignore(w)
    case EvidenceDispute{}:
      evidence_dispute(w)

def applies(+w: World, e: GoEvent) -> Bool:
  match e:
    case ConfirmReview{}:
      guard_confirm(w)
    case RejectReview{}:
      guard_reject(w)
    case MergeDuplicate{}:
      guard_merge(w)
    case Unmerge{}:
      guard_unmerge(w)
    case VoidWeb{}:
      guard_void(w)
    case ReopenReview{}:
      guard_reopen(w)
    case AskMerchant{}:
      guard_ask(w)
    case AnswerMerchant{}:
      guard_answer(w)
    case MarkSalary{}:
      guard_salary(w)
    case ResolveCycle{}:
      guard_cycle(w)
    case ExpireRequest{}:
      guard_expire(w)
    case ReviveCard{}:
      guard_revive(w)
    case ReleaseCard{}:
      guard_release(w)
    case ExpireCopy{}:
      guard_copy(w)
    case SourceFailure{}:
      guard_fail(w)
    case RefreshSource{}:
      True{}
    case TransferIgnore{}:
      guard_transfer_ignore(w)
    case SalaryIgnore{}:
      guard_salary_ignore(w)
    case EvidenceDispute{}:
      guard_dispute(w)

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
        Bool.and(not2(conv_open(conv_of(w))), not2(card_open(card_of(w)))))))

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
              Bool.and(not2(card_open(card_of(w))), sal_none(sal_of(w)))))))),
    implies(merge_target(merge_of(w)), not2(tx_vd(tx_of(w)))))

def law_salary_follows(+w: World) -> Bool:
  Bool.and(implies(sal_cf(sal_of(w)), tx_cf(tx_of(w))),
    implies(sal_vd(sal_of(w)), tx_vd(tx_of(w))))

def law_card_chain(+w: World) -> Bool:
  Bool.and(implies(card_live(card_of(w)), req_live(req_of(w))),
    Bool.and(implies(card_live(card_of(w)), item_live(item_of(w))),
      Bool.and(implies(card_live(card_of(w)), not2(merge_source(merge_of(w)))),
        Bool.and(implies(card_queued(card_of(w)), req_openable(req_of(w))),
          implies(card_queued(card_of(w)), item_live(item_of(w)))))))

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
                                Bool.and(law_ok(w, RefreshSource{}),
                                  Bool.and(law_ok(w, TransferIgnore{}),
                                    Bool.and(law_ok(w, SalaryIgnore{}),
                                      law_ok(w, EvidenceDispute{})))))))))))))))))))
