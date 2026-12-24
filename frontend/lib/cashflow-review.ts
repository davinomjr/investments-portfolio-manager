import { DRILLDOWN_LABEL, rowTags } from "./cashflow-drilldown";
import { formatBrl } from "./cashflow-format";
import { REVIEW_REASON, type CashflowReviewItem, type Review, type ReviewReason } from "./cashflow-types";

export const REVIEW_SECTION_NUMBER = 6;
export const REVIEW_SECTION_TITLE = "To Review";
export const REVIEW_PAGE_SIZE = 100;

// The All tab has no reason on the wire; it is the queue without a filter.
export const REVIEW_TAB_ALL = "all" as const;
export type ReviewTab = ReviewReason | typeof REVIEW_TAB_ALL;

export const REVIEW_LABEL = {
  TAB_GROUP: "Review reason",
  ALL: "All",
  EMPTY: "Nothing to review",
  LOADING: "Loading items…",
  LOAD_FAILED: "Could not load items to review.",
  RETRY: "Retry",
  MORE_LOADING: "Loading more…",
  AMOUNT_HEADER: "Amount (Cash Effect)",
  DATE_HEADER: "Date",
  ACCOUNT_HEADER: "Account",
  DESCRIPTION_HEADER: "Description",
  REASON_HEADER: "Reason",
  PILL_SUFFIX: " to review",
} as const;

export const REVIEW_REASON_LABEL: Record<ReviewReason, string> = {
  [REVIEW_REASON.BANK_TRANSFERS]: "Bank Transfers",
  [REVIEW_REASON.UNCATEGORIZED]: "Uncategorized",
  [REVIEW_REASON.EXCHANGE]: "Exchange",
  [REVIEW_REASON.OWN_ACCOUNT_ELSEWHERE]: "Own Account Elsewhere",
  [REVIEW_REASON.NO_REAIS_AMOUNT]: "No Amount in Reais",
  [REVIEW_REASON.EXCHANGE_RATE_MISSING]: "Exchange Rate Missing",
  [REVIEW_REASON.FOREIGN_ACCOUNT]: "Foreign Account Transaction",
};

const REASON_ORDER: ReviewReason[] = [
  REVIEW_REASON.BANK_TRANSFERS,
  REVIEW_REASON.UNCATEGORIZED,
  REVIEW_REASON.EXCHANGE,
  REVIEW_REASON.OWN_ACCOUNT_ELSEWHERE,
];

// Listed only while the counts carry it: the server omits it at zero.
const OPTIONAL_REASONS: ReviewReason[] = [
  REVIEW_REASON.NO_REAIS_AMOUNT,
  REVIEW_REASON.EXCHANGE_RATE_MISSING,
  REVIEW_REASON.FOREIGN_ACCOUNT,
];

export type ReviewTabView = {
  tab: ReviewTab;
  label: string;
  count: number;
};

// The All tab first, then one tab per reason in a fixed order. A reason missing from
// the counts reads as zero.
export function reviewTabs(review: Review): ReviewTabView[] {
  const optional = OPTIONAL_REASONS.filter((reason) => review.by_reason[reason] !== undefined);
  const reasons = [...REASON_ORDER, ...optional].map((reason) => ({
    tab: reason,
    label: REVIEW_REASON_LABEL[reason],
    count: review.by_reason[reason] ?? 0,
  }));
  return [{ tab: REVIEW_TAB_ALL, label: REVIEW_LABEL.ALL, count: review.total }, ...reasons];
}

// The reason sent to the API for a tab: undefined for All, so the filter is omitted.
export function reviewReasonFor(tab: ReviewTab): ReviewReason | undefined {
  return tab === REVIEW_TAB_ALL ? undefined : tab;
}

// The header pill text, or null when nothing is waiting so the pill is not drawn.
export function reviewPillText(total: number): string | null {
  return total > 0 ? `${total}${REVIEW_LABEL.PILL_SUFFIX}` : null;
}

// Appends the incoming items whose ids are not listed yet. The first copy of an id wins, so
// a row that shifted between two page loads is shown once.
export function mergeReviewItems<T extends { id: string }>(existing: T[], incoming: T[]): T[] {
  const seen = new Set(existing.map((item) => item.id));
  const merged = [...existing];
  for (const item of incoming) {
    if (seen.has(item.id)) continue;
    seen.add(item.id);
    merged.push(item);
  }
  return merged;
}

// A reload that starts with focus in the queue marks focus pending. A later start never
// clears the mark, so a Retry that unmounts its own button still gets focus back.
export function focusPendingOnStart(pending: boolean, focusInQueue: boolean): boolean {
  return pending || focusInQueue;
}

// Focus goes to the active tab only when a reload settles with focus pending and the focused
// element gone (focus is back on the page body, or nowhere).
export function shouldRestoreTabFocus(pending: boolean, focusLost: boolean): boolean {
  return pending && focusLost;
}

// The pages to fetch to rebuild what is on screen: page 1 through the last loaded page,
// and page 1 alone before anything is loaded.
export function reloadPages(loadedPages: number): number[] {
  const count = Math.max(1, loadedPages);
  return Array.from({ length: count }, (_, index) => index + 1);
}

// A Load More reply may arrive after a reload or filter change; it is merged only while the list is still on the generation it started from.
export function isStillCurrent(startedGeneration: number, currentGeneration: number): boolean {
  return startedGeneration === currentGeneration;
}

export type ReviewRowView = {
  id: string;
  date: string;
  account: string;
  description: string;
  amountText: string;
  reasonLabel: string;
  tags: string[];
};

// The overridden and rule tags, as in the drill-down. A refund tag is not shown here.
export function reviewTags(item: CashflowReviewItem): string[] {
  return rowTags(item).filter((tag) => tag !== DRILLDOWN_LABEL.REFUND);
}

// The API cash effect is signed for the owner (money out is negative), so the amount is
// shown as the bank would show it, with no negation.
export function reviewRowView(item: CashflowReviewItem): ReviewRowView {
  return {
    id: item.id,
    date: item.effective_date || item.date,
    account: item.account,
    description: item.description,
    amountText: formatBrl(item.cents),
    reasonLabel: REVIEW_REASON_LABEL[item.reason],
    tags: reviewTags(item),
  };
}
