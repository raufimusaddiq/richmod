import Base
import ./MODEL.bend as M
import ./FIXTURE.bend as F

def steps(es: List<&2, M.GoEvent>, +w: M.World) -> String:
  match es:
    case Nil{}:
      ""
    case Con{+e, rest}:
      " " ++ F.evname(e) ++ ">" ++ F.snap(M.step(w, e)) ++ steps(rest, M.step(w, e))

def line(id: String, +pre: M.World, es: List<&2, M.GoEvent>) -> String:
  id ++ " " ++ F.snap(pre) ++ steps(es, pre) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("seq_merge_unmerge_confirm", F.world_pre_merge_a(), [M.MergeA{}, M.UnmergeA{}, M.ConfirmA{}]))
    IO.print(line("seq_merge_unmerge_reject", F.world_pre_merge_a(), [M.MergeA{}, M.UnmergeA{}, M.RejectA{}]))
    IO.print(line("seq_merge_unmerge_remerge", F.world_pre_merge_a(), [M.MergeA{}, M.UnmergeA{}, M.MergeA{}]))
    IO.print(line("seq_mergeb_unmergeb_confirmb", F.world_pre_merge_b(), [M.MergeB{}, M.UnmergeB{}, M.ConfirmB{}]))
    IO.print(line("seq_mergeb_unmergeb_rejectb", F.world_pre_merge_b(), [M.MergeB{}, M.UnmergeB{}, M.RejectB{}]))
    IO.print(line("seq_proposal_reopen_accept", F.world_rejected_proposal(), [M.ReopenRejected{}, M.AcceptProposal{}]))
    IO.print(line("seq_create_noops", F.world_created(), [M.ProcessCreate{}, M.MergeA{}, M.Reprocess{}, M.ConfirmA{}]))
    IO.print(line("seq_review_confirm_noopmerge", F.world_review(), [M.ConfirmA{}, M.MergeA{}, M.RejectA{}]))
    IO.print(line("seq_mergeb_remerge", F.world_pre_merge_b(), [M.MergeB{}, M.UnmergeB{}, M.MergeB{}]))
    IO.print(line("seq_nr_target_merge_confirm_unmerge", F.world_pre_merge_nr_a(), [M.MergeA{}, M.ConfirmB{}, M.UnmergeA{}]))
    IO.print(line("seq_flipped_merge_unmerge", F.world_merge_nr_a_flipped(), [M.UnmergeA{}]))
    IO.print(line("seq_confirmed_merge_unmerge", F.world_merge_nr_a_confirmed(), [M.UnmergeA{}]))
