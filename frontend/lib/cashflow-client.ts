import type {
  CashflowReviewPage,
  CashflowTransaction,
  CashflowTransactionsPage,
  OverrideKind,
  ReviewReason,
} from "./cashflow-types";

export const API_BASE = (process.env.NEXT_PUBLIC_BASE_PATH ?? "") + (process.env.NEXT_PUBLIC_API_BASE_URL ?? "/api");

const STATUS_UNAUTHORIZED = 401;
const NOT_SIGNED_IN_MESSAGE = "Not signed in.";
const LOAD_FAILED_MESSAGE = "Could not load cash flow.";
const SAVE_FAILED_MESSAGE = "Could not save override.";

export class CashflowRequestError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "CashflowRequestError";
    this.status = status;
  }
}

// The override PATCH body. An absent key is unchanged, null clears the field.
export type OverridePatch = {
  category?: string | null;
  kind?: OverrideKind | null;
  month_offset?: number | null;
  reviewed?: boolean;
};

export type TransactionFilter = {
  month?: string;
  category?: string;
  bucket?: string;
  page?: number;
  pageSize?: number;
};

type QueryValue = string | number | undefined;

// Undefined values are dropped, so an absent option never reaches the URL.
function buildUrl(path: string, params: [string, QueryValue][]): string {
  const query = new URLSearchParams();
  for (const [key, value] of params) {
    if (value !== undefined) query.set(key, String(value));
  }
  const qs = query.toString();
  return qs === "" ? `${API_BASE}${path}` : `${API_BASE}${path}?${qs}`;
}

export function transactionsUrl(filter: TransactionFilter = {}): string {
  return buildUrl("/cashflow/transactions", [
    ["month", filter.month],
    ["category", filter.category],
    ["bucket", filter.bucket],
    ["page", filter.page],
    ["page_size", filter.pageSize],
  ]);
}

export function reviewUrl(reason?: ReviewReason, page?: number): string {
  return buildUrl("/cashflow/review", [
    ["reason", reason],
    ["page", page],
  ]);
}

export function searchUrl(q: string, page?: number): string {
  return buildUrl("/cashflow/search", [
    ["q", q],
    ["page", page],
  ]);
}

export function overrideUrl(id: string): string {
  return `${API_BASE}/transactions/${encodeURIComponent(id)}/override`;
}

// A 401 keeps its fixed text. Any other failure carries the API's detail, falling back to
// the fixed text when the body has none or is not JSON.
async function requestJson<T>(url: string, init: RequestInit | undefined, fallback: string): Promise<T> {
  const response = await fetch(url, init);
  if (!response.ok) {
    if (response.status === STATUS_UNAUTHORIZED) {
      throw new CashflowRequestError(response.status, NOT_SIGNED_IN_MESSAGE);
    }
    const payload: unknown = await response.json().catch(() => null);
    const detail = (payload as { detail?: unknown } | null)?.detail;
    throw new CashflowRequestError(response.status, typeof detail === "string" && detail !== "" ? detail : fallback);
  }
  return response.json() as Promise<T>;
}

export function fetchCashflowTransactions(filter: TransactionFilter = {}): Promise<CashflowTransactionsPage> {
  return requestJson(transactionsUrl(filter), undefined, LOAD_FAILED_MESSAGE);
}

export function fetchCashflowReview(reason?: ReviewReason, page?: number): Promise<CashflowReviewPage> {
  return requestJson(reviewUrl(reason, page), undefined, LOAD_FAILED_MESSAGE);
}

export function fetchCashflowSearch(q: string, page?: number): Promise<CashflowTransactionsPage> {
  return requestJson(searchUrl(q, page), undefined, LOAD_FAILED_MESSAGE);
}

export function patchTransactionOverride(id: string, patch: OverridePatch): Promise<CashflowTransaction> {
  return requestJson<CashflowTransaction>(
    overrideUrl(id),
    {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(patch),
    },
    SAVE_FAILED_MESSAGE,
  );
}
