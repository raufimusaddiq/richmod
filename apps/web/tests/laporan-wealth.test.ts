import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { readReviewSelection, selectionHref } from "../app/lib/cycleReview.js";

const viewGen = gen.constantFrom("wealth", "cycle", "calendar", "other", "");
const defaultGen = gen.constantFrom("wealth", "cycle", "calendar");

propTest("Laporan selection: Kekayaan is a view, defaults to it, and the URL stays clean", property(viewGen, defaultGen, (requested, fallback) => {
  const search = requested ? `view=${requested}` : "";
  const view = readReviewSelection(search, fallback).view;
  expect(["cycle", "calendar", "wealth"].includes(view), "always-a-known-view").toBe(true);
  if (requested === "wealth" || requested === "cycle" || requested === "calendar") expect(view, "a-requested-view-wins").toBe(requested);
  else expect(view, "anything-else-falls-back").toBe(fallback);
  expect(readReviewSelection(`view=${view}`, "calendar").view, "round-trip-through-the-url").toBe(view);
  if (!requested) expect(readReviewSelection("", fallback).view, "absent-view-uses-the-default").toBe(fallback);
  expect(selectionHref({ view: "wealth" }), "wealth-href").toBe("/analytics?view=wealth");
  expect(readReviewSelection(selectionHref({ view: "wealth" }).split("?")[1], "cycle").view, "href-round-trip").toBe("wealth");
}));
