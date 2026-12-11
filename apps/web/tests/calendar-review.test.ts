import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { OTHER_CATEGORY_COLOR } from "../app/lib/categoryColors.js";
import { addMonths, calendarCategoryView, calendarErrorMessage, calendarKpiCells, calendarPeriodLabel, calendarTransactionHref, calendarVerdict, currentMonthKey, firstActiveMonth, hasActivity, hasRefunds, monthChoices, monthName, monthRowLabel, monthSpan, nextMonthKey, rangeSummary, validateCustomRange } from "../app/lib/calendarReview.js";

const october = new Date("2026-10-02T05:00:00Z");
const pad = value => String(value).padStart(2, "0");
const monthKey = (year, month) => `${year}-${pad(month)}`;

function oracleAddMonths(year, month, delta) {
  const total = year * 12 + (month - 1) + delta;
  return `${String(Math.floor(total / 12)).padStart(4, "0")}-${pad((total % 12) + 1)}`;
}

function oracleMonthName(key) {
  const [year, month] = key.split("-").map(Number);
  const names = ["Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"];
  return `${names[month - 1]} ${year}`;
}

const SHORT_ID_MONTH = { 1: "Jan", 2: "Feb", 3: "Mar", 4: "Apr", 5: "Mei", 6: "Jun", 7: "Jul", 8: "Agu", 9: "Sep", 10: "Okt", 11: "Nov", 12: "Des" };

function oracleShort(key) {
  const [year, month] = key.split("-").map(Number);
  return `${SHORT_ID_MONTH[month]} ${String(year).slice(2)}`;
}

const monthGen = gen.record({
  year: gen.int({ min: 2024, max: 2030 }),
  month: gen.int({ min: 1, max: 12 }),
  delta: gen.int({ min: -36, max: 36 }),
});

propTest("addMonths shifts a month key by pure month arithmetic", property(monthGen, (value) => {
  const key = monthKey(value.year, value.month);
  expect(addMonths(key, value.delta)).toBe(oracleAddMonths(value.year, value.month, value.delta));
  expect(monthSpan(key, addMonths(key, value.delta))).toBe(value.delta + 1);
}).example([{ year: 2026, month: 1, delta: -1 }]));

propTest("the running month follows Jakarta time, including across the UTC date line", property(gen.constant(0), () => {
  expect(currentMonthKey(october)).toBe("2026-10");
  expect(currentMonthKey(new Date("2026-09-30T18:00:00Z"))).toBe("2026-10");
  expect(currentMonthKey(new Date("2026-09-30T16:59:00Z"))).toBe("2026-09");
  expect(nextMonthKey(new Date("2026-12-15T00:00:00Z"))).toBe("2027-01");
  expect(addMonths("2026-01", -1)).toBe("2025-12");
  expect(monthSpan("2024-12", "2026-11")).toBe(24);
  expect(monthSpan("2026-07", "2026-07")).toBe(1);
}));

propTest("currentMonthKey follows the Jakarta calendar day for any instant", property(gen.int({ min: 0, max: 200000000 }), (minutes) => {
  const instant = new Date(Date.UTC(2020, 0, 1) + minutes * 60000);
  const jakarta = new Date(instant.getTime() + 7 * 3600000);
  const expected = `${jakarta.getUTCFullYear()}-${pad(jakarta.getUTCMonth() + 1)}`;
  expect(currentMonthKey(instant)).toBe(expected);
  const next = nextMonthKey(instant);
  expect(next).toBe(addMonths(expected, 1));
}));

const rangeGen = gen.record({
  fromYear: gen.int({ min: 2023, max: 2028 }),
  fromMonth: gen.int({ min: 1, max: 12 }),
  span: gen.int({ min: -3, max: 30 }),
});

propTest("a custom range is validated beside its fields with the API rules", property(rangeGen, (value) => {
  const from = monthKey(value.fromYear, value.fromMonth);
  const to = oracleAddMonths(value.fromYear, value.fromMonth, value.span);
  const span = monthSpan(from, to);
  expect(span).toBe(value.span + 1);
  const message = validateCustomRange(from, to, october);
  const toAfterNext = to > "2026-11";
  if (value.span < 0) expect(message).toMatch(/sebelum atau sama dengan/);
  else if (value.span + 1 > 24) expect(message).toMatch(/paling lama 24 bulan/);
  else if (toAfterNext) expect(message).toMatch(/paling jauh bulan depan/);
  else expect(message).toBe("");
}).example([{ fromYear: 2026, fromMonth: 7, span: 2 }]));

propTest("custom range validation pins the original cases", property(gen.constant(0), () => {
  expect(validateCustomRange("2026-07", "2026-09", october)).toBe("");
  expect(validateCustomRange("2026-09", "2026-11", october)).toBe("");
  expect(validateCustomRange("2024-12", "2026-11", october)).toBe("");
  expect(validateCustomRange("", "2026-09", october)).toMatch(/Isi bulan mulai dan bulan selesai/);
  expect(validateCustomRange("2026-07", "", october)).toMatch(/Isi bulan mulai dan bulan selesai/);
  expect(validateCustomRange("2026-13", "2026-09", october)).toMatch(/Isi bulan mulai/);
  expect(validateCustomRange("2026-09", "2026-07", october)).toMatch(/sebelum atau sama dengan/);
  expect(validateCustomRange("2024-11", "2026-11", october)).toMatch(/paling lama 24 bulan/);
  expect(validateCustomRange("2026-09", "2026-12", october)).toMatch(/paling jauh bulan depan/);
  expect(validateCustomRange(undefined, undefined, october)).toMatch(/Isi bulan mulai/);
}));

propTest("API reasons become guidance and the cause is never swallowed", property(gen.constantFrom(
  "custom range must span 1 to 24 months",
  "invalid from month",
  "invalid to month",
  "from and to months are both required",
  "range must be 3, 6, or 12 months",
  "something new",
), (reason) => {
  const mapped = calendarErrorMessage(400, reason);
  expect(mapped).not.toBe(reason);
  expect(mapped).not.toMatch(/custom range|invalid from month/);
  expect(mapped.length).toBeGreaterThan(0);
}).example(["custom range must span 1 to 24 months"]));

propTest("calendar error messages pin the original cases", property(gen.constant(0), () => {
  expect(calendarErrorMessage(400, "custom range must span 1 to 24 months")).toMatch(/1 sampai 24 bulan/);
  expect(calendarErrorMessage(400, "invalid from month")).toMatch(/Bulan mulai tidak valid/);
  expect(calendarErrorMessage(400, "from and to months are both required")).toMatch(/Isi bulan mulai/);
  expect(calendarErrorMessage(400, "something new")).toMatch(/Rentang tidak dapat dipakai/);
  expect(calendarErrorMessage(500, undefined)).toMatch(/belum dapat dimuat/);
  expect(calendarErrorMessage(500, "boom")).toMatch(/belum dapat dimuat/);
  expect(calendarErrorMessage(400, "custom range must span 1 to 24 months")).not.toMatch(/custom range/);
}));

const amountGen = gen.record({
  income: gen.int({ min: -2, max: 20000000 }),
  expense: gen.int({ min: -2, max: 20000000 }),
  refund: gen.int({ min: -2, max: 20000000 }),
});

propTest("zero-filled months are marked and the running month says so", property(amountGen, gen.constantFrom("2026-09", "2026-10", "2026-11", "2025-12"), (value, period) => {
  const item = { income: String(value.income), expense: String(value.expense), refund: String(value.refund), netCashflow: "0" };
  const expected = [value.income, value.expense, value.refund].some(amount => Number(amount) !== 0);
  expect(hasActivity(item)).toBe(expected);
  expect(hasActivity({})).toBe(false);
  expect(hasActivity(null)).toBe(false);
  const label = monthRowLabel(period, october);
  expect(label.endsWith(" · berjalan")).toBe(period === "2026-10");
  expect(label.startsWith(oracleShort(period))).toBe(true);
}).example([{ income: 0, expense: 0, refund: 250 }, "2026-10"]));

propTest("months before the first transaction collapse into one line, and the refund column only appears when it has a value", property(gen.constant(0), () => {
  const months = [
    { period: "2026-06", income: "0", expense: "0", refund: "0", netCashflow: "0" },
    { period: "2026-07", income: "0", expense: "0", refund: "0", netCashflow: "0" },
    { period: "2026-08", income: "12500000", expense: "8100000", refund: "0", netCashflow: "4400000" },
    { period: "2026-09", income: "12500000", expense: "2590000", refund: "0", netCashflow: "9910000" },
  ];
  expect(firstActiveMonth(months)).toBe(2);
  expect(firstActiveMonth(months.slice(2))).toBe(0);
  expect(firstActiveMonth([{ period: "2026-06", income: "0", expense: "0" }])).toBe(-1);
  expect(firstActiveMonth([])).toBe(-1);
  expect(firstActiveMonth()).toBe(-1);
  expect(hasRefunds(months)).toBe(false);
  expect(hasRefunds([{ refund: "0" }, { refund: "250" }])).toBe(true);
  expect(hasRefunds([{ period: "2026-08" }])).toBe(false);
  expect(hasRefunds([])).toBe(false);
}));

propTest("firstActiveMonth and hasRefunds follow the activity oracle over generated months", property(gen.array(gen.record({
  income: gen.int({ min: 0, max: 1 }),
  expense: gen.int({ min: 0, max: 1 }),
  refund: gen.int({ min: 0, max: 1 }),
}), { maxLength: 6 }), (flags) => {
  const items = flags.map(flag => ({ income: String(flag.income), expense: String(flag.expense), refund: String(flag.refund) }));
  const expectedFirst = items.findIndex(item => [item.income, item.expense, item.refund].some(amount => Number(amount) !== 0));
  expect(firstActiveMonth(items)).toBe(expectedFirst);
  expect(hasRefunds(items)).toBe(items.some(item => Number(item.refund) !== 0));
}));

propTest("calendar KPI cells format served summary fields and handle zero active months cleanly", property(gen.constant(0), () => {
  const cells = calendarKpiCells({
    income: "36800000",
    expense: "17890000",
    refund: "0",
    netCashflow: "18910000",
    months: 3,
    averageMonthlyExpenseRounded: "5963333",
    peakMonth: "2026-08",
    peakMonthExpense: "8100000",
  }, "Mei – Okt 2026");
  expect(cells.length).toBe(4);
  expect(cells[0].lead).toBe(true);
  expect(cells[0].label).toBe("Pengeluaran bersih · Mei – Okt 2026");
  expect(cells[0].value).toMatch(/17\.890\.000/);
  expect(cells[0].verdict).toMatch(/Rata-rata .*5\.963\.333 per bulan; tertinggi Agustus 2026, .*8\.100\.000\./);
  expect(cells[1].value).toMatch(/36\.800\.000/);
  expect(cells[2].value).toMatch(/^\+.*18\.910\.000/);
  expect(cells[3].value).toMatch(/5\.963\.333/);
  expect(cells[3].sub).toBe("3 bulan aktif");

  const empty = calendarKpiCells({
    income: "0",
    expense: "0",
    refund: "0",
    netCashflow: "0",
    months: 0,
    averageMonthlyExpenseRounded: "0",
    peakMonth: null,
    peakMonthExpense: null,
  }, "Mei – Okt 2026");
  expect(empty.length).toBe(4);
  expect(empty[0].verdict).toBeUndefined();
  expect(empty[0].emptyComparison).toMatch(/Belum ada transaksi terkonfirmasi/);
  expect(empty[3].value).toBe("—");
  expect(calendarVerdict({ months: 0 })).toBe("");
  expect(calendarVerdict(null)).toBe("");
  expect(calendarKpiCells(null)).toEqual([]);

  const incomeOnly = calendarVerdict({
    income: "24000000",
    expense: "0",
    months: 2,
    averageMonthlyExpenseRounded: "0",
    peakMonth: "2026-09",
    peakMonthExpense: "0",
  });
  expect(incomeOnly).toMatch(/^Rata-rata .*0 per bulan\.$/);
  expect(incomeOnly).not.toMatch(/tertinggi/i);
  expect(calendarVerdict({ months: 2, averageMonthlyExpenseRounded: "0", peakMonth: "2026-09", peakMonthExpense: null })).not.toMatch(/tertinggi/i);
}));

propTest("calendarVerdict includes the peak clause only for a non-zero peak expense", property(gen.int({ min: 0, max: 3 }), gen.oneOf(gen.constant("0"), gen.constant("8100000"), gen.constant(null), gen.constant("")), (months, peakExpense) => {
  const verdict = calendarVerdict({ months, averageMonthlyExpenseRounded: "5963333", peakMonth: "2026-08", peakMonthExpense: peakExpense });
  if (!(months > 0)) expect(verdict).toBe("");
  else if (peakExpense && String(peakExpense) !== "0") expect(verdict).toMatch(/tertinggi Agustus 2026/);
  else expect(verdict).not.toMatch(/tertinggi/i);
}));

propTest("calendar transaction links omit an empty cycle param and preserve a reviewed cycle when set", property(gen.constant(0), () => {
  expect(calendarTransactionHref({ from: "2026-05", to: "2026-10", cycle: "" })).toBe("/transactions?from=2026-05-01&to=2026-10-31&status=CONFIRMED&type=SPENDING");
  expect(calendarTransactionHref({ from: "2026-05", to: "2026-10", cycle: "" }, { merchantId: "m-1" })).toBe("/transactions?from=2026-05-01&to=2026-10-31&status=CONFIRMED&type=SPENDING&merchantId=m-1");
  expect(calendarTransactionHref({ from: "2026-05", to: "2026-10", cycle: "2026-08-26" }, { merchantId: "m-1" })).toBe("/transactions?from=2026-05-01&to=2026-10-31&status=CONFIRMED&type=SPENDING&merchantId=m-1&cycle=2026-08-26");
  expect(calendarTransactionHref({ from: "bad", to: "2026-10", cycle: "" })).toBe("/transactions");
  expect(calendarTransactionHref({ from: "2026-05", to: "2026-10", cycle: "" }, { merchantId: "" })).toBe("/transactions?from=2026-05-01&to=2026-10-31&status=CONFIRMED&type=SPENDING");
}));

propTest("calendar transaction href spans the inclusive month range for generated months", property(monthGen, (value) => {
  const from = monthKey(value.year, value.month);
  const to = oracleAddMonths(value.year, value.month, Math.max(0, value.delta));
  const href = calendarTransactionHref({ from, to, cycle: "" });
  const query = new URLSearchParams(href.slice(href.indexOf("?")));
  expect(query.get("from")).toBe(`${from}-01`);
  expect(query.get("status")).toBe("CONFIRMED");
  expect(query.get("type")).toBe("SPENDING");
  expect(query.has("cycle")).toBe(false);
  const toMonthEnd = `${to}-${pad(new Date(Date.UTC(Number(to.slice(0, 4)), Number(to.slice(5, 7)), 0)).getUTCDate())}`;
  expect(query.get("to")).toBe(toMonthEnd);
}));

propTest("calendar category view keeps the server order without summing a remainder in JS", property(gen.constant(0), () => {
  const items = Array.from({ length: 12 }, (_, index) => ({
    id: `cat-${index}`,
    name: `Kategori ${index}`,
    amount: String((12 - index) * 100000),
    share: "0.08",
  }));
  const { rows } = calendarCategoryView(items);
  expect(rows.length).toBe(12);
  expect(rows.map(row => row.name)).toEqual(items.map(item => item.name));
  expect(rows[0].length).toBe(1);
  expect(rows[0].shareOfExpense).toBe("0.08");
  expect(rows[6].color).toBe(OTHER_CATEGORY_COLOR);
  expect(calendarCategoryView([]).rows.length).toBe(0);
  expect(calendarCategoryView(null).rows.length).toBe(0);
}));

propTest("calendar category view preserves order and scales lengths to the peak amount", property(gen.array(gen.record({
  name: gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }),
  amount: gen.int({ min: 0, max: 1000000 }),
}), { maxLength: 8 }), (items) => {
  const rows = calendarCategoryView(items.map((item, index) => ({ id: `c-${index}`, name: item.name, amount: String(item.amount), share: "0.1" }))).rows;
  expect(rows.map(row => row.name)).toEqual(items.map(item => item.name));
  const peak = items.reduce((max, item) => Math.max(max, item.amount), 0);
  rows.forEach((row, index) => {
    expect(row.length).toBe(peak > 0 ? Math.min(1, items[index].amount / peak) : 0);
    expect(row.shareOfExpense).toBe("0.1");
  });
}));

propTest("a one-month range is named once, not twice, and period button labels drop duplicate years", property(monthGen, (value) => {
  const from = monthKey(value.year, value.month);
  const toSame = oracleAddMonths(value.year, value.month, 0);
  expect(rangeSummary(from, toSame)).toBe(oracleShort(from));
  const toNext = oracleAddMonths(value.year, value.month, 1);
  expect(rangeSummary(from, toNext)).toBe(`${oracleShort(from)} sampai ${oracleShort(toNext)}`);
  const sameYear = oracleAddMonths(value.year, value.month, 2);
  const fromMonthText = SHORT_ID_MONTH[value.month];
  const toParts = sameYear.split("-").map(Number);
  if (toParts[0] === value.year) expect(calendarPeriodLabel(from, sameYear)).toBe(`${fromMonthText} – ${SHORT_ID_MONTH[toParts[1]]} ${value.year}`);
  else expect(calendarPeriodLabel(from, sameYear)).toBe(`${fromMonthText} ${value.year} – ${SHORT_ID_MONTH[toParts[1]]} ${toParts[0]}`);
  expect(calendarPeriodLabel(from, from)).toBe(`${fromMonthText} ${value.year}`);
}).example([{ year: 2026, month: 9, delta: 0 }]));

propTest("period labels pin the original cases", property(gen.constant(0), () => {
  expect(rangeSummary("2026-09", "2026-09")).toBe("Sep 26");
  expect(rangeSummary("2026-08", "2026-09")).toBe("Agu 26 sampai Sep 26");
  expect(calendarPeriodLabel("2026-05", "2026-10")).toBe("Mei – Okt 2026");
  expect(calendarPeriodLabel("2025-11", "2026-04")).toBe("Nov 2025 – Apr 2026");
  expect(calendarPeriodLabel("2026-09", "2026-09")).toBe("Sep 2026");
  expect(calendarPeriodLabel("bad", "2026-09")).toBe("");
}));

propTest("range months are offered by Indonesian name, newest first, and an older chosen month stays selectable", property(monthGen, gen.constantFrom("2022-05", "bad", "2022-05"), (value, extra) => {
  const latest = monthKey(value.year, value.month);
  expect(monthName(latest)).toBe(oracleMonthName(latest));
  const choices = monthChoices(latest);
  expect(choices.length).toBe(36);
  expect(choices[0]).toEqual({ value: latest, label: oracleMonthName(latest) });
  expect(choices.at(-1)?.value).toBe(oracleAddMonths(value.year, value.month, -35));
  choices.forEach((choice, index) => {
    expect(choice.value).toBe(oracleAddMonths(value.year, value.month, -index));
    expect(choice.label).toBe(oracleMonthName(choice.value));
  });
  const withOld = monthChoices(latest, extra);
  const valid = /^\d{4}-(0[1-9]|1[0-2])$/.test(extra);
  const inWindow = choices.some(choice => choice.value === extra);
  expect(withOld.length).toBe(36 + (valid && !inWindow ? 1 : 0));
  if (valid && !inWindow) expect(withOld.at(-1)).toEqual({ value: extra, label: oracleMonthName(extra) });
}).example([{ year: 2026, month: 12, delta: 0 }, "2022-05"]));

propTest("month choices pin the original cases", property(gen.constant(0), () => {
  expect(monthName("2026-06")).toBe("Juni 2026");
  expect(monthName("2026-11")).toBe("November 2026");
  const choices = monthChoices("2026-12");
  expect(choices.length).toBe(36);
  expect(choices[0]).toEqual({ value: "2026-12", label: "Desember 2026" });
  expect(choices.at(-1)?.value).toBe("2024-01");
  const withOld = monthChoices("2026-12", "2022-05", "not-a-month");
  expect(withOld.length).toBe(37);
  expect(withOld.at(-1)).toEqual({ value: "2022-05", label: "Mei 2022" });
}));
