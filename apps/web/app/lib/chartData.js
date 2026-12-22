export function elapsedDaily(items = [], daysElapsed) {
  if (daysElapsed == null) return items;
  return items.slice(0, Math.max(Number(daysElapsed || 0), 0));
}

export function mapDailySpending(items = []) {
  return items.map(item => ({ ...item, expenseValue: Number(item.expense || 0) }));
}

export function dayLabel(value) {
  if (!value) return "";
  return new Date(`${value}T00:00:00+07:00`).toLocaleDateString("id-ID", { timeZone: "Asia/Jakarta", day: "numeric", month: "short", year: "numeric" });
}

const cycleDayFormat = new Intl.DateTimeFormat("id-ID", { day: "numeric", month: "short", timeZone: "UTC" });
const DAY_TICK_MIN_PX = 72;
const DAY_TICK_MAX = 7;

export function cycleDayLabel(value) {
  if (!value) return "";
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isNaN(date.getTime()) ? "" : cycleDayFormat.format(date);
}

export function cycleDayTicks(periods = [], { width = 0 } = {}) {
  const count = periods.length;
  if (!count) return [];
  if (count === 1) return [periods[0]];
  const measuredWidth = Number(width) > 0;
  const minimumStride = Math.max(1, Math.ceil(DAY_TICK_MIN_PX * count / Math.max(1, Number(width) - 50)));
  const maxTicks = measuredWidth
    ? Math.min(DAY_TICK_MAX, Math.max(2, Math.floor((count - 1) / minimumStride) + 1))
    : Math.min(count, DAY_TICK_MAX);
  const target = Math.min(count, maxTicks);
  const chosen = [];
  for (let step = 0; step < target; step += 1) {
    const index = Math.round((step * (count - 1)) / (target - 1));
    if (index >= 0 && index < count && chosen[chosen.length - 1] !== index) chosen.push(index);
  }
  return chosen.map(index => periods[index]);
}

export function cycleValueAxis(values = [], average = null) {
  const numbers = values.map(Number).filter(Number.isFinite);
  if (average != null && Number.isFinite(Number(average))) numbers.push(Number(average));
  const min = Math.min(0, ...numbers);
  const max = Math.max(0, ...numbers);
  if (min === 0 && max === 0) return { domain: [0, 1_000_000], ticks: [0, 500_000, 1_000_000] };
  const span = max - min;
  const raw = span / 4;
  const magnitude = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map(multiplier => multiplier * magnitude).find(candidate => candidate >= raw) ?? 10 * magnitude;
  const normalize = value => {
    const rounded = Math.round(value * 1e6) / 1e6;
    return rounded === 0 ? 0 : rounded;
  };
  const low = normalize(Math.floor(min / step) * step);
  const high = normalize(Math.ceil(max / step) * step);
  const count = Math.round((high - low) / step);
  const ticks = Array.from({ length: Math.max(1, count) + 1 }, (_, index) => normalize(low + index * step));
  return { domain: [low, high], ticks };
}
