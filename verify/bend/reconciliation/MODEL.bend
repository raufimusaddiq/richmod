import Base

type PropSt is Data:
  PropNone{}
  PropPending{}
  PropReview{}
  PropAccepted{}
  PropRejected{}
  PropMerged{}

type EvSt is Data:
  EvNone{}
  EvActive{}
  EvReversed{}

type TxSt is Data:
  TxNone{}
  TxNR{}
  TxCF{}
  TxVD{}

type LinkSt is Data:
  LinkNone{}
  LinkA{}
  LinkB{}

type CopySt is Data:
  CopyNone{}
  CopyMerged{}
  CopyAccepted{}
  CopyReversed{}

type Verdict is Data:
  VCreate{}
  VMerge{}
  VReview{}
  VAmbiguous{}

type World is Data:
  World{prop: PropSt, ev: EvSt, a: TxSt, b: TxSt, link: LinkSt, copy: CopySt}

type GoEvent is Data:
  ProcessCreate{}
  ProcessMerge{}
  ProcessReview{}
  ProcessAmbiguous{}
  ConfirmA{}
  ConfirmB{}
  RejectA{}
  RejectB{}
  AcceptProposal{}
  RejectProposal{}
  ReopenRejected{}
  MergeA{}
  MergeB{}
  UnmergeA{}
  UnmergeB{}
  Reprocess{}

def prop_of(+w: World) -> PropSt:
  match w:
    case World{prop, ev, a, b, link, copy}:
      prop

def ev_of(+w: World) -> EvSt:
  match w:
    case World{prop, ev, a, b, link, copy}:
      ev

def a_of(+w: World) -> TxSt:
  match w:
    case World{prop, ev, a, b, link, copy}:
      a

def b_of(+w: World) -> TxSt:
  match w:
    case World{prop, ev, a, b, link, copy}:
      b

def link_of(+w: World) -> LinkSt:
  match w:
    case World{prop, ev, a, b, link, copy}:
      link

def copy_of(+w: World) -> CopySt:
  match w:
    case World{prop, ev, a, b, link, copy}:
      copy

def with_prop(+w: World, +v: PropSt) -> World:
  match v:
    case PropNone{}:
      World{PropNone{}, ev_of(w), a_of(w), b_of(w), link_of(w), copy_of(w)}
    case PropPending{}:
      World{PropPending{}, ev_of(w), a_of(w), b_of(w), link_of(w), copy_of(w)}
    case PropReview{}:
      World{PropReview{}, ev_of(w), a_of(w), b_of(w), link_of(w), copy_of(w)}
    case PropAccepted{}:
      World{PropAccepted{}, ev_of(w), a_of(w), b_of(w), link_of(w), copy_of(w)}
    case PropRejected{}:
      World{PropRejected{}, ev_of(w), a_of(w), b_of(w), link_of(w), copy_of(w)}
    case PropMerged{}:
      World{PropMerged{}, ev_of(w), a_of(w), b_of(w), link_of(w), copy_of(w)}

def with_ev(+w: World, +v: EvSt) -> World:
  match v:
    case EvNone{}:
      World{prop_of(w), EvNone{}, a_of(w), b_of(w), link_of(w), copy_of(w)}
    case EvActive{}:
      World{prop_of(w), EvActive{}, a_of(w), b_of(w), link_of(w), copy_of(w)}
    case EvReversed{}:
      World{prop_of(w), EvReversed{}, a_of(w), b_of(w), link_of(w), copy_of(w)}

def with_a(+w: World, +v: TxSt) -> World:
  match v:
    case TxNone{}:
      World{prop_of(w), ev_of(w), TxNone{}, b_of(w), link_of(w), copy_of(w)}
    case TxNR{}:
      World{prop_of(w), ev_of(w), TxNR{}, b_of(w), link_of(w), copy_of(w)}
    case TxCF{}:
      World{prop_of(w), ev_of(w), TxCF{}, b_of(w), link_of(w), copy_of(w)}
    case TxVD{}:
      World{prop_of(w), ev_of(w), TxVD{}, b_of(w), link_of(w), copy_of(w)}

def with_b(+w: World, +v: TxSt) -> World:
  match v:
    case TxNone{}:
      World{prop_of(w), ev_of(w), a_of(w), TxNone{}, link_of(w), copy_of(w)}
    case TxNR{}:
      World{prop_of(w), ev_of(w), a_of(w), TxNR{}, link_of(w), copy_of(w)}
    case TxCF{}:
      World{prop_of(w), ev_of(w), a_of(w), TxCF{}, link_of(w), copy_of(w)}
    case TxVD{}:
      World{prop_of(w), ev_of(w), a_of(w), TxVD{}, link_of(w), copy_of(w)}

def with_link(+w: World, +v: LinkSt) -> World:
  match v:
    case LinkNone{}:
      World{prop_of(w), ev_of(w), a_of(w), b_of(w), LinkNone{}, copy_of(w)}
    case LinkA{}:
      World{prop_of(w), ev_of(w), a_of(w), b_of(w), LinkA{}, copy_of(w)}
    case LinkB{}:
      World{prop_of(w), ev_of(w), a_of(w), b_of(w), LinkB{}, copy_of(w)}

def with_copy(+w: World, +v: CopySt) -> World:
  match v:
    case CopyNone{}:
      World{prop_of(w), ev_of(w), a_of(w), b_of(w), link_of(w), CopyNone{}}
    case CopyMerged{}:
      World{prop_of(w), ev_of(w), a_of(w), b_of(w), link_of(w), CopyMerged{}}
    case CopyAccepted{}:
      World{prop_of(w), ev_of(w), a_of(w), b_of(w), link_of(w), CopyAccepted{}}
    case CopyReversed{}:
      World{prop_of(w), ev_of(w), a_of(w), b_of(w), link_of(w), CopyReversed{}}

def p_none(p: PropSt) -> Bool:
  match p:
    case PropNone{}:
      True{}
    case _:
      False{}

def p_pending(p: PropSt) -> Bool:
  match p:
    case PropPending{}:
      True{}
    case _:
      False{}

def p_review(p: PropSt) -> Bool:
  match p:
    case PropReview{}:
      True{}
    case _:
      False{}

def p_accepted(p: PropSt) -> Bool:
  match p:
    case PropAccepted{}:
      True{}
    case _:
      False{}

def p_rejected(p: PropSt) -> Bool:
  match p:
    case PropRejected{}:
      True{}
    case _:
      False{}

def p_merged(p: PropSt) -> Bool:
  match p:
    case PropMerged{}:
      True{}
    case _:
      False{}

def reviewish(+p: PropSt) -> Bool:
  Bool.or(p_review(p), p_pending(p))

def e_none(e: EvSt) -> Bool:
  match e:
    case EvNone{}:
      True{}
    case _:
      False{}

def e_active(e: EvSt) -> Bool:
  match e:
    case EvActive{}:
      True{}
    case _:
      False{}

def e_reversed(e: EvSt) -> Bool:
  match e:
    case EvReversed{}:
      True{}
    case _:
      False{}

def tx_none(t: TxSt) -> Bool:
  match t:
    case TxNone{}:
      True{}
    case _:
      False{}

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

def tx_live(+t: TxSt) -> Bool:
  Bool.or(tx_cf(t), tx_nr(t))

def l_none(l: LinkSt) -> Bool:
  match l:
    case LinkNone{}:
      True{}
    case _:
      False{}

def l_a(l: LinkSt) -> Bool:
  match l:
    case LinkA{}:
      True{}
    case _:
      False{}

def l_b(l: LinkSt) -> Bool:
  match l:
    case LinkB{}:
      True{}
    case _:
      False{}

def c_none(c: CopySt) -> Bool:
  match c:
    case CopyNone{}:
      True{}
    case _:
      False{}

def c_merged(c: CopySt) -> Bool:
  match c:
    case CopyMerged{}:
      True{}
    case _:
      False{}

def c_accepted(c: CopySt) -> Bool:
  match c:
    case CopyAccepted{}:
      True{}
    case _:
      False{}

def c_reversed(c: CopySt) -> Bool:
  match c:
    case CopyReversed{}:
      True{}
    case _:
      False{}

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def prop_eq(a: PropSt, b: PropSt) -> Bool:
  match a:
    case PropNone{}:
      p_none(b)
    case PropPending{}:
      p_pending(b)
    case PropReview{}:
      p_review(b)
    case PropAccepted{}:
      p_accepted(b)
    case PropRejected{}:
      p_rejected(b)
    case PropMerged{}:
      p_merged(b)

def ev_eq(a: EvSt, b: EvSt) -> Bool:
  match a:
    case EvNone{}:
      e_none(b)
    case EvActive{}:
      e_active(b)
    case EvReversed{}:
      e_reversed(b)

def tx_eq(a: TxSt, b: TxSt) -> Bool:
  match a:
    case TxNone{}:
      tx_none(b)
    case TxNR{}:
      tx_nr(b)
    case TxCF{}:
      tx_cf(b)
    case TxVD{}:
      tx_vd(b)

def link_eq(a: LinkSt, b: LinkSt) -> Bool:
  match a:
    case LinkNone{}:
      l_none(b)
    case LinkA{}:
      l_a(b)
    case LinkB{}:
      l_b(b)

def copy_eq(a: CopySt, b: CopySt) -> Bool:
  match a:
    case CopyNone{}:
      c_none(b)
    case CopyMerged{}:
      c_merged(b)
    case CopyAccepted{}:
      c_accepted(b)
    case CopyReversed{}:
      c_reversed(b)

def world_eq(+x: World, +y: World) -> Bool:
  Bool.and(prop_eq(prop_of(x), prop_of(y)),
    Bool.and(ev_eq(ev_of(x), ev_of(y)),
      Bool.and(tx_eq(a_of(x), a_of(y)),
        Bool.and(tx_eq(b_of(x), b_of(y)),
          Bool.and(link_eq(link_of(x), link_of(y)), copy_eq(copy_of(x), copy_of(y)))))))

def link_mirror(l: LinkSt) -> LinkSt:
  match l:
    case LinkNone{}:
      LinkNone{}
    case LinkA{}:
      LinkB{}
    case LinkB{}:
      LinkA{}

def when(+c: Bool, +yes: World, +no: World) -> World:
  match c:
    case False{}:
      no
    case True{}:
      yes

def mirror(+w: World) -> World:
  when(l_none(link_of(w)),
    w,
    World{prop_of(w), ev_of(w), b_of(w), a_of(w), link_mirror(link_of(w)), copy_of(w)})

def fresh_world() -> World:
  World{PropNone{}, EvNone{}, TxNone{}, TxNone{}, LinkNone{}, CopyNone{}}

def target_prop(+b: TxSt) -> PropSt:
  match b:
    case TxCF{}:
      PropAccepted{}
    case _:
      PropReview{}

def guard_process(+w: World) -> Bool:
  p_none(prop_of(w))

def process(+w: World, +v: Verdict) -> World:
  match v:
    case VCreate{}:
      with_copy(with_link(with_b(with_a(with_ev(with_prop(w, PropAccepted{}), EvActive{}), TxCF{}), TxNone{}), LinkNone{}), CopyNone{})
    case VMerge{}:
      with_copy(with_link(with_b(with_a(with_ev(with_prop(w, PropMerged{}), EvActive{}), TxNone{}), TxCF{}), LinkNone{}), CopyNone{})
    case VReview{}:
      with_copy(with_link(with_b(with_a(with_ev(with_prop(w, PropReview{}), EvActive{}), TxNR{}), TxNone{}), LinkNone{}), CopyNone{})
    case VAmbiguous{}:
      with_copy(with_link(with_b(with_a(with_ev(with_prop(w, PropReview{}), EvActive{}), TxNR{}), TxNone{}), LinkNone{}), CopyNone{})

def guard_confirm_a(+w: World) -> Bool:
  Bool.and(Bool.and(tx_nr(a_of(w)), reviewish(prop_of(w))), e_active(ev_of(w)))

def guard_confirm_b(+w: World) -> Bool:
  Bool.and(Bool.and(tx_nr(b_of(w)), reviewish(prop_of(w))), e_active(ev_of(w)))

def confirm_a(+w: World) -> World:
  when(guard_confirm_a(w),
    with_prop(with_a(w, TxCF{}), PropAccepted{}),
    w)

def confirm_b(+w: World) -> World:
  when(guard_confirm_b(w),
    with_prop(with_b(w, TxCF{}), PropAccepted{}),
    w)

def prefix_confirm_a(+w: World) -> World:
  when(Bool.and(guard_confirm_a(w), c_merged(copy_of(w))),
    with_copy(with_prop(with_a(w, TxCF{}), PropAccepted{}), CopyAccepted{}),
    w)

def prefix_confirm_b(+w: World) -> World:
  when(Bool.and(guard_confirm_b(w), c_merged(copy_of(w))),
    with_copy(with_prop(with_b(w, TxCF{}), PropAccepted{}), CopyAccepted{}),
    w)

def guard_reject_a(+w: World) -> Bool:
  Bool.and(Bool.and(tx_nr(a_of(w)), reviewish(prop_of(w))), Bool.and(e_active(ev_of(w)), Bool.not(l_b(link_of(w)))))

def guard_reject_b(+w: World) -> Bool:
  Bool.and(Bool.and(tx_nr(b_of(w)), reviewish(prop_of(w))), Bool.and(e_active(ev_of(w)), Bool.not(l_a(link_of(w)))))

def reject_a(+w: World) -> World:
  when(guard_reject_a(w),
    with_prop(with_a(w, TxVD{}), PropRejected{}),
    w)

def reject_b(+w: World) -> World:
  when(guard_reject_b(w),
    with_prop(with_b(w, TxVD{}), PropRejected{}),
    w)

def accept_proposal(+w: World) -> World:
  when(Bool.and(Bool.and(p_review(prop_of(w)), tx_none(a_of(w))), Bool.and(tx_none(b_of(w)), Bool.and(l_none(link_of(w)), c_none(copy_of(w))))),
    with_copy(with_link(with_b(with_a(with_ev(with_prop(w, PropAccepted{}), EvActive{}), TxCF{}), TxNone{}), LinkNone{}), CopyNone{}),
    w)

def guard_merge_a(+w: World) -> Bool:
  Bool.and(Bool.and(reviewish(prop_of(w)), tx_nr(a_of(w))), Bool.and(tx_live(b_of(w)), Bool.and(l_none(link_of(w)), e_active(ev_of(w)))))

def guard_merge_b(+w: World) -> Bool:
  Bool.and(Bool.and(reviewish(prop_of(w)), tx_nr(b_of(w))), Bool.and(tx_live(a_of(w)), Bool.and(l_none(link_of(w)), e_active(ev_of(w)))))

def merge_a(+w: World) -> World:
  when(guard_merge_a(w),
    with_copy(with_link(with_a(with_prop(w, target_prop(b_of(w))), TxVD{}), LinkA{}), CopyMerged{}),
    w)

def merge_b(+w: World) -> World:
  when(guard_merge_b(w),
    with_copy(with_link(with_b(with_prop(w, target_prop(a_of(w))), TxVD{}), LinkB{}), CopyMerged{}),
    w)

def guard_unmerge_a(+w: World) -> Bool:
  Bool.and(l_a(link_of(w)), Bool.and(tx_vd(a_of(w)), Bool.and(e_active(ev_of(w)), Bool.or(c_merged(copy_of(w)), c_accepted(copy_of(w))))))

def guard_unmerge_b(+w: World) -> Bool:
  Bool.and(l_b(link_of(w)), Bool.and(tx_vd(b_of(w)), Bool.and(e_active(ev_of(w)), Bool.or(c_merged(copy_of(w)), c_accepted(copy_of(w))))))

def reopened_prop(+w: World) -> PropSt:
  match w:
    case World{prop, ev, a, b, link, copy}:
      match copy:
        case CopyMerged{}:
          PropReview{}
        case _:
          PropAccepted{}

def unmerge_a(+w: World) -> World:
  when(guard_unmerge_a(w),
    with_copy(with_link(with_a(with_prop(w, reopened_prop(w)), TxNR{}), LinkNone{}), CopyReversed{}),
    w)

def unmerge_b(+w: World) -> World:
  when(guard_unmerge_b(w),
    with_copy(with_link(with_b(with_prop(w, reopened_prop(w)), TxNR{}), LinkNone{}), CopyReversed{}),
    w)

def reject_proposal(+w: World) -> World:
  when(Bool.and(Bool.and(p_review(prop_of(w)), tx_none(a_of(w))), Bool.and(tx_none(b_of(w)), l_none(link_of(w)))),
    with_prop(w, PropRejected{}),
    w)

def reopen_rejected(+w: World) -> World:
  when(Bool.and(Bool.and(p_rejected(prop_of(w)), tx_none(a_of(w))), Bool.and(tx_none(b_of(w)), l_none(link_of(w)))),
    with_prop(w, PropReview{}),
    w)

def step_verdict(+w: World, +v: Verdict) -> World:
  when(guard_process(w), process(w, v), w)

def step(+w: World, e: GoEvent) -> World:
  match e:
    case ProcessCreate{}:
      step_verdict(w, VCreate{})
    case ProcessMerge{}:
      step_verdict(w, VMerge{})
    case ProcessReview{}:
      step_verdict(w, VReview{})
    case ProcessAmbiguous{}:
      step_verdict(w, VAmbiguous{})
    case ConfirmA{}:
      confirm_a(w)
    case ConfirmB{}:
      confirm_b(w)
    case RejectA{}:
      reject_a(w)
    case RejectB{}:
      reject_b(w)
    case AcceptProposal{}:
      accept_proposal(w)
    case RejectProposal{}:
      reject_proposal(w)
    case ReopenRejected{}:
      reopen_rejected(w)
    case MergeA{}:
      merge_a(w)
    case MergeB{}:
      merge_b(w)
    case UnmergeA{}:
      unmerge_a(w)
    case UnmergeB{}:
      unmerge_b(w)
    case Reprocess{}:
      w

def applies(+w: World, e: GoEvent) -> Bool:
  match e:
    case ProcessCreate{}:
      guard_process(w)
    case ProcessMerge{}:
      guard_process(w)
    case ProcessReview{}:
      guard_process(w)
    case ProcessAmbiguous{}:
      guard_process(w)
    case ConfirmA{}:
      guard_confirm_a(w)
    case ConfirmB{}:
      guard_confirm_b(w)
    case RejectA{}:
      guard_reject_a(w)
    case RejectB{}:
      guard_reject_b(w)
    case AcceptProposal{}:
      Bool.and(p_review(prop_of(w)), Bool.and(tx_none(a_of(w)), tx_none(b_of(w))))
    case RejectProposal{}:
      Bool.and(p_review(prop_of(w)), Bool.and(tx_none(a_of(w)), tx_none(b_of(w))))
    case ReopenRejected{}:
      Bool.and(p_rejected(prop_of(w)), Bool.and(tx_none(a_of(w)), tx_none(b_of(w))))
    case MergeA{}:
      guard_merge_a(w)
    case MergeB{}:
      guard_merge_b(w)
    case UnmergeA{}:
      guard_unmerge_a(w)
    case UnmergeB{}:
      guard_unmerge_b(w)
    case Reprocess{}:
      True{}

def run(es: List<&2, GoEvent>, +w: World) -> World:
  match es:
    case Nil{}:
      w
    case Con{e, rest}:
      run(rest, step(w, e))

def target_confirm(+w: World) -> World:
  when(l_a(link_of(w)),
    confirm_b(w),
    when(l_b(link_of(w)), confirm_a(w), w))

def target_reject(+w: World) -> World:
  when(l_a(link_of(w)),
    reject_b(w),
    when(l_b(link_of(w)), reject_a(w), w))

def target_unmerge(+w: World) -> World:
  when(l_a(link_of(w)),
    unmerge_a(w),
    when(l_b(link_of(w)), unmerge_b(w), w))

def law_none_flat(+w: World) -> Bool:
  implies(p_none(prop_of(w)),
    Bool.and(e_none(ev_of(w)),
      Bool.and(tx_none(a_of(w)),
        Bool.and(tx_none(b_of(w)),
          Bool.and(l_none(link_of(w)), c_none(copy_of(w)))))))

def law_evidence_tracks(+w: World) -> Bool:
  implies(Bool.or(p_accepted(prop_of(w)), p_merged(prop_of(w))), e_active(ev_of(w)))

def law_accepted_has_transaction(+w: World) -> Bool:
  implies(p_accepted(prop_of(w)), Bool.not(Bool.and(tx_none(a_of(w)), tx_none(b_of(w)))))

def law_rejected_not_merged(+w: World) -> Bool:
  implies(p_rejected(prop_of(w)), Bool.and(l_none(link_of(w)), Bool.not(Bool.or(c_merged(copy_of(w)), c_accepted(copy_of(w))))))

def law_merged_shape(+w: World) -> Bool:
  implies(p_merged(prop_of(w)),
    Bool.and(l_none(link_of(w)),
      Bool.and(tx_none(a_of(w)),
        Bool.and(tx_cf(b_of(w)), c_none(copy_of(w))))))

def law_link_implies_merged(+w: World) -> Bool:
  implies(Bool.not(l_none(link_of(w))), c_merged(copy_of(w)))

def law_copy_needs_link(+w: World) -> Bool:
  implies(Bool.or(c_merged(copy_of(w)), c_accepted(copy_of(w))), Bool.not(l_none(link_of(w))))

def law_copy_reversed_unlinked(+w: World) -> Bool:
  implies(c_reversed(copy_of(w)), l_none(link_of(w)))

def law_review_target_waits(+w: World) -> Bool:
  implies(reviewish(prop_of(w)),
    Bool.and(implies(l_a(link_of(w)), tx_nr(b_of(w))),
      implies(l_b(link_of(w)), tx_nr(a_of(w)))))

def law_merge_one_live(+w: World) -> Bool:
  Bool.and(implies(l_a(link_of(w)), Bool.and(Bool.not(tx_live(a_of(w))), tx_live(b_of(w)))),
    implies(l_b(link_of(w)), Bool.and(Bool.not(tx_live(b_of(w))), tx_live(a_of(w)))))

def law_one_live_per_merge(+w: World) -> Bool:
  implies(Bool.not(l_none(link_of(w))), Bool.not(Bool.and(tx_live(a_of(w)), tx_live(b_of(w)))))

def law_target_actions_keep_source(+w: World) -> Bool:
  implies(c_merged(copy_of(w)),
    Bool.and(c_merged(copy_of(target_confirm(w))), c_merged(copy_of(target_reject(w)))))

def law_unmerge_reopens_source(+w: World) -> Bool:
  implies(Bool.and(c_merged(copy_of(w)), Bool.or(guard_unmerge_a(w), guard_unmerge_b(w))),
    Bool.and(c_reversed(copy_of(target_unmerge(target_confirm(w)))),
      p_review(prop_of(target_unmerge(target_confirm(w))))))

def inv(+w: World) -> Bool:
  Bool.and(law_none_flat(w),
    Bool.and(law_evidence_tracks(w),
      Bool.and(law_accepted_has_transaction(w),
        Bool.and(law_rejected_not_merged(w),
          Bool.and(law_merged_shape(w),
            Bool.and(law_link_implies_merged(w),
              Bool.and(law_copy_needs_link(w),
                Bool.and(law_copy_reversed_unlinked(w),
                  Bool.and(law_review_target_waits(w), law_merge_one_live(w))))))))))

def verdict_shape(+w: World, +v: Verdict) -> Bool:
  match v:
    case VCreate{}:
      Bool.and(p_accepted(prop_of(w)), Bool.and(tx_cf(a_of(w)), e_active(ev_of(w))))
    case VMerge{}:
      Bool.and(p_merged(prop_of(w)),
        Bool.and(tx_none(a_of(w)), Bool.and(tx_cf(b_of(w)), l_none(link_of(w)))))
    case VReview{}:
      Bool.and(p_review(prop_of(w)), tx_nr(a_of(w)))
    case VAmbiguous{}:
      Bool.and(p_review(prop_of(w)), tx_nr(a_of(w)))

def verdict_ok(+w: World, +v: Verdict) -> Bool:
  implies(guard_process(w), verdict_shape(step_verdict(w, v), v))

def all_verdicts_ok(+w: World) -> Bool:
  Bool.and(verdict_ok(w, VCreate{}),
    Bool.and(verdict_ok(w, VMerge{}),
      Bool.and(verdict_ok(w, VReview{}), verdict_ok(w, VAmbiguous{}))))

def process_idempotent(+w: World, +v: Verdict) -> Bool:
  world_eq(step_verdict(step_verdict(w, v), v), step_verdict(w, v))

def all_idempotent_ok(+w: World) -> Bool:
  Bool.and(process_idempotent(w, VCreate{}),
    Bool.and(process_idempotent(w, VMerge{}),
      Bool.and(process_idempotent(w, VReview{}), process_idempotent(w, VAmbiguous{}))))

def law_mirror(+w: World) -> Bool:
  implies(inv(w), inv(mirror(w)))

def law_ok(+w: World, +e: GoEvent) -> Bool:
  implies(inv(w), inv(step(w, e)))

def all_events_ok(+w: World) -> Bool:
  Bool.and(law_ok(w, ProcessCreate{}),
    Bool.and(law_ok(w, ProcessMerge{}),
    Bool.and(law_ok(w, ProcessReview{}),
    Bool.and(law_ok(w, ProcessAmbiguous{}),
    Bool.and(law_ok(w, ConfirmA{}),
    Bool.and(law_ok(w, ConfirmB{}),
    Bool.and(law_ok(w, RejectA{}),
    Bool.and(law_ok(w, RejectB{}),
    Bool.and(law_ok(w, AcceptProposal{}),
    Bool.and(law_ok(w, RejectProposal{}),
    Bool.and(law_ok(w, ReopenRejected{}),
    Bool.and(law_ok(w, MergeA{}),
    Bool.and(law_ok(w, MergeB{}),
    Bool.and(law_ok(w, UnmergeA{}),
    Bool.and(law_ok(w, UnmergeB{}),
    law_ok(w, Reprocess{}))))))))))))))))
