import { test, expect, reply } from "../support/fixtures.js";
import { idr } from "../support/data.js";
import { cycleFacts } from "../../tests/fixtures/cycle-review.mjs";

test.use({ viewport: { width: 1440, height: 1000 } });

const HERO = "7550000";
const heroText = idr(HERO);
const settleMs = 1600;

const dailyExpenses = ["150000", "420000", "95000", "610000", "380000", "240000", "520000", "180000", "330000", "460000", "275000", "390000"];
const daily = dailyExpenses.map((expense, index) => { const income = index === 0 ? "12000000" : index === 7 ? "600000" : "0"; return { period: `2026-11-${String(index + 1).padStart(2, "0")}`, income, expense, refund: "0", grossExpense: expense, netCashflow: String(BigInt(income) - BigInt(expense)) }; });
const categories = [["c1", "Belanja rumah", "2100000"], ["c2", "Makan di luar", "1400000"], ["c3", "Transportasi", "700000"], ["c4", "Hiburan", "300000"]].map(([id, name, amount]) => ({ id, name, amount, share: Number(amount) / 4500000 }));
const months = range => Array.from({ length: Number(range) }, (_, index) => ({ period: `2026-${String((index % 12) + 1).padStart(2, "0")}`, income: "12000000", expense: String(3000000 + index * 400000), refund: "0", netCashflow: String(9000000 - index * 400000) }));
const snapshots = () => Array.from({ length: 4 }, (_, index) => ({ id: `s${index}`, netWorthIdr: String(10000000 + index * 2500000), assetTotalIdr: String(12000000 + index * 2500000), liabilityTotalIdr: "2000000", observedAt: `2026-${String(8 + index).padStart(2, "0")}-03T10:00:00+07:00`, items: [{ wealthAccountId: "asset-1", valueIdr: "12000000", side: "ASSET" }] })).reverse();

function chartApi(api) {
  const history = snapshots();
  api.use(request => {
    const { path, query } = request;
    if (path === "/api/v1/analytics/overview") return { periodKind: "CURRENT_CYCLE", periodStart: "2026-11-01", periodEnd: "2026-12-01", income: "12600000", expense: "4050000", netCashflow: "8550000", savingsAllocated: "1000000", unallocatedSurplus: HERO, confirmedCount: 12, reviewCount: 0 };
    if (path === "/api/v1/analytics/cycle/daily") return { daily, daysElapsed: daily.length };
    if (path === "/api/v1/analytics/categories" && !query.has("range")) return reply(categories, { headers: { "X-Window-Start": "2026-11-01", "X-Window-End": "2026-11-30" } });
    if (path === "/api/v1/analytics/categories") return categories.map(item => ({ ...item, amountValue: Number(item.amount) }));
    if (path === "/api/v1/analytics/cashflow") return months(query.get("range") || "6");
    if (path === "/api/v1/analytics/cycle") return { kind: "CURRENT_CYCLE", start: "2026-11-01", end: "2026-12-01", open: false, configured: true };
    if (path === "/api/v1/analytics/cycle-review") return cycleFacts(query.get("cycle_start") || undefined);
    if (path === "/api/v1/analytics/cycle-decisions") return { items: [], previous: [], previousCycleStart: "2026-08-26" };
    if (path === "/api/v1/wealth/snapshots/latest") return history[0];
    if (path === "/api/v1/wealth/summary") return { latest: history[0] };
    if (path === "/api/v1/wealth/accounts") return [{ id: "asset-1", name: "Tabungan", institution: "Bank", wealthType: "BANK", usageRole: "SPENDING", active: true }];
    if (path === "/api/v1/wealth/history") return history;
    if (path === "/api/v1/wealth/current-cycle-savings") return { periodKind: "CURRENT_CYCLE", savingsAllocated: "0", periodStart: "2026-11-01", periodEnd: "2026-11-30", savingsByDestination: [] };
    return undefined;
  });
}

const sampler = () => {
  const probes = {
    barCount: () => [...document.querySelectorAll(".chart-wrap .recharts-bar-rectangle path, .chart-wrap .recharts-bar-rectangle rect:not([fill=\"transparent\"])")].length,
    barHeight: () => [...document.querySelectorAll(".chart-wrap .recharts-bar-rectangle path, .chart-wrap .recharts-bar-rectangle rect:not([fill=\"transparent\"])")].reduce((sum, node) => sum + node.getBoundingClientRect().height, 0),
    sisaClip: () => { const path = document.querySelector(".home-chart-svg path[stroke]"); return path ? getComputedStyle(path).clipPath : ""; },
    calendarBarHeight: () => [...document.querySelectorAll(".calendar-bar-fill")].reduce((sum, node) => sum + node.getBoundingClientRect().height, 0),
    calendarBarCount: () => document.querySelectorAll(".calendar-bar-fill").length,
    wealthBarHeight: () => [...document.querySelectorAll(".wealth-bars button i")].reduce((sum, node) => sum + node.getBoundingClientRect().height, 0),
    wealthBarTransform: () => document.querySelector(".wealth-bars button i") ? getComputedStyle(document.querySelector(".wealth-bars button i")).transform : "",
    lineDash: () => document.querySelector(".recharts-line-curve")?.getAttribute("stroke-dasharray") ?? "",
    historyHeight: () => [...document.querySelectorAll(".history-bar")].reduce((sum, node) => sum + node.getBoundingClientRect().height, 0),
    hero: () => { const node = document.querySelector(".home-hero-amount, .kpi-cell[data-lead] dd, .wealth-position-primary > strong"); return node ? (node.querySelector(".count-up")?.textContent ?? node.textContent) : ""; },
    heroFinal: () => { const node = document.querySelector(".home-hero-amount, .kpi-cell[data-lead] dd, .wealth-position-primary > strong"); return node ? node.textContent : ""; },
  };
  window.__samples = [];
  window.__animations = [];
  document.addEventListener("animationstart", event => window.__animations.push(event.animationName), true);
  const sample = mutation => {
    const row = { t: performance.now(), mutation };
    for (const [name, probe] of Object.entries(probes)) row[name] = probe();
    window.__samples.push(row);
  };
  const tick = () => { sample(false); requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
  new MutationObserver(() => sample(true)).observe(document, { childList: true, subtree: true });
};

const rows = page => page.evaluate(() => window.__samples);
const animationNames = page => page.evaluate(() => window.__animations);
const starved = list => {
  const frames = list.filter(row => !row.mutation);
  const start = list.find(row => row.barCount > 0 || row.hero)?.t ?? 0;
  const span = frames.filter(row => row.t >= start && row.t <= start + 1000);
  return span.length < 2 || span.some((row, index) => index > 0 && row.t - span[index - 1].t > 200);
};
const distinct = (list, key) => new Set(list.map(row => row[key]).filter(Boolean));

async function visit(page, api, path, ready) {
  chartApi(api);
  await page.addInitScript(sampler);
  await page.goto(path, { waitUntil: "networkidle" });
  await page.waitForSelector(ready, { timeout: 8000 });
}

for (const reduced of [false, true]) {
  const label = reduced ? "reduced" : "full";

  test.describe(label, () => {
    test.use({ reducedMotion: reduced ? "reduce" : "no-preference" });

    test("home: the sisa line draws in, the hero counts to the exact surplus, and the expense toggle swaps to bars", async ({ page, api }) => {
      await visit(page, api, "/", ".home-hero-amount");
      await expect(page.locator(".home-chart-focus")).toBeVisible();
      await page.waitForTimeout(settleMs);
      const homeRows = (await rows(page)).filter(row => row.hero);
      const clips = homeRows.map(row => row.sisaClip);
      expect(homeRows.at(-1).heroFinal, "hero ends on the exact unallocated surplus").toBe(heroText);
      expect(homeRows.at(-1).hero, "no stale animated text remains").toBe(heroText);
      if (reduced) {
        expect([...distinct(homeRows, "hero")], "the hero never shows an intermediate value").toEqual([heroText]);
        expect(clips.every(value => value === clips.at(-1)), "the sisa line is fully drawn from the first render").toBe(true);
        expect(clips.at(-1), "no clip animation is left on the sisa line").toBe("none");
        expect(homeRows.some(row => row.sisaClip), "the sisa chart rendered").toBe(true);
        expect((await animationNames(page)).some(name => name.startsWith("bar-grow")), "no css chart animation starts").toBe(false);
      } else {
        expect(distinct(homeRows, "hero").size, "the hero counts through intermediate values").toBeGreaterThanOrEqual(2);
        expect(await animationNames(page), "the sisa line runs its grow animation").toContain("bar-grow-x");
        expect(clips[0], "the sisa line mounts partly drawn").not.toBe(clips.at(-1));
        if (!starved(homeRows)) expect(distinct(homeRows, "hero").size, "the hero counts through intermediate values").toBeGreaterThanOrEqual(4);
      }
      await page.getByRole("button", { name: "Pengeluaran harian" }).click();
      await page.waitForSelector(".daily-spend .recharts-bar-rectangle");
      await page.waitForTimeout(settleMs);
      const afterToggle = await rows(page);
      const finalBars = afterToggle.at(-1).barHeight;
      const drawn = afterToggle.filter(row => row.barCount > 0);
      expect(finalBars, "daily bars drew after the toggle").toBeGreaterThan(40);
      if (reduced) expect(drawn.every(row => row.barHeight === finalBars), "bars are at their final height from the first render").toBe(true);
      else if (!starved(afterToggle)) expect(drawn.some(row => row.barHeight > drawn[0].barHeight && row.barHeight < finalBars), "bars pass through intermediate heights").toBe(true);
      const before = (await rows(page)).length;
      await page.locator(".daily-spend .recharts-bar-rectangle").nth(3).hover();
      await expect(page.locator(".daily-spend .chart-tooltip")).toBeVisible();
      await page.mouse.move(400, 500);
      await page.mouse.move(420, 520);
      await page.waitForTimeout(500);
      const after = (await rows(page)).slice(before);
      expect(after.every(row => row.barHeight === finalBars), "hovering a bar never replays the draw-in").toBe(true);
      expect(after.every(row => row.hero === heroText), "hovering never replays the counter").toBe(true);
    });

    test("wealth: the net-worth bars draw in and the value lands exactly", async ({ page, api }) => {
      await visit(page, api, "/wealth", ".wealth-position-primary > strong");
      await page.waitForSelector(".wealth-bars button i");
      await page.waitForTimeout(settleMs);
      const wealthRows = (await rows(page)).filter(row => row.hero);
      expect(wealthRows.at(-1).hero, "wealth ends on the exact value").toBe(wealthRows.at(-1).heroFinal);
      const heights = wealthRows.map(row => row.wealthBarHeight).filter(value => value > 0);
      const finalHeight = heights.at(-1);
      const transforms = wealthRows.map(row => row.wealthBarTransform).filter(value => value !== "");
      const animations = await animationNames(page);
      expect(finalHeight, "wealth bars rendered").toBeGreaterThan(0);
      if (reduced) {
        expect(heights.every(value => value === finalHeight), "wealth bars are at full height from the first render").toBe(true);
        expect(transforms.at(-1), "wealth bars carry no grow transform").toBe("none");
        expect(animations.some(name => name.startsWith("bar-grow")), "no css bar animation starts").toBe(false);
      } else {
        expect(animations, "wealth bars run their grow animation").toContain("bar-grow-y");
        if (!starved(wealthRows)) expect(heights.some(value => value < finalHeight), "wealth bars pass through intermediate heights").toBe(true);
      }
    });

    test("analytics cycle: expanded metrics, pace chart, history bars and daily spending", async ({ page, api }) => {
      await visit(page, api, "/analytics?view=cycle&cycle=2026-09-01", ".report-more > summary");
      await page.locator(".report-more > summary").click();
      await page.waitForSelector(".kpi-cell[data-lead] dd");
      await page.waitForSelector(".history-bar");
      await page.waitForSelector(".cycle-spending-chart .recharts-bar-rectangle");
      await page.waitForTimeout(settleMs);
      const cycleRows = (await rows(page)).filter(row => row.hero);
      expect(cycleRows.at(-1).hero, "the KPI strip ends on the exact value").toBe(cycleRows.at(-1).heroFinal);
      const history = cycleRows.map(row => row.historyHeight).filter(value => value > 0);
      const finalHistory = history.at(-1);
      const dailyDrawn = cycleRows.filter(row => row.barCount > 0);
      const barsFinal = dailyDrawn.at(-1).barHeight;
      const cycleAnimations = await animationNames(page);
      expect(barsFinal, "the daily pattern drew on load").toBeGreaterThan(20);
      if (reduced) {
        expect(history.every(value => Math.abs(value - finalHistory) < 0.5), "history bars are at full height immediately").toBe(true);
        expect(dailyDrawn.every(row => row.barHeight === barsFinal), "the daily pattern is static").toBe(true);
        expect(cycleAnimations.some(name => name.startsWith("bar-grow")), "no css bar animation starts").toBe(false);
      } else {
        expect(cycleAnimations, "history bars run their grow animation").toContain("bar-grow-y");
        expect(cycleAnimations, "the cat-stack runs its grow animation").toContain("bar-grow-x");
      }
    });

    test("analytics calendar: switching the range animates the new bars", async ({ page, api }) => {
      await visit(page, api, "/analytics?view=calendar&range=6", ".calendar-bar-fill");
      await page.waitForTimeout(settleMs);
      const settledRows = (await rows(page)).filter(row => row.calendarBarCount > 0);
      const settled = settledRows.at(-1).calendarBarHeight;
      const mark = (await rows(page)).length;
      await page.getByRole("button", { name: "3 Bulan", exact: true }).click();
      await page.waitForTimeout(settleMs);
      const changed = (await rows(page)).slice(mark).filter(row => row.calendarBarCount > 0);
      const switched = changed.filter(row => row.calendarBarCount === 3);
      expect(settled > 0 && changed.at(-1).calendarBarHeight > 0, "calendar bars rendered").toBe(true);
      expect(settledRows.at(-1).calendarBarCount, "six months render before the switch").toBe(6);
      expect(changed.at(-1).calendarBarCount, "three months render after the switch").toBe(3);
      expect(switched.length, "the three-month bars were sampled after the switch").toBeGreaterThan(0);
      const finalRange = switched.at(-1).calendarBarHeight;
      const animations = await animationNames(page);
      if (reduced) {
        expect(switched.every(row => row.calendarBarHeight === finalRange), "calendar bars are static once shown").toBe(true);
        expect(animations.some(name => name.startsWith("bar-grow")), "no css bar animation starts").toBe(false);
      } else if (!starved(switched)) {
        expect(switched.filter(row => row.calendarBarHeight > 0 && row.calendarBarHeight !== finalRange).length, "switching the range animates the new bars").toBeGreaterThanOrEqual(3);
        expect(animations, "calendar bars run their grow animation").toContain("bar-grow-y");
      } else {
        const landed = switched.findIndex(row => row.calendarBarHeight === finalRange);
        expect(landed >= 0 && switched.slice(landed).every(row => row.calendarBarHeight === finalRange), "once the new bars are in place they never move").toBe(true);
      }
    });
  });
}

test.describe("assistive technology", () => {
  test.use({ reducedMotion: "no-preference" });

  test("a counting hero is hidden from screen readers and its final text is always present", async ({ page, api }) => {
    chartApi(api);
    await page.goto("/", { waitUntil: "domcontentloaded" });
    const hero = page.locator(".home-hero-amount");
    await hero.waitFor();
    await expect(hero.locator("[aria-hidden='true']"), "the animated frames are hidden").toHaveCount(1);
    await expect(hero.locator(".visually-hidden"), "the exact value is always readable").toHaveText(heroText);
  });
});
