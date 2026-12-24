import { formatBrl, formatDecimal, formatPercentValue, formatRatio, NO_VALUE } from "./cashflow-format";
import { investedTotals, type InvestedTotals } from "./cashflow-invested";
import type { Liquidity, MonthReview, MonthSummary, Outputs } from "./cashflow-types";

const ZERO_BRL = formatBrl(0);
const POSITIVE_SIGN = "+";
const SIX_MONTH_PREFIX = "6-month: ";
const OF_SURPLUS_SUFFIX = " of net";
const NO_SURPLUS_NOTE = "Nothing left";
const RESERVE_NOT_CONFIGURED = "Reserve not configured";
const NOT_COUNTED_LABEL = "Investment income (not counted)";
const SPLIT_ADDS_UP_TEXT = "The three lines always add up to the net.";
const SPLIT_MISMATCH_TEXT = "The lines do not add up to the net.";
const FULL_MONTH_UNIT = { ONE: "full month", MANY: "full months" } as const;
const MONTHS_UNIT = "months";

export const REVIEW_CARD_TITLE = {
  SURPLUS: "Net",
  INVESTED: "Invested",
  SAVINGS_RATE: "Savings Rate",
  AVERAGE_SPENDING: "Average Spending",
  RESERVE_COVERAGE: "Reserve Coverage",
} as const;

export const SPLIT_LABEL = {
  INVESTED: "Invested",
  INTO_LIQUIDITY: "Into Liquidity (net)",
  LEFT_IN_ACCOUNTS: "Left In The Accounts",
  SURPLUS: "Net",
} as const;

export const INCOME_LABEL = {
  SALARY: "Salary",
  RSU: "RSU",
  OTHER_INCOME: "Other Income",
  TOTAL: "Total",
} as const;

// valueMoney says whether value is a R$ amount; the detail lines never are.
export type ReviewCard = { title: string; value: string; valueMoney: boolean; detail: string | null };
// open marks a figure that opens its transactions panel.
export type ReviewRow = { label: string; value: string; money: boolean; muted: boolean; strong: boolean; open?: boolean };
export type MonthReviewOutputs = Pick<Outputs, "average_monthly_spending_cents" | "months_used" | "months">;
export type MonthReviewLiquidity = Pick<Liquidity, "coverage_months" | "reserve_setting_cents">;

// Only the current month is excluded: the review record holds full months, and months
// older than the 12 in the summary still have a key there. A month marked partial is skipped.
export function pickerMonths(monthReview: Record<string, MonthReview>, months: MonthSummary[]): string[] {
  const excluded = new Set(months.filter((m) => m.current || !m.full).map((m) => m.month));
  return Object.keys(monthReview)
    .filter((month) => !excluded.has(month))
    .sort((a, b) => b.localeCompare(a));
}

// The picker list is already newest first, so the first entry is the last full month.
export function defaultMonth(monthKeys: string[]): string | null {
  return monthKeys[0] ?? null;
}

// The sign is shown for gains only; zero and dashes stay unsigned.
function signedBrl(cents: number): string {
  const text = formatBrl(cents);
  return cents > 0 && text !== ZERO_BRL && text !== NO_VALUE ? `${POSITIVE_SIGN}${text}` : text;
}

function formatCoverageMonths(months: number): string {
  return `${formatDecimal(months)} ${MONTHS_UNIT}`;
}

function fullMonthsNote(count: number): string {
  return `last ${count} ${count === 1 ? FULL_MONTH_UNIT.ONE : FULL_MONTH_UNIT.MANY}`;
}

// The panel totals of one past full month, from that month's outputs. Null when the month or a field is missing,
// so the figure stays plain text.
export function reviewInvestedTotals(outputs: Pick<Outputs, "months">, month: string): InvestedTotals | null {
  const row = outputs.months.find((item) => item.month === month);
  if (row === undefined) return null;
  return investedTotals(row.invested_applied_cents, row.invested_redeemed_cents);
}

export function reviewCards(review: MonthReview, spending: MonthReviewOutputs, liquidity: MonthReviewLiquidity): ReviewCard[] {
  const investedDetail =
    typeof review.invested_pct_of_surplus === "number"
      ? `${formatPercentValue(review.invested_pct_of_surplus)}${OF_SURPLUS_SUFFIX}`
      : NO_SURPLUS_NOTE;
  const average = spending.average_monthly_spending_cents;

  // The backend also returns null coverage when a reserve is set but cannot be measured yet,
  // so the "not configured" note depends on the reserve setting alone.
  let reserve: { value: string; detail: string | null };
  if (liquidity.coverage_months !== null) {
    reserve = { value: formatCoverageMonths(liquidity.coverage_months), detail: null };
  } else if (liquidity.reserve_setting_cents === null) {
    reserve = { value: NO_VALUE, detail: RESERVE_NOT_CONFIGURED };
  } else {
    reserve = { value: NO_VALUE, detail: null };
  }

  return [
    { title: REVIEW_CARD_TITLE.SURPLUS, value: signedBrl(review.surplus_cents), valueMoney: true, detail: null },
    {
      title: REVIEW_CARD_TITLE.INVESTED,
      value: formatBrl(review.invested_net_cents),
      valueMoney: true,
      detail: investedDetail,
    },
    {
      title: REVIEW_CARD_TITLE.SAVINGS_RATE,
      value: formatRatio(review.savings_rate),
      valueMoney: false,
      detail: `${SIX_MONTH_PREFIX}${formatRatio(review.savings_rate_6m)}`,
    },
    {
      title: REVIEW_CARD_TITLE.AVERAGE_SPENDING,
      value: formatBrl(average),
      valueMoney: average !== null,
      detail: average === null ? null : fullMonthsNote(spending.months_used),
    },
    { title: REVIEW_CARD_TITLE.RESERVE_COVERAGE, value: reserve.value, valueMoney: false, detail: reserve.detail },
  ];
}

function row(label: string, cents: number, options: { muted?: boolean; strong?: boolean } = {}): ReviewRow {
  return { label, value: formatBrl(cents), money: true, muted: options.muted ?? false, strong: options.strong ?? false };
}

// openTotal is true when the Total has its transactions panel; otherwise it is plain text.
export function incomeRows(review: MonthReview, openTotal = false): ReviewRow[] {
  return [
    row(INCOME_LABEL.SALARY, review.income.salary_cents),
    row(INCOME_LABEL.RSU, review.income.rsu_cents),
    row(INCOME_LABEL.OTHER_INCOME, review.income.other_income_cents),
    { ...row(INCOME_LABEL.TOTAL, review.income.total_cents, { strong: true }), ...(openTotal ? { open: true } : {}) },
    row(NOT_COUNTED_LABEL, review.investment_income_cents, { muted: true }),
  ];
}

export function splitRows(review: MonthReview): ReviewRow[] {
  return [
    row(SPLIT_LABEL.INVESTED, review.split.invested_net_cents),
    row(SPLIT_LABEL.INTO_LIQUIDITY, review.split.into_liquidity_net_cents),
    row(SPLIT_LABEL.LEFT_IN_ACCOUNTS, review.split.left_in_accounts_cents),
    { ...row(SPLIT_LABEL.SURPLUS, review.split.surplus_cents, { strong: true }), value: signedBrl(review.split.surplus_cents) },
  ];
}

export function splitAddsUp(split: MonthReview["split"]): boolean {
  return split.invested_net_cents + split.into_liquidity_net_cents + split.left_in_accounts_cents === split.surplus_cents;
}

// The sentence under the split rows; it reports a mismatch rather than hiding it.
export function splitNote(split: MonthReview["split"]): string {
  return splitAddsUp(split) ? SPLIT_ADDS_UP_TEXT : SPLIT_MISMATCH_TEXT;
}
