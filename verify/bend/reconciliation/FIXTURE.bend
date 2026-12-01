import Base
import ./MODEL.bend as M

def props(p: M.PropSt) -> String:
  match p:
    case M.PropNone{}:
      "-"
    case M.PropPending{}:
      "p"
    case M.PropReview{}:
      "R"
    case M.PropAccepted{}:
      "C"
    case M.PropRejected{}:
      "X"
    case M.PropMerged{}:
      "M"

def evs(e: M.EvSt) -> String:
  match e:
    case M.EvNone{}:
      "-"
    case M.EvActive{}:
      "A"
    case M.EvReversed{}:
      "r"

def txs(t: M.TxSt) -> String:
  match t:
    case M.TxNone{}:
      "-"
    case M.TxNR{}:
      "R"
    case M.TxCF{}:
      "C"
    case M.TxVD{}:
      "V"

def links(l: M.LinkSt) -> String:
  match l:
    case M.LinkNone{}:
      "-"
    case M.LinkA{}:
      "A"
    case M.LinkB{}:
      "B"

def copies(c: M.CopySt) -> String:
  match c:
    case M.CopyNone{}:
      "-"
    case M.CopyMerged{}:
      "M"
    case M.CopyAccepted{}:
      "C"
    case M.CopyReversed{}:
      "r"

def snap(+w: M.World) -> String:
  props(M.prop_of(w)) ++ evs(M.ev_of(w)) ++ txs(M.a_of(w)) ++ txs(M.b_of(w)) ++ links(M.link_of(w)) ++ copies(M.copy_of(w))

def evname(e: M.GoEvent) -> String:
  match e:
    case M.ProcessCreate{}:
      "processCreate"
    case M.ProcessMerge{}:
      "processMerge"
    case M.ProcessReview{}:
      "processReview"
    case M.ProcessAmbiguous{}:
      "processAmbiguous"
    case M.ConfirmA{}:
      "confirmA"
    case M.ConfirmB{}:
      "confirmB"
    case M.RejectA{}:
      "rejectA"
    case M.RejectB{}:
      "rejectB"
    case M.AcceptProposal{}:
      "accept"
    case M.RejectProposal{}:
      "rejectProposal"
    case M.ReopenRejected{}:
      "reopen"
    case M.MergeA{}:
      "mergeA"
    case M.MergeB{}:
      "mergeB"
    case M.UnmergeA{}:
      "unmergeA"
    case M.UnmergeB{}:
      "unmergeB"
    case M.Reprocess{}:
      "reprocess"

def outcomes(es: List<&2, M.GoEvent>, +w: M.World) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      evname(e) ++ "=" ++ snap(M.step(w, e)) ++ " " ++ outcomes(rest, w)

def events() -> List<&2, M.GoEvent>:
  [M.ProcessCreate{}, M.ProcessMerge{}, M.ProcessReview{}, M.ProcessAmbiguous{}, M.ConfirmA{}, M.ConfirmB{}, M.RejectA{}, M.RejectB{}, M.AcceptProposal{}, M.RejectProposal{}, M.ReopenRejected{}, M.MergeA{}, M.MergeB{}, M.UnmergeA{}, M.UnmergeB{}, M.Reprocess{}]

def row(name: String, +w: M.World) -> String:
  name ++ " " ++ snap(w) ++ " | " ++ outcomes(events(), w) ++ "\n"

def world_fresh() -> M.World:
  M.World{M.PropNone{}, M.EvNone{}, M.TxNone{}, M.TxNone{}, M.LinkNone{}, M.CopyNone{}}

def world_created() -> M.World:
  M.World{M.PropAccepted{}, M.EvActive{}, M.TxCF{}, M.TxNone{}, M.LinkNone{}, M.CopyNone{}}

def world_review() -> M.World:
  M.World{M.PropReview{}, M.EvActive{}, M.TxNR{}, M.TxNone{}, M.LinkNone{}, M.CopyNone{}}

def world_review_b() -> M.World:
  M.World{M.PropReview{}, M.EvActive{}, M.TxNone{}, M.TxNR{}, M.LinkNone{}, M.CopyNone{}}

def world_proposal_only() -> M.World:
  M.World{M.PropReview{}, M.EvNone{}, M.TxNone{}, M.TxNone{}, M.LinkNone{}, M.CopyNone{}}

def world_rejected_proposal() -> M.World:
  M.World{M.PropRejected{}, M.EvNone{}, M.TxNone{}, M.TxNone{}, M.LinkNone{}, M.CopyNone{}}

def world_rejected_tx() -> M.World:
  M.World{M.PropRejected{}, M.EvActive{}, M.TxVD{}, M.TxNone{}, M.LinkNone{}, M.CopyNone{}}

def world_merged_link() -> M.World:
  M.World{M.PropMerged{}, M.EvActive{}, M.TxNone{}, M.TxCF{}, M.LinkNone{}, M.CopyNone{}}

def world_pre_merge_a() -> M.World:
  M.World{M.PropReview{}, M.EvActive{}, M.TxNR{}, M.TxCF{}, M.LinkNone{}, M.CopyNone{}}

def world_pre_merge_b() -> M.World:
  M.World{M.PropReview{}, M.EvActive{}, M.TxCF{}, M.TxNR{}, M.LinkNone{}, M.CopyNone{}}

def world_pre_merge_nr_a() -> M.World:
  M.World{M.PropReview{}, M.EvActive{}, M.TxNR{}, M.TxNR{}, M.LinkNone{}, M.CopyNone{}}

def world_merge_a() -> M.World:
  M.World{M.PropAccepted{}, M.EvActive{}, M.TxVD{}, M.TxCF{}, M.LinkA{}, M.CopyMerged{}}

def world_merge_b() -> M.World:
  M.World{M.PropAccepted{}, M.EvActive{}, M.TxCF{}, M.TxVD{}, M.LinkB{}, M.CopyMerged{}}

def world_merge_nr_a() -> M.World:
  M.World{M.PropReview{}, M.EvActive{}, M.TxVD{}, M.TxNR{}, M.LinkA{}, M.CopyMerged{}}

def world_merge_nr_a_confirmed() -> M.World:
  M.World{M.PropAccepted{}, M.EvActive{}, M.TxVD{}, M.TxCF{}, M.LinkA{}, M.CopyMerged{}}

def world_merge_nr_a_flipped() -> M.World:
  M.World{M.PropAccepted{}, M.EvActive{}, M.TxVD{}, M.TxCF{}, M.LinkA{}, M.CopyAccepted{}}

def world_unmerged_a() -> M.World:
  M.World{M.PropReview{}, M.EvActive{}, M.TxNR{}, M.TxCF{}, M.LinkNone{}, M.CopyReversed{}}

def worlds() -> String:
  row("fresh", world_fresh())
    ++ row("created", world_created())
    ++ row("review", world_review())
    ++ row("review_b", world_review_b())
    ++ row("proposal_only", world_proposal_only())
    ++ row("rejected_proposal", world_rejected_proposal())
    ++ row("rejected_tx", world_rejected_tx())
    ++ row("merged_link", world_merged_link())
    ++ row("pre_merge_a", world_pre_merge_a())
    ++ row("pre_merge_b", world_pre_merge_b())
    ++ row("pre_merge_nr_a", world_pre_merge_nr_a())
    ++ row("merge_a", world_merge_a())
    ++ row("merge_b", world_merge_b())
    ++ row("merge_nr_a", world_merge_nr_a())
    ++ row("merge_nr_a_confirmed", world_merge_nr_a_confirmed())
    ++ row("merge_nr_a_flipped", world_merge_nr_a_flipped())
    ++ row("unmerged_a", world_unmerged_a())

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(worlds())
