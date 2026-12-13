import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { dayLabel, elapsedDaily } from "../app/lib/chartData.js";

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
