import { describe, expect, it } from "vitest";
import { detailRows, monthColumns, tableRows, TWELVE_MONTH_ROW } from "./cashflow-twelve-months";
import { NO_VALUE } from "./cashflow-format";
import type { MonthSummary } from "./cashflow-types";


function month(overrides: Partial<MonthSummary> = {}): MonthSummary {
  return {
    month: "2026-03",
    current: false,
    full: true,
    accounts_covered: 3,
    accounts_in_scope: 3,
    income_cents: 1_230_000,
    salary_cents: 1_000_000,
    rsu_cents: 150_000,
    other_income_cents: 80_000,
    spending_cents: 700_000,
    surplus_cents: 530_000,
    invested_net_cents: 300_000,
    into_liquidity_net_cents: 100_000,
    left_in_accounts_cents: 130_000,
    investment_income_cents: 25_000,
    savings_rate: 0.431,
    ...overrides,
  };
}

function rowOf(rows: ReturnType<typeof tableRows>, key: string) {
  const row = rows.find((candidate) => candidate.key === key);
  if (row === undefined) throw new Error(`missing row ${key}`);
  return row;
}

describe("monthColumns", () => {
  it("labels each month as short name and two-digit year, oldest first", () => {
    const columns = monthColumns([month({ month: "2025-12" }), month({ month: "2026-01" })]);
    expect(columns.map((column) => column.label)).toEqual(["Dec 25", "Jan 26"]);
    expect(columns.map((column) => column.month)).toEqual(["2025-12", "2026-01"]);
  });

  it("flags the current month", () => {
    const columns = monthColumns([month({ month: "2026-02" }), month({ month: "2026-03", current: true })]);
    expect(columns.map((column) => column.current)).toEqual([false, true]);
  });

  it.each([
    ["covered below scope", 2, 3, "2 of 3 accounts"],
    ["all covered", 3, 3, null],
    ["covered above scope", 4, 3, null],
  ])("coverage note when %s", (_name, covered, inScope, want) => {
    const [column] = monthColumns([month({ accounts_covered: covered, accounts_in_scope: inScope })]);
    expect(column.coverageNote).toBe(want);
  });
});

describe("tableRows", () => {
  it("lists rows in the table order with sub-rows nested under their parent", () => {
    const rows = tableRows([month()]);
    expect(rows.map((row) => [row.key, row.depth])).toEqual([
      [TWELVE_MONTH_ROW.INCOME, 0],
      [TWELVE_MONTH_ROW.SALARY, 1],
      [TWELVE_MONTH_ROW.RSU, 1],
      [TWELVE_MONTH_ROW.OTHER_INCOME, 1],
      [TWELVE_MONTH_ROW.SPENDING, 0],
      [TWELVE_MONTH_ROW.SURPLUS, 0],
      [TWELVE_MONTH_ROW.INVESTED, 1],
      [TWELVE_MONTH_ROW.INTO_LIQUIDITY, 1],
      [TWELVE_MONTH_ROW.LEFT_IN_ACCOUNTS, 1],
      [TWELVE_MONTH_ROW.SAVINGS_RATE, 0],
      [TWELVE_MONTH_ROW.INVESTMENT_INCOME, 0],
    ]);
  });

  it("marks only investment income as muted", () => {
    const muted = tableRows([month()])
      .filter((row) => row.muted)
      .map((row) => row.key);
    expect(muted).toEqual([TWELVE_MONTH_ROW.INVESTMENT_INCOME]);
  });

  it("formats money in thousands and the savings rate as a ratio", () => {
    const rows = tableRows([month()]);
    expect(rowOf(rows, TWELVE_MONTH_ROW.INCOME).cells.map((cell) => cell.text)).toEqual(["12,3k"]);
    expect(rowOf(rows, TWELVE_MONTH_ROW.SAVINGS_RATE).cells.map((cell) => cell.text)).toEqual(["43,1%"]);
  });

  it("shows the dash for a null savings rate", () => {
    const rows = tableRows([month({ savings_rate: null })]);
    expect(rowOf(rows, TWELVE_MONTH_ROW.SAVINGS_RATE).cells.map((cell) => cell.text)).toEqual([NO_VALUE]);
  });

  it("shows a negative surplus with a minus sign", () => {
    const rows = tableRows([month({ surplus_cents: -50_000 })]);
    expect(rowOf(rows, TWELVE_MONTH_ROW.SURPLUS).cells.map((cell) => cell.text)).toEqual(["-0,5k"]);
  });

  it("keeps one cell per month in order", () => {
    const rows = tableRows([month({ month: "2026-02", income_cents: 100_000 }), month({ month: "2026-03", income_cents: 200_000 })]);
    expect(rowOf(rows, TWELVE_MONTH_ROW.INCOME).cells.map((cell) => cell.text)).toEqual(["1,0k", "2,0k"]);
  });
});

describe("money flags", () => {
  it.each([
    { key: TWELVE_MONTH_ROW.INCOME, want: true },
    { key: TWELVE_MONTH_ROW.SALARY, want: true },
    { key: TWELVE_MONTH_ROW.RSU, want: true },
    { key: TWELVE_MONTH_ROW.OTHER_INCOME, want: true },
    { key: TWELVE_MONTH_ROW.SPENDING, want: true },
    { key: TWELVE_MONTH_ROW.SURPLUS, want: true },
    { key: TWELVE_MONTH_ROW.INVESTED, want: true },
    { key: TWELVE_MONTH_ROW.INTO_LIQUIDITY, want: true },
    { key: TWELVE_MONTH_ROW.LEFT_IN_ACCOUNTS, want: true },
    { key: TWELVE_MONTH_ROW.INVESTMENT_INCOME, want: true },
    { key: TWELVE_MONTH_ROW.SAVINGS_RATE, want: false },
  ])("table cells of $key money: $want", ({ key, want }) => {
    const rows = tableRows([month()]);
    expect(rowOf(rows, key).cells[0].money).toBe(want);
  });

  it.each([
    { key: TWELVE_MONTH_ROW.INCOME, want: true },
    { key: TWELVE_MONTH_ROW.INVESTMENT_INCOME, want: true },
    { key: TWELVE_MONTH_ROW.SAVINGS_RATE, want: false },
  ])("detail rows of $key money: $want", ({ key, want }) => {
    const row = detailRows(month()).find((r) => r.key === key);
    expect(row?.money).toBe(want);
  });

});

describe("detailRows", () => {
  it("lists the labelled lines for one month in table order", () => {
    const rows = detailRows(month());
    expect(rows.map((row) => row.label)).toEqual([
      "Income",
      "Salary",
      "RSU",
      "Other Income",
      "Spending",
      "Surplus",
      "Invested",
      "Into Liquidity",
      "Left In Accounts",
      "Savings Rate",
      "Investment Income",
    ]);
  });

  it("uses whole reais for money and a ratio for the savings rate", () => {
    const rows = detailRows(month());
    expect(rows.find((row) => row.key === TWELVE_MONTH_ROW.INCOME)?.value).toBe("R$ 12.300");
    expect(rows.find((row) => row.key === TWELVE_MONTH_ROW.SAVINGS_RATE)?.value).toBe("43,1%");
  });

  it("shows the dash for a null savings rate", () => {
    const rows = detailRows(month({ savings_rate: null }));
    expect(rows.find((row) => row.key === TWELVE_MONTH_ROW.SAVINGS_RATE)?.value).toBe(NO_VALUE);
  });

  it("shows a negative surplus with a minus sign", () => {
    const rows = detailRows(month({ surplus_cents: -50_000 }));
    expect(rows.find((row) => row.key === TWELVE_MONTH_ROW.SURPLUS)?.value).toBe("-R$ 500");
  });
});
