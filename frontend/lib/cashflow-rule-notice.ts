import { KIND_LABEL, MOVE_TYPE_LABEL } from "./cashflow-override";
import type { CashflowTransaction } from "./cashflow-types";
import { BUCKET, MOVE_TYPE, OVERRIDE_KIND, REVIEW_REASON, TRANSACTION_SUB } from "./cashflow-types";

export const RULE_NOTICE_LABEL = "Set by rule";
export const RULE_NOTICE_ARROW = " → ";
export const CHANGE_ONE_LABEL = "Change only this one";

const EXCHANGE_RESULT = "Exchange";

// The result words for the move and investment subs a rule can leave a row with.
const SUB_RESULT: Partial<Record<string, string>> = {
  [TRANSACTION_SUB.CARD_PAYMENT]: MOVE_TYPE_LABEL[MOVE_TYPE.CARD_PAYMENT],
  [TRANSACTION_SUB.OWN_TRANSFER]: MOVE_TYPE_LABEL[MOVE_TYPE.OWN_TRANSFER],
  [TRANSACTION_SUB.INVESTMENT_IN]: MOVE_TYPE_LABEL[MOVE_TYPE.INVESTMENT],
  [TRANSACTION_SUB.INVESTMENT_OUT]: MOVE_TYPE_LABEL[MOVE_TYPE.INVESTMENT],
  [TRANSACTION_SUB.LIQUIDITY_IN]: "Into liquidity",
  [TRANSACTION_SUB.LIQUIDITY_OUT]: "Out of liquidity",
  [TRANSACTION_SUB.AUTOMATIC_SWEEP]: "Automatic sweep",
  [TRANSACTION_SUB.INVESTMENT_TAX]: "Investment tax",
};

// A kind or category the owner typed. Either one takes the row off its rule; a month offset or a
// review flag does not.
export function hasManualEdit(row: CashflowTransaction): boolean {
  const override = row.override;
  return override !== null && (override.kind !== null || override.category !== "");
}

// True when a rule decided what the row shows. The server sends rule_id only for a rule-decided row,
// so a stored category that no longer exists does not hide the notice.
export function decidedByRule(row: CashflowTransaction): boolean {
  return row.rule_id !== null && row.rule_id !== "";
}

// The words for what the rule set: a category, or the move, investment income or exchange it chose.
// Null when the row's fields do not say which, and the notice then shows the match text alone.
export function ruleResultText(row: CashflowTransaction): string | null {
  if (row.bucket === BUCKET.INVESTMENT_INCOME) return KIND_LABEL[OVERRIDE_KIND.INVESTMENT_INCOME];
  if (row.bucket === BUCKET.MOVE) return SUB_RESULT[row.sub] ?? null;
  if (row.bucket === BUCKET.NOT_COUNTED_YET && row.review_reason === REVIEW_REASON.EXCHANGE) return EXCHANGE_RESULT;
  if (row.bucket === BUCKET.SPENDING || row.bucket === BUCKET.INCOME) return row.category !== "" ? row.category : null;
  return null;
}

// "Set by rule: <text> → <result>" for a rule-decided row, "Set by rule: <text>" when the result has
// no words, and null when the row is not rule-decided.
export function ruleNoticeText(row: CashflowTransaction): string | null {
  if (!decidedByRule(row)) return null;
  const match = row.rule_match ?? "";
  const head = match === "" ? RULE_NOTICE_LABEL : `${RULE_NOTICE_LABEL}: ${match}`;
  const result = ruleResultText(row);
  return result === null ? head : `${head}${RULE_NOTICE_ARROW}${result}`;
}
