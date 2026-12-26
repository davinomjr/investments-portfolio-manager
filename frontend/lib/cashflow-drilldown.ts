import { formatBrl, formatMonthLong } from "./cashflow-format";
import { BUCKET, type CashflowBucket, type CashflowTransaction } from "./cashflow-types";

export const DRILLDOWN_PAGE_SIZE = 100;
export const DRILLDOWN_BUCKET: CashflowBucket = BUCKET.SPENDING;

export const DRILLDOWN_LABEL = {
  MONTH_TOTAL: "Month total",
  SO_FAR_PREFIX: "So far, through day ",
  NO_AVERAGE: "No earlier full months to average",
  ONE_MONTH_AVERAGE: "Average of the last full month",
  REFUND: "refund",
  OVERRIDDEN: "overridden",
  RULE_PREFIX: "rule ",
  EMPTY: "No spending in this category for this month.",
  LOADING: "Loading transactions…",
  LOAD_FAILED: "Could not load transactions.",
  // The spending list shows money spent as positive, so a negative row is money back.
  NEGATIVE_NOTE: "Negative means money back.",
} as const;

// Column headers of the panel lists (spending, income, invested, double-count). The sign differs by panel:
// spending shows money spent as positive, income shows the cash effect.
export const PANEL_LIST_LABEL = {
  DESCRIPTION_HEADER: "Description",
  AMOUNT_HEADER: "Amount",
} as const;

const MORE_PREFIX = "+ ";
const MORE_SUFFIX = " more";
const AVERAGE_PREFIX = "Average of the last ";
const AVERAGE_SUFFIX = " full months";

// The category and month that one drill-down opens on. throughDay is set only for the
// current month, where the header total stops at today. Amounts are not stored here: the
// parent reads them from its current props, so a save-driven refresh updates the header.
export type DrilldownTarget = {
  category: string;
  month: string;
  throughDay?: number;
};

export type DrilldownTotals = {
  monthTotalCents: number;
  averageCents: number | null;
  monthsUsed: number;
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

// Spending is stored as the owner's cash effect, so a purchase is negative. The list shows
// the spending amount, which is the negation.
// A row with no amount in reais adds nothing to a sum; drilldownRow shows no figure for it.
export function rowSpendingCents(item: CashflowTransaction): number {
  return item.cents === null ? 0 : -item.cents;
}

export function averageLabel(monthsUsed: number): string {
  if (monthsUsed <= 0) return DRILLDOWN_LABEL.NO_AVERAGE;
  if (monthsUsed === 1) return DRILLDOWN_LABEL.ONE_MONTH_AVERAGE;
  return `${AVERAGE_PREFIX}${monthsUsed}${AVERAGE_SUFFIX}`;
}

// A cut-off list is a running total, so it does not read as the whole month.
export function totalLabel(throughDay: number | undefined): string {
  return throughDay === undefined ? DRILLDOWN_LABEL.MONTH_TOTAL : `${DRILLDOWN_LABEL.SO_FAR_PREFIX}${throughDay}`;
}

export function drilldownHeader(target: DrilldownTarget, totals: DrilldownTotals): DrilldownHeader {
  return {
    category: target.category,
    monthLabel: formatMonthLong(target.month),
    monthTotalLabel: totalLabel(target.throughDay),
    monthTotalText: formatBrl(totals.monthTotalCents),
    averageLabel: averageLabel(totals.monthsUsed),
    averageText: formatBrl(totals.averageCents),
  };
}

// A row with an override is tagged, a row decided by a rule shows the rule's match text, and a credit (a positive cash effect) is a refund.
export function ruleTag(match: string | null): string | null {
  return match === null || match === "" ? null : `${DRILLDOWN_LABEL.RULE_PREFIX}${match}`;
}

export function rowTags(item: CashflowTransaction): string[] {
  const tags: string[] = [];
  if (item.override !== null) tags.push(DRILLDOWN_LABEL.OVERRIDDEN);
  const rule = ruleTag(item.rule_match ?? null);
  if (rule !== null) tags.push(rule);
  if (item.cents !== null && item.cents > 0) tags.push(DRILLDOWN_LABEL.REFUND);
  return tags;
}

export function drilldownRow(item: CashflowTransaction): DrilldownRow {
  return {
    id: item.id,
    date: item.effective_date || item.date,
    account: item.account,
    description: item.description,
    amountText: item.cents === null ? formatBrl(null) : formatBrl(rowSpendingCents(item)),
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
