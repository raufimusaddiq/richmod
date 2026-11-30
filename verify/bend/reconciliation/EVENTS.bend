import Base
import ./MODEL.bend as M
import ./FIXTURE.bend as F

def line(name: String, +w: M.World, +e: M.GoEvent) -> String:
  name ++ " " ++ F.snap(w) ++ " " ++ F.snap(M.step(w, e)) ++ "\n"

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(line("processCreate", F.world_fresh(), M.ProcessCreate{}))
    IO.print(line("processMerge", F.world_fresh(), M.ProcessMerge{}))
    IO.print(line("processReview", F.world_fresh(), M.ProcessReview{}))
    IO.print(line("processAmbiguous", F.world_fresh(), M.ProcessAmbiguous{}))
    IO.print(line("confirmA", F.world_review(), M.ConfirmA{}))
    IO.print(line("confirmB", F.world_review_b(), M.ConfirmB{}))
    IO.print(line("rejectA", F.world_review(), M.RejectA{}))
    IO.print(line("rejectB", F.world_review_b(), M.RejectB{}))
    IO.print(line("accept", F.world_proposal_only(), M.AcceptProposal{}))
    IO.print(line("rejectProposal", F.world_proposal_only(), M.RejectProposal{}))
    IO.print(line("reopen", F.world_rejected_proposal(), M.ReopenRejected{}))
    IO.print(line("mergeA", F.world_pre_merge_a(), M.MergeA{}))
    IO.print(line("mergeB", F.world_pre_merge_b(), M.MergeB{}))
    IO.print(line("mergeNrA", F.world_pre_merge_nr_a(), M.MergeA{}))
    IO.print(line("confirmNrTarget", F.world_merge_nr_a(), M.ConfirmB{}))
    IO.print(line("rejectNrTarget", F.world_merge_nr_a(), M.RejectB{}))
    IO.print(line("unmergeA", F.world_merge_a(), M.UnmergeA{}))
    IO.print(line("unmergeB", F.world_merge_b(), M.UnmergeB{}))
    IO.print(line("reprocess", F.world_review(), M.Reprocess{}))
    IO.print(line("noop_confirmA", F.world_created(), M.ConfirmA{}))
    IO.print(line("noop_mergeA", F.world_fresh(), M.MergeA{}))
    IO.print(line("noop_unmergeA", F.world_fresh(), M.UnmergeA{}))
    IO.print(line("noop_processCreate", F.world_created(), M.ProcessCreate{}))
    IO.print(line("noop_accept", F.world_created(), M.AcceptProposal{}))
    IO.print(line("noop_reopen", F.world_proposal_only(), M.ReopenRejected{}))
    IO.print(line("noop_unmergeFlipped", F.world_merge_nr_a_flipped(), M.UnmergeA{}))
