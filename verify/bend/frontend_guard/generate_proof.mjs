import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const out = [];
const ind = (d) => "  ".repeat(d);

const sts = ["M.StIdle{}", "M.StLoading{}", "M.StRefreshing{}", "M.StError{}", "M.StReady{}"];
const dats = ["M.DNil{}", "M.DOne{}", "M.DTwo{}", "M.DThree{}"];
const gens = ["M.G0{}", "M.G1{}", "M.G2{}", "M.G3{}", "M.G4{}", "M.G5{}", "M.G6{}", "M.G7{}"];
const mounts = ["M.MLive{}", "M.MGone{}"];
const seens = ["M.Seen0{}", "M.Seen1{}"];
const lives = ["M.LvNone{}", "M.LvYes{}"];
const dsts = ["M.DClosed{}", "M.DLoading{}", "M.DReady{}", "M.DError{}"];
const keys = ["M.KNone{}", "M.KOne{}", "M.KTwo{}"];
const outs = ["M.BFree{}", "M.BHeld{}"];
const toks = ["M.T0{}", "M.T1{}", "M.T2{}", "M.T3{}"];

const loadEvents = [
  "M.LStart{}", "M.LRefresh{}", "M.LRetry{}", "M.LKey{}",
  ...gens.map((g) => `M.LOk{${g}}`),
  ...gens.map((g) => `M.LErr{${g}}`),
  "M.LUnmount{}",
];

const drawerEvents = [
  ...keys.flatMap((k) => dats.map((d) => `M.DOpen{${k}, ${d}}`)),
  ...gens.map((g) => `M.DOk{${g}}`),
  ...gens.map((g) => `M.DErr{${g}}`),
  "M.DRetry{}", "M.DClose{}", "M.DUnmount{}",
];

const busyEvents = ["M.BBegin{}", ...toks.map((t) => `M.BEnd{${t}}`), "M.BUnmount{}"];

const and = (a, b) => `Bool.and(${a}, ${b})`;
const chain = (terms) => (terms.length === 1 ? terms[0] : and(terms[0], chain(terms.slice(1))));

function pick(terms, index, proof) {
  let current = proof;
  for (let i = 0; i < index; i++) current = `L.and_right(${terms[i]}, ${chain(terms.slice(i + 1))}, ${current})`;
  if (index === terms.length - 1) return current;
  return `L.and_left(${terms[index]}, ${chain(terms.slice(index + 1))}, ${current})`;
}

function overFields(fields, level, d, inner) {
  if (level === fields.length) return inner(d);
  const [name, values] = fields[level];
  const lines = [`${ind(d)}match ${name}:`];
  for (const value of values) {
    lines.push(`${ind(d + 1)}case ${value}:`);
    lines.push(...overFields(fields, level + 1, d + 2, inner));
  }
  return lines;
}

const leaf = (d) => [`${ind(d)}{==}`];

const loadFields = [["st", sts], ["dat", dats], ["gen", gens], ["mount", mounts], ["seen", seens]];
const drawerFields = [["dst", dsts], ["dat", dats], ["gen", gens], ["key", keys], ["mount", mounts], ["live", lives]];
const busyFields = [["out", outs], ["tok", toks], ["mount", mounts]];

function lawOverWorld(name, fields, ctor, inner) {
  out.push(`def L.${name}(w):`);
  out.push(`${ind(1)}match w:`);
  out.push(`${ind(2)}case M.${ctor}{${fields.map(([n]) => n).join(", ")}}:`);
  out.push(...overFields(fields, 0, 3, inner));
  out.push("");
}

function lawOverWorldEvent(name, fields, ctor, events, eventName) {
  out.push(`def L.${name}(w, e):`);
  out.push(`${ind(1)}match w:`);
  out.push(`${ind(2)}case M.${ctor}{${fields.map(([n]) => n).join(", ")}}:`);
  out.push(...overFields(fields, 0, 3, (d) => {
    const lines = [`${ind(d)}match ${eventName}:`];
    for (const value of events) {
      lines.push(`${ind(d + 1)}case ${value}:`);
      lines.push(...leaf(d + 2));
    }
    return lines;
  }));
  out.push("");
}

out.push(`import Base
import ./MODEL.bend as M
import ./LAWS.bend as L

def bool_disc(b: Bool) -> Type:
  match b:
    case False{}:
      Unit
    case True{}:
      Empty

def absurd(h: {False{} == True{} : Bool}) -> Empty:
  %h : bool_disc(_)
  Unit{}

def empty_elim(-P: Type, e: Empty) -> P:
  match e:

def explode(-P: Type, h: {False{} == True{} : Bool}) -> P:
  empty_elim(P, absurd(h))

def L.and_left(a, b):
  match a:
    case False{}:
      h => h
    case True{}:
      h => {==}

def L.and_right(a, b):
  match a:
    case False{}:
      h => explode({b == True{} : Bool}, h)
    case True{}:
      h => h

def L.implies_elim(a, b):
  match a:
    case False{}:
      hi => ha => explode({b == True{} : Bool}, ha)
    case True{}:
      hi => ha => hi
`);

for (const name of ["fresh_load_ok", "fresh_drawer_ok", "fresh_busy_ok", "busy_begin_end_pairs_one_key", "busy_second_begin_is_ignored", "busy_first_end_clears", "busy_second_end_keeps_free"]) {
  out.push(`def L.${name}():\n${ind(1)}{==}\n`);
}

lawOverWorldEvent("load_event_checked", loadFields, "LoadWorld", loadEvents, "e");
lawOverWorldEvent("drawer_event_checked", drawerFields, "DrawerWorld", drawerEvents, "e");
lawOverWorldEvent("busy_unmounted_ignores_every_event", busyFields, "BusyWorld", busyEvents, "e");
lawOverWorldEvent("load_unmounted_ignores_every_event", loadFields, "LoadWorld", loadEvents, "e");
lawOverWorldEvent("drawer_unmounted_ignores_every_event", drawerFields, "DrawerWorld", drawerEvents, "e");
lawOverWorldEvent("load_start_keeps_data", loadFields, "LoadWorld", loadEvents, "e");

function lawOverWorldValues(name, fields, ctor, valueName, values) {
  out.push(`def L.${name}(w, ${valueName}):`);
  out.push(`${ind(1)}match w:`);
  out.push(`${ind(2)}case M.${ctor}{${fields.map(([n]) => n).join(", ")}}:`);
  out.push(...overFields(fields, 0, 3, (d) => {
    const lines = [`${ind(d)}match ${valueName}:`];
    for (const value of values) {
      lines.push(`${ind(d + 1)}case ${value}:`);
      lines.push(...leaf(d + 2));
    }
    return lines;
  }));
  out.push("");
}

lawOverWorldValues("load_stale_ok_never_changes_state", loadFields, "LoadWorld", "id", gens);
lawOverWorldValues("load_stale_err_never_changes_state", loadFields, "LoadWorld", "id", gens);
lawOverWorldValues("drawer_stale_ok_never_changes_state", drawerFields, "DrawerWorld", "id", gens);
lawOverWorldValues("drawer_stale_err_never_changes_state", drawerFields, "DrawerWorld", "id", gens);
lawOverWorldValues("busy_end_without_begin_is_noop", busyFields, "BusyWorld", "token", toks);
lawOverWorldValues("busy_stale_end_would_clear_a_newer_begin", busyFields, "BusyWorld", "token", toks);
lawOverWorld("busy_begin_refused_while_busy", busyFields, "BusyWorld", leaf);

out.push(`def L.load_step_preserves_invariant(w, e):
  h => L.implies_elim(M.inv_load(w), M.inv_load(M.l_step(w, e)), L.load_event_checked(w, e), h)

def L.load_run_preserves_invariant(es, w):
  match es:
    case Nil{}:
      h => h
    case Con{e, rest}:
      h => L.load_run_preserves_invariant(rest, M.l_step(w, e), L.load_step_preserves_invariant(w, e, h))

def L.load_reachable_invariant(es):
  L.load_run_preserves_invariant(es, M.fresh_load(), L.fresh_load_ok())

def L.drawer_step_preserves_invariant(w, e):
  h => L.implies_elim(M.inv_drawer(w), M.inv_drawer(M.d_step(w, e)), L.drawer_event_checked(w, e), h)

def L.drawer_run_preserves_invariant(es, w):
  match es:
    case Nil{}:
      h => h
    case Con{e, rest}:
      h => L.drawer_run_preserves_invariant(rest, M.d_step(w, e), L.drawer_step_preserves_invariant(w, e, h))

def L.drawer_reachable_invariant(es):
  L.drawer_run_preserves_invariant(es, M.fresh_drawer(), L.fresh_drawer_ok())
`);

const loadTerms = (w) => [
  `M.idle_gen_ok(${w})`,
  `M.idle_nil_ok(${w})`,
  `M.seen_is_data(${w})`,
  `M.data_is_seen(${w})`,
  `M.loading_nil_ok(${w})`,
  `M.refreshing_some_ok(${w})`,
  `M.ready_some_ok(${w})`,
  `M.l_error_has_request(${w})`,
];

const drawerTerms = (w) => [
  `M.closed_ok(${w})`,
  `M.opened_ok(${w})`,
  `M.ready_data_ok(${w})`,
  `M.error_retry_ok(${w})`,
  `M.started_ok(${w})`,
];

const loadW = "M.l_run(es, M.fresh_load())";
const drawerW = "M.d_run(es, M.fresh_drawer())";

function extractor(name, invariant, worldType, terms, index, goal) {
  const w = "w";
  const ts = terms(w);
  out.push(`def ${name}(+w: ${worldType}, h: {${invariant}(${w}) == True{} : Bool}) -> {${goal}(${w}) == True{} : Bool}:`);
  out.push(`${ind(1)}${pick(ts, index, "h")}`);
  out.push("");
}

extractor("inv_load_gives_ready", "M.inv_load", "M.LoadWorld", loadTerms, 6, "M.ready_some_ok");
extractor("inv_load_gives_refreshing", "M.inv_load", "M.LoadWorld", loadTerms, 5, "M.refreshing_some_ok");
extractor("inv_load_gives_loading", "M.inv_load", "M.LoadWorld", loadTerms, 4, "M.loading_nil_ok");
extractor("inv_load_gives_error_request", "M.inv_load", "M.LoadWorld", loadTerms, 7, "M.l_error_has_request");
extractor("inv_drawer_gives_closed", "M.inv_drawer", "M.DrawerWorld", drawerTerms, 0, "M.closed_ok");
extractor("inv_drawer_gives_ready", "M.inv_drawer", "M.DrawerWorld", drawerTerms, 2, "M.ready_data_ok");
extractor("inv_drawer_gives_error", "M.inv_drawer", "M.DrawerWorld", drawerTerms, 3, "M.error_retry_ok");

for (const [name, extractorName, world] of [
  ["load_reachable_ready_has_data", "inv_load_gives_ready", loadW],
  ["load_reachable_refreshing_has_data", "inv_load_gives_refreshing", loadW],
  ["load_reachable_loading_has_no_data", "inv_load_gives_loading", loadW],
  ["load_reachable_error_has_request", "inv_load_gives_error_request", loadW],
  ["drawer_reachable_ready_has_data", "inv_drawer_gives_ready", drawerW],
  ["drawer_reachable_error_offers_retry", "inv_drawer_gives_error", drawerW],
  ["drawer_reachable_closed_is_empty", "inv_drawer_gives_closed", drawerW],
]) {
  out.push(`def L.${name}(es):`);
  out.push(`${ind(1)}${extractorName}(${world}, L.${name.startsWith("load") ? "load" : "drawer"}_reachable_invariant(es))`);
  out.push("");
}

lawOverWorld("drawer_retry_keeps_data", drawerFields, "DrawerWorld", leaf);

writeFileSync(join(here, "PROOF.bend"), out.join("\n"));
