import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const xs = ["M.XP{}", "M.XR{}", "M.XA{}", "M.XI{}"];
const ws = ["M.WN{}", "M.WP{}", "M.WC{}", "M.WA{}", "M.WD{}"];
const its = ["M.In{}", "M.If{}", "M.Itx{}", "M.Iw{}"];
const events = [
  "M.EvWorkerReview{}",
  "M.EvWorkerWealth{}",
  "M.EvTrxReview{}",
  "M.EvAutoApply{}",
  "M.EvWorkerIgnore{}",
  "M.EvResolveEntities{}",
  "M.EvReviewIgnore{}",
  "M.EvWealthApplyUI{}",
  "M.EvWealthResolve{}",
  "M.EvWealthDismiss{}",
  "M.EvTrxApply{}",
  "M.EvTrxIgnore{}",
  "M.EvReopenW{}",
  "M.EvReopenF{}",
];
const closeEvents = events.filter((e) => !e.includes("Reopen"));
const reopenEvents = ["M.EvReopenW{}", "M.EvReopenF{}"];

const states = [];
for (const x of xs) for (const w of ws) for (const i of its) {
  states.push(`M.St{${x}, ${w}, ${i}}`);
}

function brute(params, depth) {
  if (params.length === 0) {
    emit(depth, "{==}");
    return;
  }
  const [name, values] = params[0];
  emit(depth, `match ${name}:`);
  for (const value of values) {
    emit(depth + 1, `case ${value}:`);
    brute(params.slice(1), depth + 2);
  }
}

function proof(name, params) {
  out.push(`def L.${name}(${params.map((p) => p[0]).join(", ")}):`);
  brute(params, 1);
  out.push("");
}

out.push(`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L
`);

proof("invariant_preserved", [["e", events], ["s", states]]);
proof("absorbing_except_reopen", [["e", events], ["s", states]]);
proof("dismiss_leaves_applied", [["s", states]]);
proof("autoapply_leaves_dismissed_wealth", [["s", states]]);
proof("ignore_requires_review", [["e", events], ["s", states]]);
proof("review_has_live_item", [["s", states]]);
proof("reopen_returns_to_review", [["e", events], ["s", states]]);
proof("dismissed_wealth_is_never_applied", [["e", events], ["s", states]]);
proof("review_resolution_returns_pending", [["s", states]]);
proof("wealth_apply_needs_wealth_row", [["s", states]]);
proof("wealth_apply_never_rewrites_terminal", [["s", states]]);
proof("trx_apply_never_rewrites_terminal", [["s", states]]);
proof("unguarded_wealth_apply_rewrites_terminal", [["s", states]]);

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
