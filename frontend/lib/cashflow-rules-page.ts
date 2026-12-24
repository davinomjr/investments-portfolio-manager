import { RULE_ACCOUNT, RULE_DIRECTION } from "./cashflow-rule-form";
import type { CashflowRuleFacts, CashflowRuleView } from "./cashflow-types";

export const RULES_PAGE_LABEL = {
  HEADING: "Cash Flow Rules",
  NEW_RULE: "+ New Rule",
  EMPTY: "No rules yet. Add one to change what similar transactions become.",
  LOADING: "Loading rules…",
  RETRY: "Retry",
  NO_MATCH: "No transactions match",
  NOT_WORKING: "Not working",
  IMPORTED: "Imported. Keep CASHFLOW_RULES unchanged until rollback is no longer needed.",
  ROWS_HEADING: "Transactions This Rule Decides",
  ROWS_EMPTY: "This rule decides no transactions.",
  ROWS_NOT_WORKING: "This rule is not working, so it applies to no transactions.",
  SAVED_REFRESH_FAILED: "Saved, but the rules could not be refreshed.",
  CATEGORIES_FAILED: "Could not load the categories. New Rule stays off until they load.",
  ROWS_LOADING: "Loading transactions…",
  ROWS_LOAD_FAILED: "Could not load transactions.",
} as const;

export const RULE_ROWS_PAGE_SIZE = 100;

const SCOPE_SEPARATOR = " · ";
const CARD_SCOPE = "Cards";
const BANK_SCOPE = "Bank accounts";
const SCOPE_OUT = "money out";
const SCOPE_IN = "money in";
const SCOPE_PURCHASES = "purchases";
const SCOPE_ALL = "all";
const RESULT_SEPARATOR = " → ";
const OTHER_RESULT_TEXT = "Other result";

// Result words for a stored move type or class. Move types take precedence over the class they store.
const MOVE_TYPE_RESULT: Record<string, string> = {
  card_payment: "Card payment",
  own_transfer: "Own transfer",
  investment: "Investment",
};
const CLASS_RESULT: Record<string, string> = {
  card_payment: "Card payment",
  same_person_transfer: "Own transfer",
  investment_move: "Investment",
  investment_income: "Investment income",
};
// A spending or income class with no category: a category, when set, is the result instead.
const KIND_CLASS_RESULT: Record<string, string> = {
  spending: "Spending",
  income: "Income",
};

// The scope in words. A card has no "money out" scope: its debits are purchases.
export function ruleScopeText(accountType: string, direction: string): string {
  const side = accountType === RULE_ACCOUNT.CREDIT ? CARD_SCOPE : BANK_SCOPE;
  if (direction === RULE_DIRECTION.DEBIT) {
    return accountType === RULE_ACCOUNT.CREDIT ? `${side}${SCOPE_SEPARATOR}${SCOPE_PURCHASES}` : `${side}${SCOPE_SEPARATOR}${SCOPE_OUT}`;
  }
  if (direction === RULE_DIRECTION.CREDIT) return `${side}${SCOPE_SEPARATOR}${SCOPE_IN}`;
  return `${side}${SCOPE_SEPARATOR}${SCOPE_ALL}`;
}

// The result in words: a move type or class first, then the category. Only a rule with neither is "Other result".
export function ruleResultText(rule: Pick<CashflowRuleView, "move_type" | "class" | "category">): string {
  if (MOVE_TYPE_RESULT[rule.move_type] !== undefined) return MOVE_TYPE_RESULT[rule.move_type];
  if (CLASS_RESULT[rule.class] !== undefined) return CLASS_RESULT[rule.class];
  if (rule.category !== "") return rule.category;
  if (KIND_CLASS_RESULT[rule.class] !== undefined) return KIND_CLASS_RESULT[rule.class];
  return OTHER_RESULT_TEXT;
}

export function ruleMatchLine(rule: Pick<CashflowRuleView, "match" | "move_type" | "class" | "category">): string {
  return `${rule.match}${RESULT_SEPARATOR}${ruleResultText(rule)}`;
}

// "1 transaction" or "N transactions".
export function ruleCountText(count: number): string {
  return count === 1 ? "1 transaction" : `${count} transactions`;
}

const NOTICE_NO_DECISION = "but decides none:";
const NOTICE_NOT_NEEDED = "Not needed right now:";
const NOTICE_PARTS: { count: (facts: CashflowRuleFacts) => number; text: string }[] = [
  { count: (facts) => facts.edited, text: "edited by hand" },
  { count: (facts) => facts.protected, text: "that rules never change" },
  { count: (facts) => facts.future, text: "dated in the future" },
  { count: (facts) => facts.newer, text: "covered by a newer rule" },
];

// The notice on a card, or null. An invalid rule shows only its reason. Without facts (an old backend) the
// only notice is "No transactions match" at zero.
export function ruleNoticeText(rule: Pick<CashflowRuleView, "count" | "invalid_reason" | "facts">): string | null {
  if (rule.invalid_reason !== null) return null;
  const facts = rule.facts;
  if (facts === undefined || facts === null) return rule.count === 0 ? RULES_PAGE_LABEL.NO_MATCH : null;
  if (facts.fits === 0) return RULES_PAGE_LABEL.NO_MATCH;
  if (facts.decided === 0) {
    const parts = NOTICE_PARTS.filter((part) => part.count(facts) > 0).map((part) => `${part.count(facts)} ${part.text}`);
    const head = `Fits ${ruleCountText(facts.fits)} ${NOTICE_NO_DECISION}`;
    return parts.length > 0 ? `${head} ${parts.join(", ")}` : head;
  }
  if (facts.not_needed) {
    const subject = facts.decided === 1 ? "its transaction gets" : "its transactions get";
    return `${NOTICE_NOT_NEEDED} ${subject} the same result without it`;
  }
  return null;
}

// A skipped rule is one the validator refused; its reason is the validator's fixed text. Skipped rules never show a notice.
export type RuleCardView = {
  id: string;
  matchLine: string;
  scope: string;
  countText: string;
  lastMatchText: string | null;
  notice: string | null;
  skipped: boolean;
  reason: string | null;
};

export function ruleCardView(rule: CashflowRuleView): RuleCardView {
  return {
    id: rule.id,
    matchLine: ruleMatchLine(rule),
    scope: ruleScopeText(rule.account_type, rule.direction),
    countText: ruleCountText(rule.count),
    lastMatchText: rule.last_match_date === null ? null : `Last match ${rule.last_match_date}`,
    notice: ruleNoticeText(rule),
    skipped: rule.invalid_reason !== null,
    reason: rule.invalid_reason,
  };
}

// After a save the list reads again. A failed read then says the save happened, so the owner does not save twice.
// Once shown, the same text stays until a read succeeds.
export function rulesLoadError(savedBefore: boolean, message: string): string {
  return savedBefore ? RULES_PAGE_LABEL.SAVED_REFRESH_FAILED : message;
}

// A skipped rule decides no rows, so an empty list is not a "no match" result.
export function rowsEmptyText(skipped: boolean): string {
  return skipped ? RULES_PAGE_LABEL.ROWS_NOT_WORKING : RULES_PAGE_LABEL.ROWS_EMPTY;
}
