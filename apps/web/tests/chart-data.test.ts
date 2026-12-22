import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { cycleDayLabel, cycleDayTicks, cycleValueAxis, dayLabel, elapsedDaily } from "../app/lib/chartData.js";

const dailyGen = gen.array(gen.record({ period: gen.string({ minLength: 4, maxLength: 10, charset: "ascii" }) }), { maxLength: 31 });

propTest("elapsedDaily slices to elapsed days and keeps identity without a count", property(dailyGen, gen.option(gen.int({ min: -2, max: 40 })), gen.int({ min: 0, max: 31 }), (daily, days, probe) => {
  if (days == null) {
    expect(elapsedDaily(daily)).toBe(daily);
  } else {
    const result = elapsedDaily(daily, days);
    expect(result).toEqual(daily.slice(0, Math.max(days, 0)));
  }
  expect(elapsedDaily(daily, 0)).toEqual([]);
  expect(elapsedDaily(daily, probe).length).toBeLessThanOrEqual(Math.min(probe, daily.length));
}));


propTest("dayLabel formats a full Indonesian date or empty for null", property(gen.int({ min: 2020, max: 2030 }), gen.int({ min: 1, max: 12 }), gen.int({ min: 1, max: 28 }), (year, month, day) => {
  const value = `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
  expect(dayLabel(value)).toMatch(new RegExp(String(year)));
  expect(dayLabel(null)).toBe("");
}));

const cyclePeriods = (startOffset, length) => Array.from({ length }, (_, index) => new Date(Date.UTC(2026, 0, 1 + startOffset + index)).toISOString().slice(0, 10));

propTest("cycleDayTicks keeps endpoints and evenly spaced measured labels within seven ticks at any width", property(gen.int({ min: 0, max: 60 }), gen.int({ min: 2, max: 31 }), gen.int({ min: 0, max: 900 }), (start, length, width) => {
  const periods = cyclePeriods(start, length);
  const ticks = cycleDayTicks(periods, { width });
  expect(ticks[0]).toBe(periods[0]);
  expect(ticks[ticks.length - 1]).toBe(periods[length - 1]);
  expect(new Set(ticks).size).toBe(ticks.length);
  expect(ticks.every(tick => periods.includes(tick))).toBe(true);
  expect(ticks.length).toBeGreaterThanOrEqual(2);
  expect(ticks.length).toBeLessThanOrEqual(7);
  if (width > 0) expect(ticks.length).toBeLessThanOrEqual(Math.max(2, Math.floor(Math.max(width - 50, 0) / 72) + 1));
  const indices = ticks.map(tick => periods.indexOf(tick));
  if (indices.length > 2) {
    const gaps = indices.slice(1).map((value, index) => value - indices[index]);
    expect(Math.max(...gaps) - Math.min(...gaps)).toBeLessThanOrEqual(1);
    if (width > 0) {
      const minimumStride = Math.max(1, Math.ceil(72 * length / Math.max(1, width - 50)));
      expect(Math.min(...gaps)).toBeGreaterThanOrEqual(minimumStride);
    }
  }
  expect(cycleDayLabel(periods[0])).toMatch(/^\d{1,2}\s+\p{L}{3}/u);
  expect(cycleDayLabel(periods[0])).not.toContain("2026");
  expect(cycleDayLabel(null)).toBe("");
})
  .example([0, 27, 690])
  .example([0, 27, 320])
  .example([0, 5, 0]));

propTest("cycleValueAxis covers negatives, genuine zero and the average with ordered ticks", property(gen.array(gen.int({ min: -5_000_000, max: 5_000_000 }), { maxLength: 31 }), gen.option(gen.int({ min: -2_000_000, max: 2_000_000 })), (values, average) => {
  const axis = cycleValueAxis(values, average);
  const all = [...values, ...(average == null ? [] : [average]), 0];
  expect(axis.domain[0]).toBeLessThanOrEqual(Math.min(...all));
  expect(axis.domain[1]).toBeGreaterThanOrEqual(Math.max(...all));
  expect(axis.ticks[0]).toBe(axis.domain[0]);
  expect(axis.ticks[axis.ticks.length - 1]).toBe(axis.domain[1]);
  expect(axis.ticks.every((tick, index) => Number.isFinite(tick) && (index === 0 || tick > axis.ticks[index - 1]))).toBe(true);
}));
