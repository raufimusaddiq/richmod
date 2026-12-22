import { money } from "./format.js";
import { inclusiveEnd } from "./cycleDates.js";
import { amountLabel } from "./cycleReview.js";

const isNegative = value => String(value).trim().startsWith("-");
export const isZero = value => /^[-+]?0+(\.0+)?$/.test(String(value).trim());
const magnitude = value => String(value).trim().replace(/^[-+]/, "");
const shortDay = new Intl.DateTimeFormat("id-ID", { day: "numeric", month: "short", timeZone: "UTC" });

function dayMonth(iso) {
  if (!iso) return "";
  const date = new Date(`${iso}T00:00:00Z`);
  return Number.isNaN(date.getTime()) ? "" : shortDay.format(date);
}

export function deltaTone(value, lowerIsBetter) {
  if (value == null || isZero(value)) return "none";
  return isNegative(value) === Boolean(lowerIsBetter) ? "good" : "bad";
}

export function percentText(value) {
  if (value == null || !Number.isFinite(Number(value))) return "";
  const text = new Intl.NumberFormat("id-ID", { style: "percent", maximumFractionDigits: 1, signDisplay: "never" }).format(Number(value));
  return `${Number(value) < 0 ? "−" : ""}${text}`;
}

export function unsignedPercentText(value) {
  if (value == null || !Number.isFinite(Number(value))) return "";
  return new Intl.NumberFormat("id-ID", { style: "percent", maximumFractionDigits: 1, signDisplay: "never" }).format(Math.abs(Number(value)));
}

export function deltaView(value, { relative = null, lowerIsBetter = false } = {}) {
  if (value == null) return { tone: "none", empty: true, mark: "", text: "—", percent: "" };
  if (isZero(value)) return { tone: "none", zero: true, mark: "", text: money("0"), percent: "" };
  const percent = percentText(relative);
  return { tone: deltaTone(value, lowerIsBetter), mark: isNegative(value) ? "▼" : "▲", word: isNegative(value) ? "lebih rendah" : "lebih tinggi", text: money(magnitude(value)), percent: percent ? `(${percent})` : "" };
}

export function measuredDays(start, measuredUntil) {
  if (!start || !measuredUntil) return null;
  const from = Date.parse(`${start}T00:00:00Z`);
  const to = Date.parse(`${measuredUntil}T00:00:00Z`);
  if (Number.isNaN(from) || Number.isNaN(to) || to <= from) return null;
  return Math.round((to - from) / 86400000);
}

function previousScope(facts) {
  const days = facts?.spendingShape?.days;
  const prevDays = measuredDays(facts?.comparison?.previous?.start, facts?.comparison?.previous?.measuredUntil);
  if (!days || !prevDays || prevDays >= days) return "";
  return `${days} vs ${prevDays} hari`;
}

export function baselineFor(period, days, comparison = null) {
  if (period?.state === "ACTIVE") {
    const prevDays = measuredDays(comparison?.previous?.start, comparison?.previous?.measuredUntil);
    if (comparison?.previous && !prevDays) {
      return { field: "previous", delta: "deltaVsPrevious", relative: "relativeDeltaVsPrevious", label: "vs siklus lalu", same: "sama dengan siklus lalu" };
    }
    if (days && prevDays && prevDays < days) {
      const scope = `${days} vs ${prevDays} hari`;
      return { field: "previous", delta: "deltaVsPrevious", relative: "relativeDeltaVsPrevious", label: `vs siklus lalu (${scope})`, same: `sama dengan siklus lalu (${scope})` };
    }
    return { field: "previous", delta: "deltaVsPrevious", relative: "relativeDeltaVsPrevious", label: days ? `vs siklus lalu di hari ke-${days}` : "vs siklus lalu di hari yang sama", same: "sama dengan siklus lalu di hari yang sama" };
  }
  return { field: "previousFullCycle", delta: "deltaVsPreviousFullCycle", relative: "relativeDeltaVsPreviousFullCycle", label: "vs siklus lalu (penuh)", same: "sama dengan siklus lalu (penuh)" };
}

export function averageDailyText(shape) {
  return shape?.averageDailyExpenseRounded ?? null;
}

export function shouldShowLastCycleCard(facts) {
  const days = facts?.spendingShape?.days;
  return Boolean(
    facts?.period?.kind === "SALARY_CYCLE"
    && facts.period.state === "ACTIVE"
    && Number.isInteger(days)
    && days >= 1
    && days <= 7
    && facts.previousCycle,
  );
}

export function isComparisonTooEarly(facts) {
  const days = facts?.spendingShape?.days;
  return Boolean(facts?.period?.state === "ACTIVE" && Number.isInteger(days) && days <= 3);
}

function deltaChip(key, value, relative, suffix) {
  const view = deltaView(value ?? null, { relative: relative ?? null, lowerIsBetter: true });
  if (view.empty) return null;
  if (view.zero) return { key, tone: "none", mark: "", word: "", text: `Sama ${suffix}` };
  const figure = unsignedPercentText(relative) || view.text;
  return { key, tone: view.tone, mark: view.mark, word: view.word, text: `${figure} ${suffix}` };
}

function leadChips(facts, active) {
  if (isComparisonTooEarly(facts)) return [];
  const expense = facts.comparison?.expense;
  const chips = [];
  if (active) {
    const scope = previousScope(facts);
    const prev = deltaChip("previous", expense?.deltaVsPrevious, expense?.relativeDeltaVsPrevious, scope ? `vs siklus lalu (${scope})` : "vs siklus lalu");
    if (prev) chips.push(prev);
    if (facts.comparison?.median3Available) {
      const med = deltaChip("median", expense?.deltaVsMedian3, expense?.relativeDeltaVsMedian3, "vs median 3 siklus");
      if (med) chips.push(med);
    }
  } else {
    const full = deltaChip("previous-full", expense?.deltaVsPreviousFullCycle, expense?.relativeDeltaVsPreviousFullCycle, "vs siklus lalu (penuh)");
    if (full) chips.push(full);
  }
  return chips;
}

function closedDaysFootnote(facts) {
  const days = facts.spendingShape?.days;
  if (!days) return "";
  const prevStart = facts.comparison?.previousFullCycle?.start;
  const prevDays = prevStart ? facts.history?.find(item => item.start === prevStart)?.days ?? null : null;
  if (prevDays) return `${days} hari · siklus lalu ${prevDays} hari · per hari ada di Siklus ke siklus`;
  return `${days} hari`;
}

export function kpiCells(facts) {
  const { period, cashflow, spendingShape } = facts;
  const active = period.state === "ACTIVE";
  const days = spendingShape?.days;
  const closedRange = !active && period.start && period.end ? `${dayMonth(period.start)} – ${dayMonth(inclusiveEnd(period.end))}` : "";
  const chips = leadChips(facts, active);
  const hasComparison = Boolean(facts.comparison?.previousFullCycle || facts.comparison?.previous);
  return [
    {
      key: "expense",
      lead: true,
      label: active ? `Pengeluaran bersih${days ? ` · hari ke-${days}` : ""}` : `Pengeluaran bersih${closedRange ? ` · ${closedRange}` : ""}`,
      value: amountLabel(cashflow.expense),
      verdict: facts.takeaways?.verdict || "",
      chips,
      emptyComparison: !chips.length && !hasComparison ? "Belum ada pembanding" : "",
      footnote: !active ? closedDaysFootnote(facts) : "",
    },
    { key: "income", label: "Pemasukan", value: amountLabel(cashflow.income) },
    { key: "net", label: active ? "Arus kas bersih sejauh ini" : "Arus kas bersih", value: signedValue(cashflow.netCashflow), footnote: active ? "belum final" : "" },
    { key: "saved", label: "Ditabung", value: amountLabel(cashflow.savingsAllocated), sub: `Belum dialokasikan ${amountLabel(cashflow.unallocatedSurplus)}` },
  ];
}

export function signedValue(value) {
  if (value == null) return "—";
  if (isZero(value)) return money("0");
  return `${isNegative(value) ? "−" : "+"}${money(magnitude(value))}`;
}

export function chartViewForHash(hash, fallback = "daily") {
  if (hash === "#spending-shape") return "cumulative";
  if (hash === "#daily") return "daily";
  return fallback;
}

export function sparseComparison(facts) {
  const count = Array.isArray(facts?.daily) ? facts.daily.length : 0;
  const active = facts?.period?.state === "ACTIVE";
  const expense = facts?.comparison?.expense || {};
  const current = facts?.cashflow?.expense ?? null;
  const previous = active ? expense.previous ?? null : expense.previousFullCycle ?? null;
  const median = facts?.comparison?.median3Available === true ? expense.median3 ?? null : null;
  const labels = active
    ? ["Siklus ini", "Siklus lalu", "Median 3 siklus"]
    : ["Siklus ini", "Siklus lalu · penuh", "Median 3 siklus"];
  const source = [{ key: "current", label: labels[0], value: current, text: amountLabel(current) }];
  if (previous != null) source.push({ key: "previous", label: labels[1], value: previous, text: amountLabel(previous) });
  if (median != null) source.push({ key: "median", label: labels[2], value: median, text: amountLabel(median) });
  let peak = 0;
  for (const row of source) {
    const number = Number(row.value);
    if (Number.isFinite(number) && number > peak) peak = number;
  }
  const rows = source.map(row => {
    const number = Number(row.value);
    const positive = Number.isFinite(number) && number > 0 ? number : 0;
    return { ...row, width: peak > 0 && positive > 0 ? Math.round(positive / peak * 1000) / 10 : 0 };
  });
  const average = averageDailyText(facts?.spendingShape);
  const prefix = active ? (count === 1 ? "Hari 1" : `Hari 1–${count}`) : "Siklus penuh";
  const prevDays = active ? measuredDays(facts?.comparison?.previous?.start, facts?.comparison?.previous?.measuredUntil) : null;
  const scope = active && prevDays && prevDays < count ? `${count} vs ${prevDays} hari` : "";
  const baseline = active
    ? [prefix, previous != null ? scope || (prevDays != null ? "siklus lalu pada hari yang sama" : "siklus lalu") : ""].filter(Boolean).join(" · ")
    : prefix;
  let note = "";
  if (!count) note = "Belum ada data harian.";
  else if (previous == null && median == null) note = `${active ? `Belum ada pembanding untuk ${prefix.toLowerCase()}.` : "Belum ada pembanding untuk periode ini."}${average != null ? ` Rata-rata ${money(average)} per hari.` : ""}`;
  else if (median == null) note = "Median 3 siklus belum tersedia untuk periode ini.";
  return {
    count,
    active,
    prefix,
    baseline,
    rows,
    hasComparison: previous != null || median != null,
    medianAvailable: median != null,
    average,
    note,
  };
}
