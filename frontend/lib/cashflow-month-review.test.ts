import { describe, expect, it } from "vitest";
import { defaultMonth, incomeRows, pickerMonths, reviewCards, reviewInvestedTotals, splitAddsUp, splitNote, splitRows } from "./cashflow-month-review";
import type { MonthReviewLiquidity, MonthReviewOutputs } from "./cashflow-month-review";
import { NO_VALUE } from "./cashflow-format";
import type { MonthSummary, MonthReview, OutputsMonth } from "./cashflow-types";

const RESERVE_NOT_CONFIGURED = "Reserve not configured";
const NO_SURPLUS = "Nothing left";
const SPLIT_ADDS_UP = "The three lines always add up to the net.";
const SPLIT_MISMATCH = "The lines do not add up to the net.";

function monthSummary(month: string, full: boolean, current = false): MonthSummary {
  return {
    month,
    current,
    full,
    accounts_covered: 1,
    accounts_in_scope: 1,
    income_cents: 0,
    salary_cents: 0,
    rsu_cents: 0,
    other_income_cents: 0,
    spending_cents: 0,
    surplus_cents: 0,
    invested_net_cents: 0,
    into_liquidity_net_cents: 0,
    left_in_accounts_cents: 0,
    investment_income_cents: 0,
    savings_rate: null,
  };
}

function review(overrides: Partial<MonthReview> = {}): MonthReview {
  return {
    surplus_cents: 121_500,
    invested_net_cents: 15_000,
    invested_pct_of_surplus: 12.5,
    savings_rate: 0.285,
    savings_rate_6m: 0.3,
    investment_income_cents: 4_200,
    income: { salary_cents: 500_000, rsu_cents: 100_000, other_income_cents: 20_000, total_cents: 620_000 },
    split: { invested_net_cents: 15_000, into_liquidity_net_cents: 50_000, left_in_accounts_cents: 56_500, surplus_cents: 121_500 },
    ...overrides,
  };
}

function outputs(overrides: Partial<MonthReviewOutputs> = {}): MonthReviewOutputs {
  return { average_monthly_spending_cents: 300_000, months_used: 3, months: [], ...overrides };
}

function outputsMonth(month: string, applied: number | undefined, redeemed: number | undefined): OutputsMonth {
  return { month, invested_applied_cents: applied, invested_redeemed_cents: redeemed } as unknown as OutputsMonth;
}

describe("reviewInvestedTotals", () => {
  it("reads the picked month's applied and redeemed, not the first row", () => {
    const months = [outputsMonth("2026-10", 1, 1), outputsMonth("2026-11", 300_000, 120_000)];
    expect(reviewInvestedTotals({ months }, "2026-11")).toStrictEqual({ putInCents: 300_000, takenOutCents: -120_000, netCents: 180_000 });
  });

  it.each([
    { name: "month not in outputs", months: [outputsMonth("2026-10", 1, 1)], month: "2026-11" },
    { name: "no outputs at all", months: [], month: "2026-11" },
    { name: "applied field missing", months: [outputsMonth("2026-11", undefined, 5)], month: "2026-11" },
    { name: "redeemed field missing", months: [outputsMonth("2026-11", 5, undefined)], month: "2026-11" },
  ])("returns null for $name, so the figure stays plain text", ({ months, month }) => {
    expect(reviewInvestedTotals({ months }, month)).toBeNull();
  });
});

function liquidity(coverageMonths: number | null, reserveSettingCents: number | null = null): MonthReviewLiquidity {
  return { coverage_months: coverageMonths, reserve_setting_cents: reserveSettingCents };
}

function cardByTitle(cards: ReturnType<typeof reviewCards>, title: string) {
  const card = cards.find((c) => c.title === title);
  if (card === undefined) throw new Error(`missing card ${title}`);
  return card;
}

function reviewRecord(...keys: string[]): Record<string, MonthReview> {
  return Object.fromEntries(keys.map((key) => [key, review()]));
}

describe("pickerMonths", () => {
  it.each([
    {
      name: "lists review months newest first",
      keys: ["2026-09", "2026-11", "2026-10"],
      months: [],
      want: ["2026-11", "2026-10", "2026-09"],
    },
    {
      name: "keeps months older than the twelve in the summary",
      keys: ["2025-03", "2026-01"],
      months: [monthSummary("2026-01", true), monthSummary("2026-12", false, true)],
      want: ["2026-01", "2025-03"],
    },
    {
      name: "drops the current month even when it has a review record",
      keys: ["2026-12", "2026-11"],
      months: [monthSummary("2026-12", true, true), monthSummary("2026-11", true)],
      want: ["2026-11"],
    },
    {
      name: "drops a listed month that the summary marks as partial",
      keys: ["2026-11", "2026-10"],
      months: [monthSummary("2026-11", false), monthSummary("2026-10", true)],
      want: ["2026-10"],
    },
    {
      name: "returns an empty list when there are no review records",
      keys: [],
      months: [monthSummary("2026-12", false, true)],
      want: [],
    },
  ])("$name", ({ keys, months, want }) => {
    expect(pickerMonths(reviewRecord(...keys), months)).toEqual(want);
  });
});

describe("defaultMonth", () => {
  it("picks the first, newest, past full month", () => {
    expect(defaultMonth(["2026-11", "2026-10"])).toBe("2026-11");
  });

  it("returns null when there are no full months", () => {
    expect(defaultMonth([])).toBeNull();
  });
});

describe("reviewCards", () => {
  it("lists the five cards in order", () => {
    const titles = reviewCards(review(), outputs(), liquidity(2.5)).map((c) => c.title);
    expect(titles).toEqual(["Net", "Invested", "Savings Rate", "Average Spending", "Reserve Coverage"]);
  });

  it.each([
    { title: "Net", want: true },
    { title: "Invested", want: true },
    { title: "Average Spending", want: true },
    { title: "Savings Rate", want: false },
    { title: "Reserve Coverage", want: false },
  ])("marks $title value money: $want", ({ title, want }) => {
    const card = cardByTitle(reviewCards(review(), outputs(), liquidity(2.5)), title);
    expect(card.valueMoney).toBe(want);
  });

  it("marks the average spending value as not money when the average is null", () => {
    const card = cardByTitle(reviewCards(review(), outputs({ average_monthly_spending_cents: null, months_used: 0 }), liquidity(1)), "Average Spending");
    expect(card.valueMoney).toBe(false);
  });

  it.each([
    { name: "positive surplus gets an explicit plus", surplus: 121_500, want: "+R$ 1.215" },
    { name: "negative surplus keeps its minus", surplus: -30_000, want: "-R$ 300" },
    { name: "zero surplus has no sign", surplus: 0, want: "R$ 0" },
  ])("surplus: $name", ({ surplus, want }) => {
    const card = cardByTitle(reviewCards(review({ surplus_cents: surplus }), outputs(), liquidity(1)), "Net");
    expect(card.value).toBe(want);
  });

  it("shows the invested percentage of surplus when it is a number", () => {
    const card = cardByTitle(reviewCards(review({ invested_pct_of_surplus: 12.5 }), outputs(), liquidity(1)), "Invested");
    expect(card.detail).toBe("12,5% of net");
  });

  it("shows the no-surplus note when the percentage is null", () => {
    const card = cardByTitle(reviewCards(review({ invested_pct_of_surplus: null }), outputs(), liquidity(1)), "Invested");
    expect(card.detail).toBe(NO_SURPLUS);
  });

  it("formats the savings rate as a percentage from a ratio, with the 6-month line", () => {
    const card = cardByTitle(reviewCards(review({ savings_rate: 0.285, savings_rate_6m: 0.3 }), outputs(), liquidity(1)), "Savings Rate");
    expect(card.value).toBe("28,5%");
    expect(card.detail).toBe("6-month: 30,0%");
  });

  it("shows dashes for null savings rates", () => {
    const card = cardByTitle(reviewCards(review({ savings_rate: null, savings_rate_6m: null }), outputs(), liquidity(1)), "Savings Rate");
    expect(card.value).toBe(NO_VALUE);
    expect(card.detail).toBe(`6-month: ${NO_VALUE}`);
  });

  it.each([
    { name: "several months", count: 3, want: "last 3 full months" },
    { name: "one month", count: 1, want: "last 1 full month" },
  ])("average spending note uses the plural form for $name", ({ count, want }) => {
    const card = cardByTitle(reviewCards(review(), outputs({ months_used: count }), liquidity(1)), "Average Spending");
    expect(card.value).toBe("R$ 3.000");
    expect(card.detail).toBe(want);
  });

  it("shows a dash and no note when the average is null", () => {
    const card = cardByTitle(reviewCards(review(), outputs({ average_monthly_spending_cents: null, months_used: 0 }), liquidity(1)), "Average Spending");
    expect(card.value).toBe(NO_VALUE);
    expect(card.detail).toBeNull();
  });

  it("formats coverage with one decimal and the months word", () => {
    const card = cardByTitle(reviewCards(review(), outputs(), liquidity(4.26)), "Reserve Coverage");
    expect(card.value).toBe("4,3 months");
    expect(card.detail).toBeNull();
  });

  it("says the reserve is not configured when no reserve is set", () => {
    const card = cardByTitle(reviewCards(review(), outputs(), liquidity(null, null)), "Reserve Coverage");
    expect(card.value).toBe(NO_VALUE);
    expect(card.detail).toBe(RESERVE_NOT_CONFIGURED);
  });

  it("shows a dash without the not-configured note when a reserve is set but coverage is null", () => {
    const card = cardByTitle(reviewCards(review(), outputs(), liquidity(null, 100_000)), "Reserve Coverage");
    expect(card.value).toBe(NO_VALUE);
    expect(card.detail).toBeNull();
    expect(card.detail ?? "").not.toContain("not configured");
  });
});

describe("incomeRows", () => {
  it("lists salary, RSU, other income, total, then the muted not-counted investment income", () => {
    expect(incomeRows(review())).toEqual([
      { label: "Salary", value: "R$ 5.000", money: true, muted: false, strong: false },
      { label: "RSU", value: "R$ 1.000", money: true, muted: false, strong: false },
      { label: "Other Income", value: "R$ 200", money: true, muted: false, strong: false },
      { label: "Total", value: "R$ 6.200", money: true, muted: false, strong: true },
      { label: "Investment income (not counted)", value: "R$ 42", money: true, muted: true, strong: false },
    ]);
  });

  it("marks only the Total as open when the panel is available", () => {
    const rows = incomeRows(review(), true);
    expect(rows.filter((item) => item.open).map((item) => item.label)).toEqual(["Total"]);
    expect(incomeRows(review(), false).some((item) => item.open)).toBe(false);
  });
});

describe("splitRows", () => {
  it("lists invested, into liquidity, left in accounts and surplus", () => {
    expect(splitRows(review())).toEqual([
      { label: "Invested", value: "R$ 150", money: true, muted: false, strong: false },
      { label: "Into Liquidity (net)", value: "R$ 500", money: true, muted: false, strong: false },
      { label: "Left In The Accounts", value: "R$ 565", money: true, muted: false, strong: false },
      { label: "Net", value: "+R$ 1.215", money: true, muted: false, strong: true },
    ]);
  });
});

describe("splitAddsUp and splitNote", () => {
  it("is true and gives the adds-up sentence when the three lines sum to the surplus", () => {
    expect(splitAddsUp(review().split)).toBe(true);
    expect(splitNote(review().split)).toBe(SPLIT_ADDS_UP);
  });

  it("is false and gives the mismatch sentence when they do not", () => {
    const split = { ...review().split, left_in_accounts_cents: 56_000 };
    expect(splitAddsUp(split)).toBe(false);
    expect(splitNote(split)).toBe(SPLIT_MISMATCH);
  });
});
