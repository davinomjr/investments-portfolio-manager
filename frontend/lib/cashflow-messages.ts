// Messages are fixed per status so a backend error body never reaches the page. This module
// has no server-only imports, so browser code can use it too.
export const CASHFLOW_UNAVAILABLE_MESSAGE = "Cash flow is unavailable right now.";
export const CASHFLOW_NOT_SIGNED_IN_MESSAGE = "Not signed in.";
export const CASHFLOW_LOAD_FAILED_MESSAGE = "Could not load cash flow.";
export const CASHFLOW_SAVE_FAILED_MESSAGE = "Could not save override.";
export const RULE_SAVE_FAILED_MESSAGE = "Could not save the rule.";
export const RULE_PREVIEW_FAILED_MESSAGE = "Could not check this rule.";
export const RULE_DELETE_FAILED_MESSAGE = "Could not delete the rule. Nothing was deleted.";
export const CATEGORY_DELETE_FAILED_MESSAGE = "Could not delete the category. Nothing was deleted.";

export const STATUS_UNAUTHORIZED = 401;
const STATUS_INTERNAL_ERROR = 500;

export function cashflowErrorMessage(status: number): string {
  if (status === STATUS_INTERNAL_ERROR) return CASHFLOW_UNAVAILABLE_MESSAGE;
  if (status === STATUS_UNAUTHORIZED) return CASHFLOW_NOT_SIGNED_IN_MESSAGE;
  return CASHFLOW_LOAD_FAILED_MESSAGE;
}

export class CashflowFetchError extends Error {
  readonly status: number;

  constructor(status: number, message: string = cashflowErrorMessage(status)) {
    super(message);
    this.name = "CashflowFetchError";
    this.status = status;
  }
}
