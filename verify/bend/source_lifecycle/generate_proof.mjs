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
const eventValues = ["M.EvClassify{}", "M.EvAcceptEvidence{}", "M.EvRejectProposal{}", "M.EvOpenReview{}", "M.EvResolveReview{}", "M.EvIgnoreDocument{}", "M.EvFail{}", "M.EvIgnoreFailed{}", "M.EvQueueDrained{}"];
const lifeValues = [];
for (const src of srcValues) for (const doc of docValues) for (const f of factsValues) {
  lifeValues.push(`M.Life{${src}, ${doc}, ${f}}`);
}
const albumValues = ["M.A0{}", "M.A1{}", "M.A2{}", "M.A3{}", "M.A4{}", "M.A5{}", "M.A6{}", "M.A7{}", "M.A8{}", "M.A9{}", "M.A10{}", "M.AOver{}"];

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
proof("failed_sticky", [["src", srcValues], ["f", factsValues]]);
proof("ignored_sticky_settled", [["src", srcValues], ["f", factsValues]]);
proof("source_refresh_idempotent", [["src", srcValues], ["f", factsValues]]);
proof("document_refresh_idempotent", [["doc", docValues], ["f", factsValues]]);
proof("document_extracted_iff_filtered_and_open", [["doc", docValues], ["f", factsValues]]);
proof("extracted_document_is_not_review_source", [["src", srcValues], ["doc", docValues], ["f", factsValues]]);
proof("ignored_source_not_review_document", [["src", srcValues], ["doc", docValues], ["f", factsValues]]);
proof("fail_event_requires_no_facts", [["f", factsValues]]);
proof("failed_stays_under_auto_events", [["e", eventValues], ["l", lifeValues]]);
proof("queue_drained_settles", [["l", lifeValues]]);
proof("album_ignores_at_limit", [["a", albumValues]]);
proof("album_under_limit_is_added", [["a", albumValues]]);
proof("album_ignored_never_records", [["a", albumValues]]);

for (const name of [
  "failed_source_stays_failed_when_rejected",
  "failed_source_stays_failed_when_pending",
  "failed_source_revives_on_accepted",
  "ignored_source_may_keep_extracted_document",
  "accepted_wins_over_rejected",
]) {
  out.push(`def L.${name}():\n  {==}\n`);
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
