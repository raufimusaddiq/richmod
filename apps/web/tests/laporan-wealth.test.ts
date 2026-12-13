import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { readReviewSelection, selectionHref } from "../app/lib/cycleReview.js";

const viewGen = gen.constantFrom("wealth", "cycle", "calendar", "other", "");
const defaultGen = gen.constantFrom("wealth", "cycle", "calendar");
const refView = (requested: string, fallback: string) => ["cycle", "calendar", "wealth"].includes(requested) ? requested : fallback;

propTest("Laporan selection: Kekayaan is a view, defaults to it, and the URL stays clean", property(viewGen, defaultGen, (requested, fallback) => {
  const search = requested ? `view=${requested}` : "";
  expect(readReviewSelection(search, fallback).view).toBe(refView(requested, fallback));
  expect(selectionHref({ view: "wealth" })).toBe("/analytics?view=wealth");
}));
