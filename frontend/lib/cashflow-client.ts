import {
  CASHFLOW_LOAD_FAILED_MESSAGE,
  CASHFLOW_SAVE_FAILED_MESSAGE,
  CATEGORY_DELETE_FAILED_MESSAGE,
  CashflowFetchError,
  RULE_DELETE_FAILED_MESSAGE,
  RULE_PREVIEW_FAILED_MESSAGE,
  RULE_SAVE_FAILED_MESSAGE,
  STATUS_UNAUTHORIZED,
} from "./cashflow-messages";
import type { RuleBody, RuleProbeBody } from "./cashflow-rule-form";
import { categoryDeleteBody, ruleDeleteBody, ruleDeleteProbeBody } from "./cashflow-rules-manage";
import type {
  CashflowReviewPage,
  CashflowRulePreview,
  CashflowRuleSaved,
  CashflowRulesList,
  CashflowSummary,
  CashflowTransaction,
  CashflowTransactionsPage,
  MoveType,
  OverrideKind,
  ReviewReason,
  TransactionSub,
} from "./cashflow-types";

export const API_BASE = (process.env.NEXT_PUBLIC_BASE_PATH ?? "") + (process.env.NEXT_PUBLIC_API_BASE_URL ?? "/api");

// Status of a request that never got a response, such as a dropped connection.
const STATUS_NO_RESPONSE = 0;

// The override PATCH body. An absent key is unchanged, null clears the field.
export type OverridePatch = {
  category?: string | null;
  // Creates a spending category and points the row at it in the same save.
  new_category?: string;
  kind?: OverrideKind | null;
  month_offset?: number | null;
  reviewed?: boolean;
  move_type?: MoveType | null;
};

export type TransactionFilter = {
  month?: string;
  category?: string;
  bucket?: string;
  // One classifier sub, such as investment_in; the server rejects any other value.
  sub?: TransactionSub;
  // Keeps rows effective on or before this day of the month (1-31).
  throughDay?: number;
  // The rows one stored rule decides, in every month. The id is the only rule data in the URL.
  ruleId?: string;
  // The bank rows whose manual kind counts their money twice, in every month.
  doubleCount?: boolean;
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
    ["sub", filter.sub],
    ["through_day", filter.throughDay],
    ["rule_id", filter.ruleId],
    ["double_count", filter.doubleCount ? "1" : undefined],
    ["page", filter.page],
    ["page_size", filter.pageSize],
  ]);
}

export function reviewUrl(reason?: ReviewReason, page?: number, pageSize?: number): string {
  return buildUrl("/cashflow/review", [
    ["reason", reason],
    ["page", page],
    ["page_size", pageSize],
  ]);
}

export function searchUrl(q: string, page?: number, pageSize?: number): string {
  return buildUrl("/cashflow/search", [
    ["q", q],
    ["page", page],
    ["page_size", pageSize],
  ]);
}

// The summary the page renders from, re-read by the client after a save. Same base as the other
// client calls, so the cookie and basePath match.
export function fetchCashflowSummaryClient(): Promise<CashflowSummary> {
  return requestJson<CashflowSummary>(`${API_BASE}/cashflow/summary`, undefined, CASHFLOW_LOAD_FAILED_MESSAGE);
}

export function overrideUrl(id: string): string {
  return `${API_BASE}/transactions/${encodeURIComponent(id)}/override`;
}

// Every failure becomes a CashflowFetchError: a 401 keeps its sign-in text, another non-2xx
// carries the API's detail, and a missing response or a body that is not JSON gets the fallback.
// The raw SyntaxError or TypeError never reaches the caller.
async function requestJson<T>(url: string, init: RequestInit | undefined, fallback: string): Promise<T> {
  let response: Response;
  try {
    response = await fetch(url, init);
  } catch {
    throw new CashflowFetchError(STATUS_NO_RESPONSE, fallback);
  }
  if (!response.ok) await throwFailed(response, fallback);
  try {
    return (await response.json()) as T;
  } catch {
    throw new CashflowFetchError(response.status, fallback);
  }
}

// For a 204 answer: success has no body to read.
async function requestNoContent(url: string, init: RequestInit, fallback: string): Promise<void> {
  let response: Response;
  try {
    response = await fetch(url, init);
  } catch {
    throw new CashflowFetchError(STATUS_NO_RESPONSE, fallback);
  }
  if (!response.ok) await throwFailed(response, fallback);
}

// A non-2xx answer as a CashflowFetchError: a 401 keeps its sign-in text, otherwise the API's detail or the fallback.
async function throwFailed(response: Response, fallback: string): Promise<never> {
  if (response.status === STATUS_UNAUTHORIZED) {
    throw new CashflowFetchError(response.status);
  }
  const payload: unknown = await response.json().catch(() => null);
  const detail = (payload as { detail?: unknown } | null)?.detail;
  throw new CashflowFetchError(response.status, typeof detail === "string" && detail !== "" ? detail : fallback);
}

export function fetchCashflowTransactions(filter: TransactionFilter = {}): Promise<CashflowTransactionsPage> {
  return requestJson(transactionsUrl(filter), undefined, CASHFLOW_LOAD_FAILED_MESSAGE);
}

export function fetchCashflowReview(reason?: ReviewReason, page?: number, pageSize?: number): Promise<CashflowReviewPage> {
  return requestJson(reviewUrl(reason, page, pageSize), undefined, CASHFLOW_LOAD_FAILED_MESSAGE);
}

export function fetchCashflowSearch(q: string, page?: number, pageSize?: number): Promise<CashflowTransactionsPage> {
  return requestJson(searchUrl(q, page, pageSize), undefined, CASHFLOW_LOAD_FAILED_MESSAGE);
}

// Match text travels only in request bodies. The URLs below carry the rule id at most.
export function rulesUrl(): string {
  return `${API_BASE}/cashflow/rules`;
}

export function rulesPreviewUrl(page?: number, pageSize?: number): string {
  return buildUrl("/cashflow/rules/preview", [
    ["page", page],
    ["page_size", pageSize],
  ]);
}

export function ruleUrl(id: string): string {
  return `${API_BASE}/cashflow/rules/${encodeURIComponent(id)}`;
}

function jsonInit(method: string, body: unknown): RequestInit {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
}

export function fetchCashflowRules(): Promise<CashflowRulesList> {
  return requestJson<CashflowRulesList>(rulesUrl(), undefined, CASHFLOW_LOAD_FAILED_MESSAGE);
}

export function previewCashflowRule(
  body: (RuleBody & { rule_id?: string }) | RuleProbeBody,
  page?: number,
  pageSize?: number,
): Promise<CashflowRulePreview> {
  return requestJson<CashflowRulePreview>(rulesPreviewUrl(page, pageSize), jsonInit("POST", body), RULE_PREVIEW_FAILED_MESSAGE);
}

export function createCashflowRule(body: RuleBody): Promise<CashflowRuleSaved> {
  return requestJson<CashflowRuleSaved>(rulesUrl(), jsonInit("POST", body), RULE_SAVE_FAILED_MESSAGE);
}

// The edit sends the revision the owner last read. A stale one is refused with 409 and nothing is written.
export function updateCashflowRule(id: string, body: RuleBody, revision: number): Promise<CashflowRuleSaved> {
  return requestJson<CashflowRuleSaved>(ruleUrl(id), jsonInit("PUT", { ...body, revision }), RULE_SAVE_FAILED_MESSAGE);
}

// The preview of a delete: the same endpoint as a save preview, with the rule id alone. It writes nothing.
export function previewCashflowRuleDelete(id: string): Promise<CashflowRulePreview> {
  return requestJson<CashflowRulePreview>(rulesPreviewUrl(), jsonInit("POST", ruleDeleteProbeBody(id)), RULE_PREVIEW_FAILED_MESSAGE);
}

// The delete sends the revision the owner last read. A stale one is refused with 409 "rule changed" and nothing is deleted.
export function deleteCashflowRule(id: string, revision: number): Promise<void> {
  return requestNoContent(ruleUrl(id), jsonInit("DELETE", ruleDeleteBody(revision)), RULE_DELETE_FAILED_MESSAGE);
}

export function categoriesUrl(): string {
  return `${API_BASE}/cashflow/categories`;
}

// Deletes an owner category by name in the body. Refused with 409 while a transaction or rule still uses it.
export function deleteCashflowCategory(name: string): Promise<void> {
  return requestNoContent(categoriesUrl(), jsonInit("DELETE", categoryDeleteBody(name)), CATEGORY_DELETE_FAILED_MESSAGE);
}

export function patchTransactionOverride(id: string, patch: OverridePatch): Promise<CashflowTransaction> {
  return requestJson<CashflowTransaction>(
    overrideUrl(id),
    {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(patch),
    },
    CASHFLOW_SAVE_FAILED_MESSAGE,
  );
}
