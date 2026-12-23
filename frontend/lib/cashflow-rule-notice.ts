import type { CashflowTransaction } from "./cashflow-types";
import { BUCKET, TRANSACTION_SUB } from "./cashflow-types";

export const RULE_NOTICE_LABEL = "Set by rule";
export const RULE_NOTICE_ARROW = " → ";
export const CHANGE_ONE_LABEL = "Change only this one";

const INVESTMENT_RESULT = "Investment";
const INVESTMENT_INCOME_RESULT = "Investment income";

// The result words for a move a rule can set, keyed by the row's sub.
const MOVE_RESULT: Partial<Record<string, string>> = {
  [TRANSACTION_SUB.CARD_PAYMENT]: "Card payment",
  [TRANSACTION_SUB.OWN_TRANSFER]: "Own transfer",
  [TRANSACTION_SUB.INVESTMENT_IN]: INVESTMENT_RESULT,
  [TRANSACTION_SUB.INVESTMENT_OUT]: INVESTMENT_RESULT,
};

// A kind or category the owner typed. Either one takes the row off its rule; a month offset or a
// review flag does not.
export function hasManualEdit(row: CashflowTransaction): boolean {
  const override = row.override;
  return override !== null && (override.kind !== null || override.category !== "");
}

// True when a rule decided what the row shows and the owner has not edited its kind or category.
export function decidedByRule(row: CashflowTransaction): boolean {
  return row.rule_id !== null && row.rule_id !== "" && !hasManualEdit(row);
}

// The words for what the rule set: a category, or the move or investment income it chose. Null when
// the row's fields do not say which.
export function ruleResultText(row: CashflowTransaction): string | null {
  if (row.bucket === BUCKET.INVESTMENT_INCOME) return INVESTMENT_INCOME_RESULT;
  if (row.bucket === BUCKET.MOVE) return MOVE_RESULT[row.sub] ?? null;
  if (row.bucket === BUCKET.SPENDING || row.bucket === BUCKET.INCOME) return row.category !== "" ? row.category : null;
  return null;
}

// "Set by rule: <text> → <result>" for a rule-decided row, otherwise null.
export function ruleNoticeText(row: CashflowTransaction): string | null {
  if (!decidedByRule(row)) return null;
  const result = ruleResultText(row);
  if (result === null) return null;
  const match = row.rule_match ?? "";
  if (match === "") return `${RULE_NOTICE_LABEL}${RULE_NOTICE_ARROW}${result}`;
  return `${RULE_NOTICE_LABEL}: ${match}${RULE_NOTICE_ARROW}${result}`;
}
