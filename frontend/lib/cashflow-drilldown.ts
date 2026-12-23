import { formatBrl, formatMonthLong } from "./cashflow-format";
import { BUCKET, type CashflowBucket, type CashflowTransaction } from "./cashflow-types";

export const DRILLDOWN_PAGE_SIZE = 100;
export const DRILLDOWN_BUCKET: CashflowBucket = BUCKET.SPENDING;

export const DRILLDOWN_LABEL = {
  MONTH_TOTAL: "Month total",
  SIX_MONTH_AVERAGE: "6-month average",
  OVERRIDDEN: "overridden",
  REFUND: "refund",
  EMPTY: "No spending in this category for this month.",
  LOADING: "Loading transactions…",
  LOAD_FAILED: "Could not load transactions.",
} as const;

const MORE_PREFIX = "+ ";
const MORE_SUFFIX = " more";

// The category and month that one drill-down opens on.
export type DrilldownTarget = {
  category: string;
  month: string;
  monthTotalCents: number;
  averageCents: number | null;
};

export type DrilldownHeader = {
  category: string;
  monthLabel: string;
  monthTotalLabel: string;
  monthTotalText: string;
  averageLabel: string;
  averageText: string;
};

export type DrilldownRow = {
  id: string;
  date: string;
  account: string;
  description: string;
  amountText: string;
  tags: string[];
  // Set when the row can open an override form; absent rows are read-only.
  onSelect?: () => void;
};

export function drilldownHeader(target: DrilldownTarget): DrilldownHeader {
  return {
    category: target.category,
    monthLabel: formatMonthLong(target.month),
    monthTotalLabel: DRILLDOWN_LABEL.MONTH_TOTAL,
    monthTotalText: formatBrl(target.monthTotalCents),
    averageLabel: DRILLDOWN_LABEL.SIX_MONTH_AVERAGE,
    averageText: formatBrl(target.averageCents),
  };
}

// A row with an override is tagged, and a credit (negative spending) is a refund.
export function rowTags(item: CashflowTransaction): string[] {
  const tags: string[] = [];
  if (item.override !== null) tags.push(DRILLDOWN_LABEL.OVERRIDDEN);
  if (item.cents < 0) tags.push(DRILLDOWN_LABEL.REFUND);
  return tags;
}

export function drilldownRow(item: CashflowTransaction): DrilldownRow {
  return {
    id: item.id,
    date: item.effective_date || item.date,
    account: item.account,
    description: item.description,
    amountText: formatBrl(item.cents),
    tags: rowTags(item),
  };
}

// "+ N more" while rows remain beyond the loaded ones, otherwise null.
export function moreText(total: number, loaded: number): string | null {
  const remaining = Math.max(0, total - loaded);
  return remaining > 0 ? `${MORE_PREFIX}${remaining}${MORE_SUFFIX}` : null;
}

export function hasMore(total: number, loaded: number): boolean {
  return moreText(total, loaded) !== null;
}
