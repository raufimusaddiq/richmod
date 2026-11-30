import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const bools = ["False{}", "True{}"];
const srcValues = ["M.SRecv{}", "M.SProc{}", "M.SDone{}", "M.SReview{}", "M.SIgnore{}", "M.SFail{}"];
const docValues = ["M.DRecv{}", "M.DClass{}", "M.DExtr{}", "M.DReview{}", "M.DFail{}"];
const factsValues = [];
for (const p of bools) for (const a of bools) for (const r of bools) {
  factsValues.push(`M.Facts{${p}, ${a}, ${r}}`);
}

function brute(params, depth) {
  if (params.length === 0) {
    emit(depth, "{==}");
    return;
  }
  const [current] = params;
  const name = current[0];
  const values = current[1];
  const rest = params.slice(1);
  emit(depth, `match ${name}:`);
  for (const value of values) {
    emit(depth + 1, `case ${value}:`);
    brute(rest, depth + 2);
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

proof("review_iff_pending", [["src", srcValues], ["f", factsValues]]);
proof("refresh_settles", [["src", srcValues], ["f", factsValues]]);
proof("accepted_settles", [["src", srcValues], ["f", factsValues]]);
proof("failed_sticky_settled", [["src", srcValues], ["f", factsValues]]);
proof("ignored_sticky_settled", [["src", srcValues], ["f", factsValues]]);
proof("source_refresh_idempotent", [["src", srcValues], ["f", factsValues]]);
proof("document_refresh_idempotent", [["doc", docValues], ["f", factsValues]]);
proof("document_extracted_iff_filtered_and_open", [["doc", docValues], ["f", factsValues]]);
proof("extracted_document_is_not_review_source", [["src", srcValues], ["doc", docValues], ["f", factsValues]]);

for (const name of [
  "failed_source_turns_ignored_when_rejected",
  "failed_source_turns_review_when_pending",
  "extracted_document_can_hide_ignored_source",
  "accepted_wins_over_rejected",
]) {
  out.push(`def L.${name}():\n  {==}\n`);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
