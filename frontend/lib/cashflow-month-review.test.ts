import { describe, expect, it } from "vitest";
import { defaultMonth, incomeRows, pickerMonths, reviewCards, splitAddsUp, splitRows } from "./cashflow-month-review";
import type { MonthReviewOutputs } from "./cashflow-month-review";
import type { MonthSummary, MonthReview } from "./cashflow-types";

const NO_VALUE = "—";
const RESERVE_NOT_CONFIGURED = "Reserve not configured";
const NO_SURPLUS = "No surplus";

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
  return { average_monthly_spending_cents: 300_000, months_used: 3, ...overrides };
}

function liquidity(coverageMonths: number | null): { coverage_months: number | null } {
  return { coverage_months: coverageMonths };
}

function cardByTitle(cards: ReturnType<typeof reviewCards>, title: string) {
  const card = cards.find((c) => c.title === title);
  if (card === undefined) throw new Error(`missing card ${title}`);
  return card;
}

describe("pickerMonths", () => {
  it.each([
    {
      name: "keeps past full months newest first",
      months: [monthSummary("2026-09", true), monthSummary("2026-11", true), monthSummary("2026-10", true)],
      want: ["2026-11", "2026-10", "2026-09"],
    },
    {
      name: "drops the current month even when full",
      months: [monthSummary("2026-12", true, true), monthSummary("2026-11", true)],
      want: ["2026-11"],
    },
    {
      name: "drops partial months",
      months: [monthSummary("2026-11", false), monthSummary("2026-10", true)],
      want: ["2026-10"],
    },
    {
      name: "returns an empty list when nothing is full",
      months: [monthSummary("2026-12", false, true)],
      want: [],
    },
  ])("$name", ({ months, want }) => {
    expect(pickerMonths(months)).toEqual(want);
  });
});

describe("defaultMonth", () => {
  it("picks the newest past full month", () => {
    expect(defaultMonth([monthSummary("2026-10", true), monthSummary("2026-11", true)])).toBe("2026-11");
  });

  it("returns null when there are no full months", () => {
    expect(defaultMonth([monthSummary("2026-12", false, true)])).toBeNull();
  });
});

describe("reviewCards", () => {
  it("lists the five cards in order", () => {
    const titles = reviewCards(review(), outputs(), liquidity(2.5)).map((c) => c.title);
    expect(titles).toEqual(["Surplus", "Invested", "Savings Rate", "Average Spending", "Reserve Coverage"]);
  });

  it.each([
    { name: "positive surplus gets an explicit plus", surplus: 121_500, want: "+R$ 1.215" },
    { name: "negative surplus keeps its minus", surplus: -30_000, want: "-R$ 300" },
    { name: "zero surplus has no sign", surplus: 0, want: "R$ 0" },
  ])("surplus: $name", ({ surplus, want }) => {
    const card = cardByTitle(reviewCards(review({ surplus_cents: surplus }), outputs(), liquidity(1)), "Surplus");
    expect(card.value).toBe(want);
  });

  it("shows the invested percentage of surplus when it is a number", () => {
    const card = cardByTitle(reviewCards(review({ invested_pct_of_surplus: 12.5 }), outputs(), liquidity(1)), "Invested");
    expect(card.detail).toBe("12,5% of surplus");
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

  it("shows the average spending with the months used", () => {
    const card = cardByTitle(reviewCards(review(), outputs({ average_monthly_spending_cents: 300_000, months_used: 3 }), liquidity(1)), "Average Spending");
    expect(card.value).toBe("R$ 3.000");
    expect(card.detail).toBe("last 3 full months");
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

  it("says the reserve is not configured when coverage is null", () => {
    const card = cardByTitle(reviewCards(review(), outputs(), liquidity(null)), "Reserve Coverage");
    expect(card.value).toBe(NO_VALUE);
    expect(card.detail).toBe(RESERVE_NOT_CONFIGURED);
  });
});

describe("incomeRows", () => {
  it("lists salary, RSU, other income, total, then the muted not-counted investment income", () => {
    expect(incomeRows(review())).toEqual([
      { label: "Salary", value: "R$ 5.000", muted: false, strong: false },
      { label: "RSU", value: "R$ 1.000", muted: false, strong: false },
      { label: "Other Income", value: "R$ 200", muted: false, strong: false },
      { label: "Total", value: "R$ 6.200", muted: false, strong: true },
      { label: "Investment income (not counted)", value: "R$ 42", muted: true, strong: false },
    ]);
  });
});

describe("splitRows", () => {
  it("lists invested, into liquidity, left in accounts and surplus", () => {
    expect(splitRows(review())).toEqual([
      { label: "Invested", value: "R$ 150", muted: false, strong: false },
      { label: "Into Liquidity (net)", value: "R$ 500", muted: false, strong: false },
      { label: "Left In The Accounts", value: "R$ 565", muted: false, strong: false },
      { label: "Surplus", value: "+R$ 1.215", muted: false, strong: true },
    ]);
  });
});

describe("splitAddsUp", () => {
  it("is true when invested, liquidity and left add up to the surplus", () => {
    expect(splitAddsUp(review().split)).toBe(true);
  });

  it("is false when the three lines do not add up to the surplus", () => {
    expect(splitAddsUp({ ...review().split, left_in_accounts_cents: 56_000 })).toBe(false);
  });
});
