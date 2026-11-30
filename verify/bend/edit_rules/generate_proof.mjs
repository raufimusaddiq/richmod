import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const emit = (depth, text) => out.push("  ".repeat(depth) + text);

const go = (depth, dims) => {
  if (dims.length === 0) {
    emit(depth, "{==}");
    return;
  }
  const [name, values] = dims[0];
  emit(depth, `match ${name}:`);
  for (const value of values) {
    emit(depth + 1, `case ${value}:`);
    go(depth + 2, dims.slice(1));
  }
};

const ST = ["M.StConfirmed{}", "M.StReview{}", "M.StVoided{}"];
const KIND = ["M.KKIncome{}", "M.KKExpense{}", "M.KKTransfer{}", "M.KKRefund{}", "M.KKUnclassified{}"];
const AMTS = ["M.Am5{}", "M.Am9{}"];
const DAYS = ["M.DvToday{}", "M.DvYesterday{}"];
const DESCS = ["M.DeA{}", "M.DeB{}"];
const MERS = ["M.MeA{}", "M.MeB{}"];
const CATS = ["M.CaA{}", "M.CaB{}"];
const ACCTS = ["M.AcA{}", "M.AcB{}"];
const CPS = ["M.CpA{}", "M.CpB{}"];
const AGO = ["M.Ag401{}", "M.Ag400{}", "M.Ag399{}", "M.Ag2{}", "M.Ag1{}", "M.Ag0{}"];
const FLAGS = ["M.FNo{}", "M.FYes{}"];
const LOCKS = ["M.LFree{}", "M.LLocked{}"];
const VERS = ["M.V0{}", "M.VStale{}"];
const AUDS = ["M.C0{}", "M.C1{}", "M.C2{}"];
const CREATED = ["M.C0{}", "M.C1{}", "M.C2{}"];
const TOKS = ["M.T0{}"];

const TX = [
  ["st", ST],
  ["kind", KIND],
  ["wealth", FLAGS],
  ["salary", FLAGS],
  ["merge", FLAGS],
  ["ev", ["M.EvHand{}", "M.EvForeign{}"]],
];

const EVENTS = [
  { pattern: "M.EAmount{n, t}", fields: [["amt", AMTS], ["cp", CPS], ["ver", VERS]], payload: [["n", AMTS], ["t", TOKS]] },
  { pattern: "M.EDate{d, t}", fields: [["day", DAYS], ["cp", CPS], ["ver", VERS]], payload: [["d", DAYS], ["t", TOKS]] },
  { pattern: "M.EDesc{d, t}", fields: [["desc", DESCS], ["cp", CPS], ["ver", VERS]], payload: [["d", DESCS], ["t", TOKS]] },
  { pattern: "M.EMerchant{m, t}", fields: [["mer", MERS], ["cp", CPS], ["ver", VERS]], payload: [["m", MERS], ["t", TOKS]] },
  { pattern: "M.ECategory{c, t}", fields: [["cat", CATS], ["cp", CPS], ["ver", VERS]], payload: [["c", CATS], ["t", TOKS]] },
  { pattern: "M.EAccount{a, t}", fields: [["acct", ACCTS], ["cp", CPS], ["ver", VERS]], payload: [["a", ACCTS], ["t", TOKS]] },
];

out.push(`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L
`);

for (const name of [
  "lock_total",
  "editable_iff_all_ok",
  "not_confirmed_wins",
  "transfer_or_wealth_wins",
  "type_wins_over_salary",
  "salary_wins_over_merge",
  "merge_wins_over_source",
  "source_is_last",
]) {
  out.push(`def L.${name}(t):`);
  emit(1, "match t:");
  emit(2, "case M.Tx{st, kind, wealth, salary, merge, ev}:");
  go(3, TX);
  out.push("");
}

for (const name of [
  "web_matches_domain",
  "ubah_matches_domain",
  "assistant_matches_domain",
  "deadline_refusal_exact",
]) {
  out.push(`def L.${name}(a, f):`);
  go(1, [["a", AGO], ["f", FLAGS]]);
  out.push("");
}

function triple(depth, then) {
  emit(depth, "match st:");
  for (const stv of ST) {
    emit(depth + 1, `case ${stv}:`);
    emit(depth + 2, "match kind:");
    for (const kv of KIND) {
      emit(depth + 3, `case ${kv}:`);
      emit(depth + 4, "match lock:");
      for (const lv of LOCKS) {
        emit(depth + 5, `case ${lv}:`);
        then(depth + 6);
      }
    }
  }
}

function factsThen(depth, then) {
  emit(depth, "match f:");
  emit(depth + 1, "case M.Facts{amt, day, desc, mer, cat, acct, cp}:");
  then(depth + 2);
}

function editLaw(name, extra) {
  out.push(`def L.${name}(e, w):`);
  emit(1, "match e:");
  for (const ev of EVENTS) {
    emit(2, `case ${ev.pattern}:`);
    const afterPayload = (depth) => {
      emit(depth, "match w:");
      emit(depth + 1, "case M.World{tx, ver, audits, created}:");
      emit(depth + 2, "match tx:");
      emit(depth + 3, "case M.Wtx{st, kind, lock, f}:");
      triple(depth + 4, (d2) =>
        factsThen(d2, (d3) => go(d3, [...ev.fields, ...extra(ev)])),
      );
    };
    const rec = (depth, rest) => {
      if (rest.length === 0) {
        afterPayload(depth);
        return;
      }
      const [n, v] = rest[0];
      emit(depth, `match ${n}:`);
      for (const value of v) {
        emit(depth + 1, `case ${value}:`);
        rec(depth + 2, rest.slice(1));
      }
    };
    rec(3, ev.payload);
  }
  out.push("");
}

const noExtra = () => [];
const withAudits = () => [["audits", AUDS]];
const withCreated = () => [["created", CREATED]];

editLaw("edit_preserves_status", noExtra);
editLaw("edit_preserves_transaction_count", withCreated);
editLaw("write_bumps_version", noExtra);
editLaw("stale_second_loses", noExtra);
editLaw("refused_keeps_version", noExtra);
editLaw("refused_keeps_audits", withAudits);
editLaw("write_adds_one_audit", withAudits);
editLaw("noop_writes_nothing", withAudits);
editLaw("edit_never_rewrites_counterparty", noExtra);
editLaw("merchant_rename_sets_name", noExtra);

function worldLaw(name, extraNames, extraValues, factField) {
  out.push(`def L.${name}(w, ${extraNames.join(", ")}):`);
  emit(1, "match w:");
  emit(2, "case M.World{tx, ver, audits, created}:");
  emit(3, "match tx:");
  emit(4, "case M.Wtx{st, kind, lock, f}:");
  triple(5, (d2) =>
    factsThen(d2, (d3) =>
      go(d3, [factField, ["ver", VERS], ...extraValues]),
    ),
  );
  out.push("");
}

worldLaw("noop_keeps_amount", ["n", "t"], [["n", AMTS], ["t", TOKS]], ["amt", AMTS]);
worldLaw("noop_keeps_day", ["d", "t"], [["d", DAYS], ["t", TOKS]], ["day", DAYS]);
worldLaw("transfer_category_never_written", ["c", "t"], [["c", CATS], ["t", TOKS]], ["cat", CATS]);
worldLaw("transfer_account_never_written", ["a", "t"], [["a", ACCTS], ["t", TOKS]], ["acct", ACCTS]);
worldLaw("transfer_merchant_never_written", ["m", "t"], [["m", MERS], ["t", TOKS]], ["mer", MERS]);

for (const name of [
  "ubah_edit_only_before_deadline",
  "ubah_closed_absorbs",
  "ubah_window_never_extends",
  "ubah_tap_closes_after_deadline",
  "ubah_text_never_closes",
]) {
  out.push(`def L.${name}(u, e):`);
  emit(1, "match u:");
  emit(2, "case M.Ub{ph, closed, edits, until}:");
  go(3, [
    ["ph", ["M.UbBefore{}", "M.UbAt{}", "M.UbAfter{}"]],
    ["closed", ["M.FNo{}", "M.FYes{}"]],
    ["edits", ["M.C0{}", "M.C1{}", "M.C2{}"]],
    ["until", ["M.C0{}", "M.C1{}", "M.C2{}"]],
    ["e", ["M.UbTap{}", "M.UbText{}", "M.UbExpire{}", "M.UbAdvance{}"]],
  ]);
  out.push("");
}

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
