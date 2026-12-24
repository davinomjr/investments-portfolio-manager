import { rowTags } from "./cashflow-drilldown";
import { formatBrl } from "./cashflow-format";
import { BUCKET, type CashflowBucket, type CashflowTransaction } from "./cashflow-types";

export const SEARCH_PAGE_SIZE = 100;

export const SEARCH_LABEL = {
  INPUT: "Search description or amount",
  PLACEHOLDER: "Description or amount",
  SUBMIT: "Search",
  TITLE: "Search",
  HOW_HEADER: "How it counts",
  COMMITTED: "Committed",
  NOT_COUNTED_YET: "Not counted yet",
  EMPTY: "No transactions match this search.",
  LOADING: "Searching…",
  LOAD_FAILED: "Could not search transactions.",
} as const;

// The typed text is the owner's own, so it is sent as entered (trimmed at the edges only).
// Blank input returns null: nothing is searched.
export function searchQuery(input: string): string | null {
  const query = input.trim();
  return query === "" ? null : query;
}

// "own_transfer" reads as "Own Transfer"; existing capitals are kept as they are.
export function titleWords(text: string): string {
  return text
    .split("_")
    .filter((word) => word !== "")
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");
}

// Committed and not-counted-yet rows keep their own label; other buckets read as their name.
export function countsLabel(outcome: { bucket: CashflowBucket; category: string; sub: string }): string {
  let head: string;
  if (outcome.bucket === BUCKET.COMMITTED) head = SEARCH_LABEL.COMMITTED;
  else if (outcome.bucket === BUCKET.NOT_COUNTED_YET) head = SEARCH_LABEL.NOT_COUNTED_YET;
  else head = titleWords(outcome.bucket);
  return [head, titleWords(outcome.category), titleWords(outcome.sub)].filter((part) => part !== "").join(" · ");
}

export function howItCounts(item: CashflowTransaction): string {
  return countsLabel(item);
}

export type SearchRowView = {
  id: string;
  date: string;
  account: string;
  description: string;
  amountText: string;
  countsText: string;
  tags: string[];
};

// Amount is the cash effect, signed as the bank shows it, the same as the To Review table.
export function searchRowView(item: CashflowTransaction): SearchRowView {
  return {
    id: item.id,
    date: item.effective_date || item.date,
    account: item.account,
    description: item.description,
    amountText: formatBrl(item.cents),
    countsText: howItCounts(item),
    tags: rowTags(item),
  };
}
