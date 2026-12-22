import { baselineFor, deltaView, isZero, measuredDays } from "./cycleKpi.js";
import { CATEGORY_COLORS, OTHER_CATEGORY_COLOR, buildCategoryPalette, categoryColorFor, categoryColorMap, categoryKey } from "./categoryColors.js";

export { CATEGORY_COLORS, OTHER_CATEGORY_COLOR, buildCategoryPalette, categoryColorFor, categoryColorMap, categoryKey };

function fraction(value, peak) {
  const number = Math.abs(Number(value));
  return peak > 0 && Number.isFinite(number) ? Math.min(1, number / peak) : 0;
}

export function comparisonScope(facts = {}) {
  const period = facts.period;
  if (period?.state !== "ACTIVE") {
    return { active: false, currentDays: null, previousDays: null, matchedDays: null, shorter: false, label: "Siklus penuh", basisLabel: "vs siklus lalu (penuh)" };
  }
  const shapeDays = Number.isFinite(Number(facts.spendingShape?.days)) && Number(facts.spendingShape.days) > 0 ? Number(facts.spendingShape.days) : null;
  const currentDays = measuredDays(period.start, period.measuredUntil) ?? shapeDays;
  const previous = facts.comparison?.previous;
  const previousDays = previous ? measuredDays(previous.start, previous.measuredUntil) : null;
  const matchedDays = currentDays != null && previousDays != null ? Math.min(currentDays, previousDays) : currentDays ?? previousDays;
  const shorter = currentDays != null && previousDays != null && previousDays < currentDays;
  const label = currentDays ? `Hingga ${currentDays} hari pertama` : "Hari yang sama";
  const basisLabel = shorter ? `hingga ${currentDays} hari pertama` : shapeDays ? `vs siklus lalu di hari ke-${shapeDays}` : "vs siklus lalu di hari yang sama";
  return { active: true, currentDays, previousDays, matchedDays, shorter, label, basisLabel };
}

export function rankingView(facts, palette = null) {
  const ranking = facts.categoryRanking;
  if (!ranking || !Array.isArray(ranking.rows)) return null;
  const basis = baselineFor(facts.period, facts.spendingShape?.days);
  const scope = comparisonScope(facts);
  const evidenceKeys = new Set((facts.categoryChanges || []).map(categoryKey));
  const peak = Math.max(0, ...[...ranking.rows, ...(ranking.other ? [ranking.other] : [])].map(row => Math.abs(Number(row.amount))).filter(Number.isFinite));
  const { colors } = categoryColorMap(facts, palette);
  const deltaFor = row => deltaView(row.deltaVsBaseline ?? null, { relative: row.relativeDeltaVsBaseline ?? null, lowerIsBetter: true });
  const view = row => ({ ...row, delta: deltaFor(row), length: fraction(row.amount, peak) });
  const rows = ranking.rows.map(row => {
    const key = categoryKey(row);
    const color = colors.get(key) || OTHER_CATEGORY_COLOR;
    return { ...view(row), key, color, openable: evidenceKeys.has(key) };
  });
  const otherRows = Array.isArray(ranking.other?.rows)
    ? ranking.other.rows.map(row => {
      const key = categoryKey(row);
      return { ...view(row), key, color: "", openable: evidenceKeys.has(key) };
    })
    : [];
  const other = ranking.other && (Number(ranking.other.categoryCount) > 0 || otherRows.length > 0)
    ? { ...view(ranking.other), key: "other", color: OTHER_CATEGORY_COLOR, rows: otherRows }
    : null;
  const hasBaseline = Boolean(facts.comparison?.[basis.field]);
  return { rows, other, baseline: scope.shorter ? scope.basisLabel : basis.label, hasBaseline, total: facts.cashflow.expense };
}

export function nonZeroCategoryChanges(facts) {
  const basis = baselineFor(facts.period, facts.spendingShape?.days);
  return (facts.categoryChanges || []).filter(item => {
    const delta = item?.[basis.delta];
    return delta != null && !isZero(delta);
  });
}

export function changesView(facts, { limit = 8, palette = null } = {}) {
  const { comparison, period } = facts;
  const basis = baselineFor(period, facts.spendingShape?.days);
  const scope = comparisonScope(facts);
  const hasBaseline = Boolean(comparison?.[basis.field]);
  const items = nonZeroCategoryChanges(facts).slice(0, limit);
  const peak = Math.max(0, ...items.map(item => Math.abs(Number(item.amount))).filter(Number.isFinite));
  const { colors } = categoryColorMap(facts, palette);
  const rows = items.map(item => {
    const key = categoryKey(item);
    const color = colors.get(key) || OTHER_CATEGORY_COLOR;
    return {
      key,
      id: item.id,
      name: item.name,
      amount: item.amount,
      baselineAmount: item[basis.field] ?? null,
      shareOfExpense: item.shareOfExpense ?? null,
      length: fraction(item.amount, peak),
      color,
      openable: true,
      delta: deltaView(item[basis.delta] ?? null, { relative: item[basis.relative] ?? null, lowerIsBetter: true }),
    };
  });
  return { rows, hasBaseline, baseline: scope.shorter ? scope.basisLabel : basis.label };
}

export function partialDay(period, items = []) {
  return period?.state === "ACTIVE" && items.length ? items[items.length - 1].period : "";
}
