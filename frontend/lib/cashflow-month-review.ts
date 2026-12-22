import { formatBrl, formatPercentValue, formatRatio } from "./cashflow-format";
import type { Liquidity, MonthReview, MonthSummary, Outputs } from "./cashflow-types";

const NO_VALUE = "—";
const ZERO_BRL = formatBrl(0);
const POSITIVE_SIGN = "+";
const NEGATIVE_SIGN = "-";
const DECIMAL_SEPARATOR = ",";
const TENTHS_PER_UNIT = 10;
const MONTHS_UNIT = "months";
const SIX_MONTH_PREFIX = "6-month: ";
const OF_SURPLUS_SUFFIX = " of surplus";
const NO_SURPLUS_NOTE = "No surplus";
const RESERVE_NOT_CONFIGURED = "Reserve not configured";
const NOT_COUNTED_LABEL = "Investment income (not counted)";

export const REVIEW_CARD_TITLE = {
  SURPLUS: "Surplus",
  INVESTED: "Invested",
  SAVINGS_RATE: "Savings Rate",
  AVERAGE_SPENDING: "Average Spending",
  RESERVE_COVERAGE: "Reserve Coverage",
} as const;

export const SPLIT_LABEL = {
  INVESTED: "Invested",
  INTO_LIQUIDITY: "Into Liquidity (net)",
  LEFT_IN_ACCOUNTS: "Left In The Accounts",
  SURPLUS: "Surplus",
} as const;

export const INCOME_LABEL = {
  SALARY: "Salary",
  RSU: "RSU",
  OTHER_INCOME: "Other Income",
  TOTAL: "Total",
} as const;

export type ReviewCard = { title: string; value: string; detail: string | null };
export type ReviewRow = { label: string; value: string; muted: boolean; strong: boolean };
export type MonthReviewOutputs = Pick<Outputs, "average_monthly_spending_cents" | "months_used">;
export type MonthReviewLiquidity = Pick<Liquidity, "coverage_months">;

// Full past months only: the current month is still open and partial months are not comparable.
export function pickerMonths(months: MonthSummary[]): string[] {
  return months
    .filter((m) => m.full && !m.current)
    .map((m) => m.month)
    .sort((a, b) => b.localeCompare(a));
}

export function defaultMonth(months: MonthSummary[]): string | null {
  return pickerMonths(months)[0] ?? null;
}

// The sign is written out for gains only; a zero or a dash stays unsigned.
function signedBrl(cents: number): string {
  const text = formatBrl(cents);
  return cents > 0 && text !== ZERO_BRL && text !== NO_VALUE ? `${POSITIVE_SIGN}${text}` : text;
}

function formatCoverageMonths(months: number | null): string {
  if (months === null || !Number.isFinite(months)) return NO_VALUE;
  const tenths = Math.round(months * TENTHS_PER_UNIT);
  const magnitude = Math.abs(tenths);
  const sign = tenths < 0 ? NEGATIVE_SIGN : "";
  const whole = Math.floor(magnitude / TENTHS_PER_UNIT);
  return `${sign}${whole}${DECIMAL_SEPARATOR}${magnitude % TENTHS_PER_UNIT} ${MONTHS_UNIT}`;
}

export function reviewCards(review: MonthReview, spending: MonthReviewOutputs, liquidity: MonthReviewLiquidity): ReviewCard[] {
  const investedDetail =
    typeof review.invested_pct_of_surplus === "number"
      ? `${formatPercentValue(review.invested_pct_of_surplus)}${OF_SURPLUS_SUFFIX}`
      : NO_SURPLUS_NOTE;
  const average = spending.average_monthly_spending_cents;
  const reserve =
    liquidity.coverage_months === null
      ? { value: NO_VALUE, detail: RESERVE_NOT_CONFIGURED }
      : { value: formatCoverageMonths(liquidity.coverage_months), detail: null };

  return [
    { title: REVIEW_CARD_TITLE.SURPLUS, value: signedBrl(review.surplus_cents), detail: null },
    { title: REVIEW_CARD_TITLE.INVESTED, value: formatBrl(review.invested_net_cents), detail: investedDetail },
    {
      title: REVIEW_CARD_TITLE.SAVINGS_RATE,
      value: formatRatio(review.savings_rate),
      detail: `${SIX_MONTH_PREFIX}${formatRatio(review.savings_rate_6m)}`,
    },
    {
      title: REVIEW_CARD_TITLE.AVERAGE_SPENDING,
      value: formatBrl(average),
      detail: average === null ? null : `last ${spending.months_used} full months`,
    },
    { title: REVIEW_CARD_TITLE.RESERVE_COVERAGE, value: reserve.value, detail: reserve.detail },
  ];
}

function row(label: string, cents: number, options: { muted?: boolean; strong?: boolean } = {}): ReviewRow {
  return { label, value: formatBrl(cents), muted: options.muted ?? false, strong: options.strong ?? false };
}

export function incomeRows(review: MonthReview): ReviewRow[] {
  return [
    row(INCOME_LABEL.SALARY, review.income.salary_cents),
    row(INCOME_LABEL.RSU, review.income.rsu_cents),
    row(INCOME_LABEL.OTHER_INCOME, review.income.other_income_cents),
    row(INCOME_LABEL.TOTAL, review.income.total_cents, { strong: true }),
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
