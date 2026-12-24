import { countsLabel } from "./cashflow-search";
import { formatMonthLong } from "./cashflow-format";
import type { CashflowRulePreview, CashflowRulePreviewMonth, CashflowRulePreviewOutcome, CashflowRulePreviewRow } from "./cashflow-types";

export const PREVIEW_ROWS_TITLE = "Matching Transactions";
export const PREVIEW_MONTHS_TITLE = "Monthly Changes";
export const PREVIEW_SHOW_MORE = "Show More";
export const PREVIEW_LOADING_MORE = "Loading…";
export const PREVIEW_MORE_FAILED = "Could not load more transactions.";
export const PREVIEW_ROW_CHANGED = "Changes";
export const PREVIEW_ROW_UNCHANGED = "No Change";
export const PREVIEW_ROW_MANUAL = "Keeps Your Manual Edit";

// "Spending · Fake Groceries · November 2026"; the words come from the same labels as the search page.
export function outcomeText(outcome: CashflowRulePreviewOutcome): string {
  return `${countsLabel(outcome)} · ${formatMonthLong(outcome.month)}`;
}

// Identifies one accepted answer. The same draft can be answered again (an edit and back, a category refresh), so
// the key alone is not enough for the rows list to notice that the counts changed.
export function previewAnswerId(key: string, seq: number): string {
  return `${key}#${seq}`;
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

// The rows state for one accepted answer. A page is accepted only for the answer that asked for it.
export type PreviewRowsState = {
  answerId: string;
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
  | { type: "start"; answerId: string }
  | { type: "page"; answerId: string; page: number; items: CashflowRulePreviewRow[] }
  | { type: "failed"; answerId: string };

export function initialPreviewRows(answerId: string, rows: CashflowRulePreview["rows"]): PreviewRowsState {
  return { answerId, items: rows.items, total: rows.total, page: rows.page, pageSize: rows.page_size, loading: false, error: null };
}

// A page whose total differs from the list's means the matching rows changed under it: the preview is run again
// rather than appending rows that belong to another count.
export function pageOutcome(state: PreviewRowsState, total: number): "append" | "rerun" {
  return total === state.total ? "append" : "rerun";
}

export function reducePreviewRows(state: PreviewRowsState, action: PreviewRowsAction): PreviewRowsState {
  if (action.answerId !== state.answerId) return state;
  switch (action.type) {
    case "start":
      return { ...state, loading: true, error: null };
    case "page": {
      if (action.page !== state.page + 1) return { ...state, loading: false };
      const listed = new Set(state.items.map((item) => item.id));
      const fresh = action.items.filter((item) => !listed.has(item.id));
      return { ...state, items: [...state.items, ...fresh], page: action.page, loading: false, error: null };
    }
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

// A Show More answer applies only while the list is mounted and still shows the answer that asked for it.
// A late answer after the list closed, or after a new answer replaced it, must not rerun or change anything.
export function shouldApplyMoreAnswer(mounted: boolean, currentAnswerId: string, requestAnswerId: string): boolean {
  return mounted && currentAnswerId === requestAnswerId;
}
