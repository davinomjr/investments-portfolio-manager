import { formatBrl, formatMonthShort, formatRatio, formatThousands } from "./cashflow-format";
import type { MonthSummary } from "./cashflow-types";

export const TWELVE_MONTH_ROW = {
  INCOME: "income",
  SALARY: "salary",
  RSU: "rsu",
  OTHER_INCOME: "other_income",
  SPENDING: "spending",
  SURPLUS: "surplus",
  INVESTED: "invested",
  INTO_LIQUIDITY: "into_liquidity",
  LEFT_IN_ACCOUNTS: "left_in_accounts",
  SAVINGS_RATE: "savings_rate",
  INVESTMENT_INCOME: "investment_income",
} as const;
export type TwelveMonthRowKey = (typeof TWELVE_MONTH_ROW)[keyof typeof TWELVE_MONTH_ROW];

const KIND = {
  MONEY: "money",
  RATIO: "ratio",
} as const;

const DEPTH = {
  TOP: 0,
  SUB: 1,
} as const;

type RowDefinition = {
  key: TwelveMonthRowKey;
  label: string;
  depth: 0 | 1;
  muted: boolean;
  kind: (typeof KIND)[keyof typeof KIND];
  read: (month: MonthSummary) => number | null;
};

const ROW_DEFINITIONS: RowDefinition[] = [
  { key: TWELVE_MONTH_ROW.INCOME, label: "Income", depth: DEPTH.TOP, muted: false, kind: KIND.MONEY, read: (m) => m.income_cents },
  { key: TWELVE_MONTH_ROW.SALARY, label: "Salary", depth: DEPTH.SUB, muted: false, kind: KIND.MONEY, read: (m) => m.salary_cents },
  { key: TWELVE_MONTH_ROW.RSU, label: "RSU", depth: DEPTH.SUB, muted: false, kind: KIND.MONEY, read: (m) => m.rsu_cents },
  { key: TWELVE_MONTH_ROW.OTHER_INCOME, label: "Other Income", depth: DEPTH.SUB, muted: false, kind: KIND.MONEY, read: (m) => m.other_income_cents },
  { key: TWELVE_MONTH_ROW.SPENDING, label: "Spending", depth: DEPTH.TOP, muted: false, kind: KIND.MONEY, read: (m) => m.spending_cents },
  { key: TWELVE_MONTH_ROW.SURPLUS, label: "Surplus", depth: DEPTH.TOP, muted: false, kind: KIND.MONEY, read: (m) => m.surplus_cents },
  { key: TWELVE_MONTH_ROW.INVESTED, label: "Invested", depth: DEPTH.SUB, muted: false, kind: KIND.MONEY, read: (m) => m.invested_net_cents },
  { key: TWELVE_MONTH_ROW.INTO_LIQUIDITY, label: "Into Liquidity", depth: DEPTH.SUB, muted: false, kind: KIND.MONEY, read: (m) => m.into_liquidity_net_cents },
  { key: TWELVE_MONTH_ROW.LEFT_IN_ACCOUNTS, label: "Left In Accounts", depth: DEPTH.SUB, muted: false, kind: KIND.MONEY, read: (m) => m.left_in_accounts_cents },
  { key: TWELVE_MONTH_ROW.SAVINGS_RATE, label: "Savings Rate", depth: DEPTH.TOP, muted: false, kind: KIND.RATIO, read: (m) => m.savings_rate },
  { key: TWELVE_MONTH_ROW.INVESTMENT_INCOME, label: "Investment Income", depth: DEPTH.TOP, muted: true, kind: KIND.MONEY, read: (m) => m.investment_income_cents },
];

const SHORT_YEAR_START = 2;
const SHORT_YEAR_END = 4;

export type MonthColumn = {
  month: string;
  label: string;
  current: boolean;
  coverageNote: string | null;
};

export type TableRow = {
  key: TwelveMonthRowKey;
  label: string;
  depth: 0 | 1;
  muted: boolean;
  cells: string[];
};

export type DetailRow = {
  key: TwelveMonthRowKey;
  label: string;
  depth: 0 | 1;
  muted: boolean;
  value: string;
};

// "2026-11" → "Nov 26".
export function shortLabel(month: string): string {
  return `${formatMonthShort(month)} ${month.slice(SHORT_YEAR_START, SHORT_YEAR_END)}`;
}

function coverageNoteOf(month: MonthSummary): string | null {
  if (month.accounts_covered >= month.accounts_in_scope) return null;
  return `${month.accounts_covered} of ${month.accounts_in_scope} accounts`;
}

export function monthColumns(months: MonthSummary[]): MonthColumn[] {
  return months.map((month) => ({
    month: month.month,
    label: shortLabel(month.month),
    current: month.current,
    coverageNote: coverageNoteOf(month),
  }));
}

function tableCell(kind: RowDefinition["kind"], value: number | null): string {
  return kind === KIND.RATIO ? formatRatio(value) : formatThousands(value);
}

function detailValue(kind: RowDefinition["kind"], value: number | null): string {
  return kind === KIND.RATIO ? formatRatio(value) : formatBrl(value);
}

export function tableRows(months: MonthSummary[]): TableRow[] {
  return ROW_DEFINITIONS.map((definition) => ({
    key: definition.key,
    label: definition.label,
    depth: definition.depth,
    muted: definition.muted,
    cells: months.map((month) => tableCell(definition.kind, definition.read(month))),
  }));
}

export function detailRows(month: MonthSummary): DetailRow[] {
  return ROW_DEFINITIONS.map((definition) => ({
    key: definition.key,
    label: definition.label,
    depth: definition.depth,
    muted: definition.muted,
    value: detailValue(definition.kind, definition.read(month)),
  }));
}
