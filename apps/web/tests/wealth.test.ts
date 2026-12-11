import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { amountTone } from "../app/lib/format.js";

const signed = gen.int({ min: -100000000, max: 100000000 }).map(value => String(value));
const zeroish = gen.constantFrom("0", "0.00", "-0", "+0", "0.5", null, undefined, "", "abc", "1e3");

propTest("amountTone is neutral exactly for zero or unreadable amounts", property(gen.oneOf(signed, zeroish), gen.bool(), (value, liability) => {
  let amount: bigint | null = 0n;
  try {
    amount = BigInt(String(value ?? "0").trim().split(".")[0] || "0");
  } catch {
    amount = null;
  }
  const expected = amount === null || amount === 0n ? "" : liability || amount < 0n ? "negative" : "positive";
  expect(amountTone(value, liability)).toBe(expected);
}));

propTest("amountTone pins the original cases", property(gen.constant(0), () => {
  expect(amountTone("0")).toBe("");
  expect(amountTone("0.00")).toBe("");
  expect(amountTone(null)).toBe("");
  expect(amountTone("5000000")).toBe("positive");
  expect(amountTone("-5000000")).toBe("negative");
  expect(amountTone("1750000", true)).toBe("negative");
  expect(amountTone("0", true)).toBe("");
}));
