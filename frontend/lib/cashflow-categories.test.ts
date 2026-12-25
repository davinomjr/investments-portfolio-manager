import { describe, expect, it } from "vitest";
import { biggestIncreases, categoryColumns, categoryRows, monthsUsedNote } from "./cashflow-categories";
import { BAD_TEXT_CLASS, GOOD_TEXT_CLASS, MUTED_TEXT_CLASS } from "./cashflow-style";
import { DELTA_FLAG, type CategoriesReport, type CategoryMonthCell, type CategoryRow, type Delta } from "./cashflow-types";

const DEFAULT_TONE = "";
// The last-month column keeps deltaTone's muted class.
const DELTA_MUTED_TONE = "text-white/45";
const MONTHS = ["2026-01", "2026-02", "2026-03"];

function delta(overrides: Partial<Delta> = {}): Delta {
  return { flag: DELTA_FLAG.NONE, is_new: false, pct: 0, ...overrides };
}

function cell(month: string, cents: number, cellDelta: Delta = delta()): CategoryMonthCell {
  return { month, cents, delta: cellDelta };
}

function category(name: string, months: CategoryMonthCell[], overrides: Partial<CategoryRow> = {}): CategoryRow {
  return { category: name, months, average_cents: 0, last_month_delta: delta(), ...overrides };
}

function report(overrides: Partial<CategoriesReport> = {}): CategoriesReport {
  return { months_used: MONTHS.length, months: MONTHS, categories: [], biggest_increases: [], ...overrides };
}

describe("categoryColumns", () => {
  it("labels each month with the short name and two-digit year, oldest first", () => {
    const columns = categoryColumns(report({ months: ["2025-12", "2026-01"] }));
    expect(columns).toEqual([
      { month: "2025-12", label: "Dec 25" },
      { month: "2026-01", label: "Jan 26" },
    ]);
  });

  it("is empty when there are no months", () => {
    expect(categoryColumns(report({ months: [], months_used: 0 }))).toEqual([]);
  });
});

describe("categoryRows", () => {
  it("is empty when there are no categories", () => {
    expect(categoryRows(report())).toEqual([]);
  });

  it("gives one cell per report month with money text", () => {
    const rows = categoryRows(
      report({
        categories: [
          category("Groceries", [cell("2026-01", 70_000), cell("2026-02", 123_400), cell("2026-03", 0)], {
            average_cents: 123_400,
          }),
        ],
      }),
    );
    expect(rows).toHaveLength(1);
    expect(rows[0].name).toBe("Groceries");
    expect(rows[0].cells.map((c) => c.text)).toEqual(["R$ 700", "R$ 1.234", "R$ 0"]);
    expect(rows[0].cells.map((c) => c.month)).toEqual(MONTHS);
    expect(rows[0].average).toEqual({ text: "R$ 1.234", money: true });
  });

  it("marks every month cell and the average as money, and no difference", () => {
    const rows = categoryRows(
      report({
        categories: [category("Rent", [cell("2026-01", 1_000, delta({ pct: 5 }))], { last_month_delta: delta({ pct: 5 }) })],
      }),
    );
    expect(rows[0].cells.map((c) => c.money)).toEqual([true]);
    expect(rows[0].average.money).toBe(true);
    expect(rows[0].last).not.toHaveProperty("money");
  });

  it.each([
    ["good flag, positive amount", 1_000, DELTA_FLAG.GOOD, { glyph: "▼", label: "below average", tone: GOOD_TEXT_CLASS }],
    ["bad flag, positive amount", 1_000, DELTA_FLAG.BAD, { glyph: "▲", label: "above average", tone: BAD_TEXT_CLASS }],
    ["good flag, zero amount", 0, DELTA_FLAG.GOOD, { glyph: "▼", label: "below average", tone: GOOD_TEXT_CLASS }],
    ["bad flag, negative amount", -1_000, DELTA_FLAG.BAD, { glyph: "▲", label: "above average", tone: BAD_TEXT_CLASS }],
    ["no flag, positive amount", 1_000, DELTA_FLAG.NONE, null],
    ["no flag, negative amount", -1_000, DELTA_FLAG.NONE, null],
  ])("gives the arrow by flag alone for %s", (_name, cents, flag, want) => {
    const rows = categoryRows(report({ categories: [category("Rent", [cell("2026-01", cents, delta({ flag, pct: 5 }))])] }));
    expect(rows[0].cells[0].arrow).toEqual(want);
  });

  it("colours only the arrow, never the amount text", () => {
    const rows = categoryRows(
      report({
        categories: [
          category("Rent", [
            cell("2026-01", 1_000, delta({ flag: DELTA_FLAG.GOOD, pct: -5 })),
            cell("2026-02", -1_000, delta({ flag: DELTA_FLAG.BAD, pct: 5 })),
            cell("2026-03", 1_000, delta({ flag: DELTA_FLAG.NONE, pct: 40 })),
          ]),
        ],
      }),
    );
    expect(rows[0].cells.map((c) => c.arrow?.tone ?? DEFAULT_TONE)).toEqual([GOOD_TEXT_CLASS, BAD_TEXT_CLASS, DEFAULT_TONE]);
    expect(rows[0].cells.map((c) => c.text)).toEqual(["R$ 10", "-R$ 10", "R$ 10"]);
  });

  it("gives a new month no arrow and the default text colour whatever its flag", () => {
    const rows = categoryRows(
      report({
        categories: [category("Travel", [cell("2026-01", 50_000, delta({ flag: DELTA_FLAG.BAD, is_new: true, pct: null }))])],
      }),
    );
    expect(rows[0].cells[0]).toEqual({ month: "2026-01", text: "R$ 500", money: true, arrow: null });
  });

  it("gives the last-month difference text and tone from its delta", () => {
    const rows = categoryRows(
      report({
        categories: [
          category("Fuel", [], { last_month_delta: delta({ flag: DELTA_FLAG.BAD, pct: 12.4 }) }),
          category("Fees", [], { last_month_delta: delta({ flag: DELTA_FLAG.GOOD, pct: -10 }) }),
          category("Books", [], { last_month_delta: delta({ is_new: true, flag: DELTA_FLAG.BAD, pct: null }) }),
        ],
      }),
    );
    expect(rows.map((r) => r.last)).toEqual([
      { text: "+12%", tone: BAD_TEXT_CLASS },
      { text: "-10%", tone: GOOD_TEXT_CLASS },
      { text: "new", tone: DELTA_MUTED_TONE },
    ]);
  });
});

describe("biggestIncreases", () => {
  it("is empty when there are none", () => {
    expect(biggestIncreases(report())).toEqual([]);
  });

  it("maps the API list as received", () => {
    const items = biggestIncreases(
      report({
        biggest_increases: [
          { category: "A", increase_cents: 400_000 },
          { category: "B", increase_cents: 123_400 },
        ],
      }),
    );
    expect(items).toEqual([
      { category: "A", amount: "R$ 4.000", amountMoney: true, suffix: " more than usual" },
      { category: "B", amount: "R$ 1.234", amountMoney: true, suffix: " more than usual" },
    ]);
  });
});

describe("monthsUsedNote", () => {
  it.each([
    [6, null],
    [5, "Average uses the last 5 full months"],
    [2, "Average uses the last 2 full months"],
    [1, "Average uses the last 1 full month"],
  ])("months used %i gives %s", (monthsUsed, want) => {
    expect(monthsUsedNote(monthsUsed)).toBe(want);
  });
});
