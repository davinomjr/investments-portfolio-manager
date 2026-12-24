import type { Route } from "next";
import { CATEGORY_DELETE_FAILED_MESSAGE, CashflowFetchError } from "./cashflow-messages";
import type { CashflowRulePreview, CashflowRuleView, RuleDeleteSummary } from "./cashflow-types";

export const RULES_MANAGE_LABEL = {
  EDIT: "Edit",
  DELETE: "Delete",
  CANCEL: "Cancel",
  RETRY: "Retry",
  IN_USE: "In use",
  CATEGORIES_HEADING: "Your Categories",
  CATEGORIES_EMPTY: "No categories of your own yet.",
  CATEGORY_DELETE_HEADING: "Delete Category",
  CATEGORY_DELETE_TEXT: "No transaction or rule uses this category.",
  RULE_DELETE_HEADING: "Delete Rule",
  CHECKING: "Checking which rows this rule changes…",
  CHECK_FAILED: "Could not check which rows this rule changes.",
  RELOAD_FAILED: "Could not reload the rule. Nothing was deleted.",
  CHANGED: "This rule changed elsewhere. Nothing was deleted; the rule was reloaded and checked again.",
  GONE: "This rule no longer exists.",
  UNCONFIRMED: "Could not confirm the delete.",
  KEEPS_MANUAL: "Manual edits stay.",
  NOT_RESTORED: "Earlier edits on rows that followed this rule do not come back; they were cleared when the rule was made.",
  NO_ROWS_CHANGE: "No rows change.",
  CATEGORY_IN_USE: "This category is in use now. Nothing was deleted.",
  CATEGORY_GONE: "This category no longer exists.",
  CATEGORY_UNCONFIRMED: "Could not confirm the delete.",
} as const;

const RULES_PAGE_PATH = "/cashflow/rules";
const RULE_QUERY_KEY = "rule";
// Each target is worded for one row ("its") and for several ("their").
const ORIGINAL_TARGET = { one: "its original classification", many: "their original classification" };
const OLDER_RULE_TARGET = { one: "an older rule that also matches", many: "an older rule that also matches" };
const STATUS_NO_RESPONSE = 0;
const STATUS_SERVER_ERROR = 500;
const STATUS_CONFLICT = 409;
const STATUS_NOT_FOUND = 404;

// The body of DELETE /cashflow/rules/{id}: the revision the owner last read.
export function ruleDeleteBody(revision: number): { revision: number } {
  return { revision };
}

// The body of a delete preview. It names the rule by id only.
export function ruleDeleteProbeBody(ruleId: string): { rule_id: string } {
  return { rule_id: ruleId };
}

// The body of DELETE /cashflow/categories. The name travels only in the body.
export function categoryDeleteBody(name: string): { name: string } {
  return { name };
}

// The delete summary a preview answered, or null when the answer has none.
export function deleteSummaryFrom(preview: CashflowRulePreview): RuleDeleteSummary | null {
  return preview.delete ?? null;
}

// No response, or a server error: the server may have deleted it, so the owner is told it is not known.
export function isUnconfirmedStatus(status: number): boolean {
  return status === STATUS_NO_RESPONSE || status >= STATUS_SERVER_ERROR;
}

// A failure whose outcome is not known: it did not reach a definite answer, or the answer was a server error.
export function isUnconfirmedFailure(failure: unknown): boolean {
  if (!(failure instanceof CashflowFetchError)) return true;
  return isUnconfirmedStatus(failure.status);
}

function goBackLine(count: number, target: { one: string; many: string }): string {
  return count === 1 ? `1 row goes back to ${target.one}.` : `${count} rows go back to ${target.many}.`;
}

// The lines the delete dialog shows before the owner confirms: where rows go back, what stays, and what does not return.
export function deleteSummaryLines(summary: RuleDeleteSummary): string[] {
  const lines: string[] = [];
  if (summary.to_original > 0) lines.push(goBackLine(summary.to_original, ORIGINAL_TARGET));
  if (summary.to_older_rule > 0) lines.push(goBackLine(summary.to_older_rule, OLDER_RULE_TARGET));
  if (lines.length === 0) lines.push(RULES_MANAGE_LABEL.NO_ROWS_CHANGE);
  lines.push(RULES_MANAGE_LABEL.KEEPS_MANUAL, RULES_MANAGE_LABEL.NOT_RESTORED);
  return lines;
}

// A category with rows or rules that name it cannot be deleted; the list shows "In use" instead.
export function ownerCategoryAction(category: { in_use: boolean }): "delete" | "in_use" {
  return category.in_use ? "in_use" : "delete";
}

// The note after a category delete. 409 means it came into use, 404 that it is gone; no response or a 5xx is not
// known; any other refusal definitely deleted nothing.
export function categoryDeleteNote(status: number): string {
  if (status === STATUS_CONFLICT) return RULES_MANAGE_LABEL.CATEGORY_IN_USE;
  if (status === STATUS_NOT_FOUND) return RULES_MANAGE_LABEL.CATEGORY_GONE;
  if (isUnconfirmedStatus(status)) return RULES_MANAGE_LABEL.CATEGORY_UNCONFIRMED;
  return CATEGORY_DELETE_FAILED_MESSAGE;
}

// The link that opens the Rules page on one rule's card. The id is the only rule data in the URL.
export function rulesPageHref(ruleId: string): Route {
  return `${RULES_PAGE_PATH}?${RULE_QUERY_KEY}=${encodeURIComponent(ruleId)}` as Route;
}

// The rule id the Rules page was opened for, or null when the URL names none or an empty one.
export function ruleIdFromSearch(search: string): string | null {
  const id = new URLSearchParams(search).get(RULE_QUERY_KEY);
  return id === null || id === "" ? null : id;
}

// The element id of one rule's card on the Rules page.
export function ruleCardElementId(ruleId: string): string {
  return `rule-card-${ruleId}`;
}

export type RuleDeleteStatus = "checking" | "ready" | "failed" | "deleting" | "changed" | "gone";

// One open delete dialog. The rule is the whole stored rule as last read: its heading and revision come from it,
// and a reload replaces it. Delete is on only when the status is ready.
export type RuleDeleteState = {
  status: RuleDeleteStatus;
  rule: CashflowRuleView;
  // Counts checks; an answer is applied only for the generation that asked for it.
  generation: number;
  summary: RuleDeleteSummary | null;
  error: string | null;
};

export type RuleDeleteAction =
  | { type: "checked"; generation: number; summary: RuleDeleteSummary }
  | { type: "checkFailed"; generation: number; message: string }
  | { type: "retry" }
  | { type: "deleteStart" }
  | { type: "deleteFailed"; message: string }
  | { type: "deleteUnconfirmed" }
  | { type: "changed" }
  | { type: "reloaded"; rule: CashflowRuleView }
  | { type: "reloadFailed" }
  | { type: "gone" };

export function initialRuleDelete(rule: CashflowRuleView): RuleDeleteState {
  return { status: "checking", rule, generation: 0, summary: null, error: null };
}

// The dialog closes by Escape or the X only when no delete is in flight.
export function canCloseRuleDelete(state: RuleDeleteState): boolean {
  return state.status !== "deleting";
}

export function reduceRuleDelete(state: RuleDeleteState, action: RuleDeleteAction): RuleDeleteState {
  switch (action.type) {
    case "checked":
      if (state.status !== "checking" || action.generation !== state.generation) return state;
      return { ...state, status: "ready", summary: action.summary };
    case "checkFailed":
      if (state.status !== "checking" || action.generation !== state.generation) return state;
      return { ...state, status: "failed", error: action.message };
    case "retry":
      if (state.status !== "failed") return state;
      return { ...state, status: "checking", generation: state.generation + 1, summary: null, error: null };
    case "deleteStart":
      if (state.status !== "ready") return state;
      return { ...state, status: "deleting", error: null };
    case "deleteFailed":
      return { ...state, status: "ready", error: action.message };
    case "deleteUnconfirmed":
      // Not known whether it was deleted: Retry checks the rule again, and a rule that is gone answers so.
      return { ...state, status: "failed", summary: null, error: RULES_MANAGE_LABEL.UNCONFIRMED };
    case "changed":
      // The summary no longer applies; the rule is read again before the preview runs.
      return { ...state, status: "changed", summary: null, error: RULES_MANAGE_LABEL.CHANGED };
    case "reloaded":
      if (state.status !== "changed") return state;
      return { ...state, status: "checking", rule: action.rule, generation: state.generation + 1, summary: null };
    case "reloadFailed":
      return { ...state, status: "failed", summary: null, error: RULES_MANAGE_LABEL.RELOAD_FAILED };
    case "gone":
      return { ...state, status: "gone", summary: null, error: RULES_MANAGE_LABEL.GONE };
  }
}
