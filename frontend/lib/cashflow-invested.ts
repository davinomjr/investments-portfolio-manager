import type { TransactionFilter } from "./cashflow-client";
import { DRILLDOWN_LABEL, drilldownRow, type DrilldownRow } from "./cashflow-drilldown";
import { formatBrl } from "./cashflow-format";
import { TRANSACTION_SUB, type CashflowTransaction, type ThisMonth, type TransactionSub } from "./cashflow-types";

export const INVESTED_LABEL = {
  TITLE: "Net Invested So Far",
  FULL_MONTH_TITLE: "Invested",
  OPEN_SUFFIX: ", show transactions",
  PUT_IN: "Put In",
  TAKEN_OUT: "Taken Out",
  NET: "Net",
  PUT_IN_EMPTY: "Nothing put in",
  TAKEN_OUT_EMPTY: "Nothing taken out",
} as const;

// The period a list covers. throughDay is set only for the current month, where the figure stops at today.
export type InvestedScope = {
  month: string;
  throughDay?: number;
};

// The figure stops at today's day, so the panel opened from it covers the same days.
export function investedScopeOfThisMonth(thisMonth: Pick<ThisMonth, "month" | "day">): InvestedScope {
  return { month: thisMonth.month, throughDay: thisMonth.day };
}

// The title matches the card that opens the panel: "Net Invested So Far" to today, "Invested" for a full month.
export function investedPanelTitle(scope: InvestedScope): string {
  return scope.throughDay === undefined ? INVESTED_LABEL.FULL_MONTH_TITLE : INVESTED_LABEL.TITLE;
}

// One list filter for both directions. It never sets a bucket, so a list cannot drift into spending.
export function investedFilter(scope: InvestedScope, sub: TransactionSub): TransactionFilter {
  if (scope.throughDay === undefined) return { month: scope.month, sub };
  return { month: scope.month, sub, throughDay: scope.throughDay };
}

// The filters of the two lists of one period. Put In is the investment_in sub, Taken Out investment_out.
export function investedListFilters(scope: InvestedScope): { putIn: TransactionFilter; takenOut: TransactionFilter } {
  return {
    putIn: investedFilter(scope, TRANSACTION_SUB.INVESTMENT_IN),
    takenOut: investedFilter(scope, TRANSACTION_SUB.INVESTMENT_OUT),
  };
}

// Put In is positive and Taken Out negative, so the two totals add up to the net.
export type InvestedTotals = {
  putInCents: number;
  takenOutCents: number;
  netCents: number;
};

// applied and redeemed are the summary's positive totals. Absent from an older API, which leaves the figure without a button.
export function investedTotals(applied: number | undefined, redeemed: number | undefined): InvestedTotals | null {
  if (typeof applied !== "number" || typeof redeemed !== "number") return null;
  const putInCents = applied;
  const takenOutCents = 0 - redeemed;
  return { putInCents, takenOutCents, netCents: putInCents + takenOutCents };
}

export type InvestedSide = "putIn" | "takenOut";

// Each row shows its size with the sign of its list, whatever sign the stored cash effect has.
// Null when the row has no amount in reais.
export function investedAmountCents(item: CashflowTransaction, side: InvestedSide): number | null {
  if (item.cents === null) return null;
  const size = Math.abs(item.cents);
  return side === "putIn" ? size : 0 - size;
}

// A Taken Out row is a credit, so the shared row would tag it "refund"; an investment is never a refund.
export function investedRow(item: CashflowTransaction, side: InvestedSide): DrilldownRow {
  const row = drilldownRow(item);
  return {
    ...row,
    amountText: formatBrl(investedAmountCents(item, side)),
    tags: row.tags.filter((tag) => tag !== DRILLDOWN_LABEL.REFUND),
  };
}

// An older backend ignores sub, so a page may hold the other direction. Such a page is an error, not rows.
export function pageMatchesSub(items: CashflowTransaction[], sub: TransactionSub | undefined): boolean {
  return sub === undefined || items.every((item) => item.sub === sub);
}
