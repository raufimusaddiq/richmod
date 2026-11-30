import Base
import ./MODEL.bend as M
import ./FIXTURE.bend as F

def show_bool(b: Bool) -> String:
  match b:
    case False{}:
      "false"
    case True{}:
      "true"

def implies(a: Bool, b: Bool) -> Bool:
  Bool.or(Bool.not(a), b)

def prefix_target_confirm(+w: M.World) -> M.World:
  M.when(M.l_a(M.link_of(w)),
    M.prefix_confirm_b(w),
    M.when(M.l_b(M.link_of(w)), M.prefix_confirm_a(w), w))

def prefix_keeps_source(+w: M.World) -> Bool:
  implies(M.c_merged(M.copy_of(w)), M.c_merged(M.copy_of(prefix_target_confirm(w))))

def prefix_unmerge_reopens(+w: M.World) -> Bool:
  implies(Bool.and(M.c_merged(M.copy_of(w)), Bool.or(M.guard_unmerge_a(w), M.guard_unmerge_b(w))),
    Bool.and(M.c_reversed(M.copy_of(M.target_unmerge(prefix_target_confirm(w)))),
      M.p_review(M.prop_of(M.target_unmerge(prefix_target_confirm(w))))))

def case_line(name: String, +w: M.World) -> String:
  name ++ ": before=" ++ F.snap(w) ++ " confirm_fixed=" ++ F.snap(M.target_confirm(w)) ++ " confirm_prefix=" ++ F.snap(prefix_target_confirm(w)) ++ " unmerge_after_prefix=" ++ F.snap(M.target_unmerge(prefix_target_confirm(w))) ++ " prefix_keeps_source=" ++ show_bool(prefix_keeps_source(w)) ++ " prefix_unmerge_reopens=" ++ show_bool(prefix_unmerge_reopens(w)) ++ " fixed_keeps_source=" ++ show_bool(M.law_target_actions_keep_source(w)) ++ " fixed_unmerge_reopens=" ++ show_bool(M.law_unmerge_reopens_source(w)) ++ "\n"

def report() -> String:
  case_line("confirmed_merge_target", F.world_merge_a())
    ++ case_line("needs_review_merge_target", F.world_merge_nr_a())
    ++ case_line("needs_review_target_after_prefix", F.world_merge_nr_a_flipped())
    ++ case_line("needs_review_merge_target_b_side", M.mirror(F.world_merge_nr_a()))

def main() -> IO(Unit):
  do IO<Unit>:
    IO.print(report())
