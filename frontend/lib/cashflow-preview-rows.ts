import { formatMonthLong } from "./cashflow-format";
import type { CashflowRulePreview, CashflowRulePreviewMonth, CashflowRulePreviewRow, CashflowRulePreviewOutcome } from "./cashflow-types";

export const PREVIEW_ROWS_TITLE = "Matching Transactions";
export const PREVIEW_MONTHS_TITLE = "Monthly Changes";
export const PREVIEW_SHOW_MORE = "Show More";
export const PREVIEW_LOADING_MORE = "Loading…";
export const PREVIEW_MORE_FAILED = "Could not load more transactions.";
export const PREVIEW_ROW_CHANGED = "Changes";
export const PREVIEW_ROW_UNCHANGED = "No Change";
export const PREVIEW_ROW_MANUAL = "Keeps Your Manual Edit";

// Bucket names as the preview reports them; an unknown value is shown as it arrives.
const BUCKET_LABEL: Record<string, string> = {
  spending: "Spending",
  income: "Income",
  move: "Move",
  investment_income: "Investment Income",
  not_counted_yet: "Not Counted Yet",
  committed: "Committed",
};

// "Spending · Groceries · November 2026"; the category is left out when the bucket has none.
export function outcomeText(outcome: CashflowRulePreviewOutcome): string {
  const bucket = BUCKET_LABEL[outcome.bucket] ?? outcome.bucket;
  const month = formatMonthLong(outcome.month);
  return outcome.category === "" ? `${bucket} · ${month}` : `${bucket} · ${outcome.category} · ${month}`;
}

export type MonthFigure = { label: string; before: number; after: number };

// Spending always; Invested and Into Liquidity only when they move, so an unaffected figure is not repeated.
export function monthFigures(month: CashflowRulePreviewMonth): MonthFigure[] {
  const figures: MonthFigure[] = [{ label: "Spending", before: month.spending_before_cents, after: month.spending_after_cents }];
  if (month.invested_before_cents !== month.invested_after_cents) {
    figures.push({ label: "Invested", before: month.invested_before_cents, after: month.invested_after_cents });
  }
  if (month.into_liquidity_before_cents !== month.into_liquidity_after_cents) {
    figures.push({ label: "Into Liquidity", before: month.into_liquidity_before_cents, after: month.into_liquidity_after_cents });
  }
  return figures;
}

// The rows state for one preview draft. A page is accepted only for the key it was requested for.
export type PreviewRowsState = {
  key: string;
  items: CashflowRulePreviewRow[];
  total: number;
  // The last page loaded; the next request asks for this plus one.
  page: number;
  // The summary's page size, reused so that the pages line up.
  pageSize: number;
  loading: boolean;
  error: string | null;
};

export type PreviewRowsAction =
  | { type: "start"; key: string }
  | { type: "page"; key: string; page: number; items: CashflowRulePreviewRow[]; total: number }
  | { type: "failed"; key: string };

// The first page comes from the summary, so the list shows at once and Show More asks for page 2.
export function initialPreviewRows(key: string, rows: CashflowRulePreview["rows"]): PreviewRowsState {
  return { key, items: rows.items, total: rows.total, page: rows.page, pageSize: rows.page_size, loading: false, error: null };
}

export function reducePreviewRows(state: PreviewRowsState, action: PreviewRowsAction): PreviewRowsState {
  if (action.key !== state.key) return state;
  switch (action.type) {
    case "start":
      return { ...state, loading: true, error: null };
    case "page":
      if (action.page !== state.page + 1) return { ...state, loading: false };
      return { ...state, items: [...state.items, ...action.items], total: action.total, page: action.page, loading: false, error: null };
    case "failed":
      return { ...state, loading: false, error: PREVIEW_MORE_FAILED };
  }
}

export function hasMoreRows(state: PreviewRowsState): boolean {
  return state.items.length < state.total;
}

export function nextPreviewPage(state: PreviewRowsState): number {
  return state.page + 1;
}
