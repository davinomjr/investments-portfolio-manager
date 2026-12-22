import { describe, expect, it } from "vitest";
import { biggestIncreases, categoryColumns, categoryRows, monthsUsedNote } from "./cashflow-categories";
import { NO_VALUE } from "./cashflow-format";
import { DELTA_FLAG, type CategoriesReport, type CategoryMonthCell, type CategoryRow, type Delta } from "./cashflow-types";

const GOOD_TONE = "text-emerald-300";
const BAD_TONE = "text-rose-300";
const MUTED_TONE = "text-white/45";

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
    expect(rows[0].average).toBe("R$ 1.234");
  });

  it("colours cells by flag, not by the sign of the percentage", () => {
    const rows = categoryRows(
      report({
        categories: [
          category("Rent", [
            cell("2026-01", 1_000, delta({ flag: DELTA_FLAG.GOOD, pct: 5 })),
            cell("2026-02", 1_000, delta({ flag: DELTA_FLAG.BAD, pct: -5 })),
            cell("2026-03", 1_000, delta({ flag: DELTA_FLAG.NONE, pct: 40 })),
          ]),
        ],
      }),
    );
    expect(rows[0].cells.map((c) => c.tone)).toEqual([GOOD_TONE, BAD_TONE, MUTED_TONE]);
  });

  it("leaves a new month uncoloured whatever its flag", () => {
    const rows = categoryRows(
      report({
        categories: [category("Travel", [cell("2026-01", 50_000, delta({ flag: DELTA_FLAG.BAD, is_new: true, pct: null }))])],
      }),
    );
    expect(rows[0].cells[0]).toEqual({ text: "R$ 500", tone: MUTED_TONE });
  });

  it("shows the dash and no colour for a month the category has no cell for", () => {
    const rows = categoryRows(
      report({
        categories: [category("Gym", [cell("2026-01", 900_000, delta({ flag: DELTA_FLAG.BAD, pct: 50 }))])],
      }),
    );
    expect(rows[0].cells).toEqual([
      { text: "R$ 9.000", tone: BAD_TONE },
      { text: NO_VALUE, tone: MUTED_TONE },
      { text: NO_VALUE, tone: MUTED_TONE },
    ]);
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
      { text: "+12%", tone: BAD_TONE },
      { text: "-10%", tone: GOOD_TONE },
      { text: "new", tone: MUTED_TONE },
    ]);
  });
});

describe("biggestIncreases", () => {
  it("is empty when there are none", () => {
    expect(biggestIncreases(report())).toEqual([]);
  });

  it("keeps the API order and takes at most three", () => {
    const items = biggestIncreases(
      report({
        biggest_increases: [
          { category: "A", increase_cents: 400_000 },
          { category: "B", increase_cents: 300_000 },
          { category: "C", increase_cents: 200_000 },
          { category: "D", increase_cents: 100_000 },
        ],
      }),
    );
    expect(items.map((i) => i.category)).toEqual(["A", "B", "C"]);
  });

  it("skips zero and negative increases", () => {
    const items = biggestIncreases(
      report({
        biggest_increases: [
          { category: "A", increase_cents: 0 },
          { category: "B", increase_cents: -5_000 },
          { category: "C", increase_cents: 123_400 },
        ],
      }),
    );
    expect(items).toEqual([{ category: "C", text: "R$ 1.234 more than usual" }]);
  });

  it("returns fewer than three when there are fewer positive increases", () => {
    const items = biggestIncreases(
      report({
        biggest_increases: [
          { category: "A", increase_cents: 5_000 },
          { category: "B", increase_cents: 0 },
        ],
      }),
    );
    expect(items).toEqual([{ category: "A", text: "R$ 50 more than usual" }]);
  });
});

describe("monthsUsedNote", () => {
  it.each([
    [6, null],
    [7, null],
    [5, "Average uses the last 5 full months"],
    [2, "Average uses the last 2 full months"],
    [1, "Average uses the last 1 full month"],
    [0, "No full months yet"],
  ])("months used %i gives %s", (monthsUsed, want) => {
    expect(monthsUsedNote(monthsUsed)).toBe(want);
  });
});
