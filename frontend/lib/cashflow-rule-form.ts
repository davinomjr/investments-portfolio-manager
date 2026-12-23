import { CashflowFetchError, RULE_PREVIEW_FAILED_MESSAGE } from "./cashflow-messages";
import { newCategoryHint, newCategoryReady, type NewCategoryDraft } from "./cashflow-new-category";
import type { CashflowRulePreview, CashflowRuleView, OverrideCategories } from "./cashflow-types";

export const RULE_PREVIEW_DEBOUNCE_MS = 400;
export const RULE_MATCH_MIN = 3;
export const RULE_MATCH_HINT = `Type at least ${RULE_MATCH_MIN} characters to match.`;
export const RULE_RESULT_HINT = "Choose what matching transactions become.";
export const RULE_CATEGORY_HINT = "Choose a category.";
export const RULE_PREVIEW_PENDING_TEXT = "Checking the preview…";
export const RULE_PREVIEW_INCOMPLETE_TEXT = "The preview appears once the rule is complete.";
export const RULE_CHANGED_NOTE = "This rule changed elsewhere. Your values are kept; check the preview and save again.";
export const RULE_GONE_NOTE = "This rule no longer exists.";
export const RULE_NOT_EDITABLE_NOTE = "This rule can no longer be edited here.";
export const RULE_RELOAD_FAILED_NOTE = "This rule changed elsewhere and could not be read again. Retry to load it.";
const RULE_NOT_FOUND_STATUS = 404;
const RULE_NOT_FOUND_DETAIL = "rule not found";
export const COUNTED_OTHER_SIDE_TEXT = "Counted on the other side";
export const MONEY_IN_OTHER_SIDE_TEXT = "Money in is counted on the other side";
const RULE_CHANGED_STATUS = 409;
const RULE_CHANGED_DETAIL = "rule changed";

export const RULE_ACCOUNT = { BANK: "BANK", CREDIT: "CREDIT" } as const;
export type RuleAccount = (typeof RULE_ACCOUNT)[keyof typeof RULE_ACCOUNT];

export const RULE_DIRECTION = { ANY: "", DEBIT: "debit", CREDIT: "credit" } as const;
export type RuleDirection = (typeof RULE_DIRECTION)[keyof typeof RULE_DIRECTION];

export const RULE_RESULT = {
  SPENDING: "spending",
  INCOME: "income",
  CARD_PAYMENT: "card_payment",
  OWN_TRANSFER: "own_transfer",
  INVESTMENT: "investment",
  INVESTMENT_INCOME: "investment_income",
} as const;
export type RuleResult = (typeof RULE_RESULT)[keyof typeof RULE_RESULT];

export const RULE_RESULT_LABEL: Record<RuleResult, string> = {
  [RULE_RESULT.SPENDING]: "Spending category",
  [RULE_RESULT.INCOME]: "Income category",
  [RULE_RESULT.CARD_PAYMENT]: "Card payment",
  [RULE_RESULT.OWN_TRANSFER]: "Own transfer",
  [RULE_RESULT.INVESTMENT]: "Investment",
  [RULE_RESULT.INVESTMENT_INCOME]: "Investment income",
};

export const RULE_ACCOUNT_LABEL: Record<RuleAccount, string> = {
  [RULE_ACCOUNT.BANK]: "Bank accounts",
  [RULE_ACCOUNT.CREDIT]: "Cards",
};

export const RULE_DIRECTION_LABEL: Record<RuleDirection, string> = {
  [RULE_DIRECTION.ANY]: "Any direction",
  [RULE_DIRECTION.DEBIT]: "Money out",
  [RULE_DIRECTION.CREDIT]: "Money in",
};

// The transaction a create applies to, and the month offset the form holds for it. Set only by "Apply to similar".
export type RuleRow = { transaction_id: string; month_offset: number };

// The form's draft. Result "" means none chosen. newCategory is set while the owner types a new spending category.
// storedMatch is the text the rule was read with ("" for a new rule). While match equals it, it is sent byte for byte.
export type RuleDraft = {
  match: string;
  storedMatch: string;
  account: RuleAccount;
  direction: RuleDirection;
  result: RuleResult | "";
  category: string;
  newCategory: NewCategoryDraft | null;
  row?: RuleRow;
};

// The request body of a create, or of an edit before its revision is added. transaction_id and month_offset
// are sent only by a create that applies to one row.
export type RuleBody = {
  match: string;
  account_type: RuleAccount;
  direction?: Exclude<RuleDirection, "">;
  result: { class?: string; category?: string; move_type?: string };
  new_category?: string;
  transaction_id?: string;
  month_offset?: number;
};

// The preview a row asks for before any text is typed: no match and no result. The server answers with the
// row's reason, or the suggested text when there is none.
export type RuleProbeBody = {
  account_type: RuleAccount;
  direction: Exclude<RuleDirection, "">;
  transaction_id: string;
};

// The class and move type a result stores. Spending and income store a category instead.
const RESULT_FIELDS: Record<Exclude<RuleResult, "spending" | "income">, { class: string; move_type?: string }> = {
  card_payment: { class: "card_payment", move_type: "card_payment" },
  own_transfer: { class: "same_person_transfer", move_type: "own_transfer" },
  investment: { class: "investment_move", move_type: "investment" },
  investment_income: { class: "investment_income" },
};

export function emptyRuleDraft(): RuleDraft {
  return {
    match: "",
    storedMatch: "",
    account: RULE_ACCOUNT.BANK,
    direction: RULE_DIRECTION.ANY,
    result: "",
    category: "",
    newCategory: null,
  };
}

// The results offered for money out (debit) or money in (credit). Any direction offers only what works for both.
function offeredForSide(account: RuleAccount, moneyIn: boolean): RuleResult[] {
  if (account === RULE_ACCOUNT.CREDIT) return moneyIn ? [RULE_RESULT.SPENDING, RULE_RESULT.CARD_PAYMENT] : [RULE_RESULT.SPENDING];
  if (moneyIn) {
    return [
      RULE_RESULT.SPENDING,
      RULE_RESULT.INCOME,
      RULE_RESULT.CARD_PAYMENT,
      RULE_RESULT.OWN_TRANSFER,
      RULE_RESULT.INVESTMENT,
      RULE_RESULT.INVESTMENT_INCOME,
    ];
  }
  return [RULE_RESULT.SPENDING, RULE_RESULT.CARD_PAYMENT, RULE_RESULT.OWN_TRANSFER, RULE_RESULT.INVESTMENT, RULE_RESULT.INVESTMENT_INCOME];
}

// The results the form offers for an account and direction. Any direction keeps the results both sides take.
export function offeredResults(account: RuleAccount, direction: RuleDirection): RuleResult[] {
  if (direction === RULE_DIRECTION.DEBIT) return offeredForSide(account, false);
  if (direction === RULE_DIRECTION.CREDIT) return offeredForSide(account, true);
  const moneyIn = offeredForSide(account, true);
  return offeredForSide(account, false).filter((result) => moneyIn.includes(result));
}

// Changes one or more fields and clears the result when the new account or direction does not offer it.
export function changeRuleDraft(draft: RuleDraft, changes: Partial<RuleDraft>): RuleDraft {
  const next: RuleDraft = { ...draft, ...changes };
  if (next.result !== "" && !offeredResults(next.account, next.direction).includes(next.result)) {
    return { ...next, result: "", category: "", newCategory: null };
  }
  return next;
}

// The categories a result can take. Only spending and income take one.
export function categoryOptionsFor(result: RuleResult | "", categories: OverrideCategories): string[] {
  if (result === RULE_RESULT.SPENDING) return categories.spending;
  if (result === RULE_RESULT.INCOME) return categories.income;
  return [];
}

// The note under the result for a move that lands on no Moves line: a card credit typed as a card payment, money in
// typed as an own transfer. With Any direction only the money in part is on the other side.
export function otherSideNote(account: RuleAccount, direction: RuleDirection, result: RuleResult | ""): string | null {
  if (result === RULE_RESULT.CARD_PAYMENT) return account === RULE_ACCOUNT.CREDIT ? COUNTED_OTHER_SIDE_TEXT : null;
  if (result !== RULE_RESULT.OWN_TRANSFER || direction === RULE_DIRECTION.DEBIT) return null;
  return direction === RULE_DIRECTION.CREDIT ? COUNTED_OTHER_SIDE_TEXT : MONEY_IN_OTHER_SIDE_TEXT;
}

// The match text as sent. The stored text goes out unchanged until the owner edits it; edited text is trimmed.
export function matchText(draft: RuleDraft): string {
  return draft.match === draft.storedMatch ? draft.match : draft.match.trim();
}

export function matchLongEnough(draft: RuleDraft): boolean {
  return [...draft.match.trim()].length >= RULE_MATCH_MIN;
}

// True when Save could send this draft: a long enough text, an offered result, and a category the form can name.
export function ruleDraftReady(draft: RuleDraft, categories: OverrideCategories): boolean {
  if (!matchLongEnough(draft) || draft.result === "") return false;
  if (!offeredResults(draft.account, draft.direction).includes(draft.result)) return false;
  if (draft.result === RULE_RESULT.SPENDING && draft.newCategory !== null) return newCategoryReady(draft.newCategory);
  if (draft.result === RULE_RESULT.SPENDING || draft.result === RULE_RESULT.INCOME) {
    return categoryOptionsFor(draft.result, categories).includes(draft.category);
  }
  return true;
}

// The request body for a draft, or null when the draft is not ready. A new spending category is sent by name;
// the server creates it and points the rule at it.
export function ruleBody(draft: RuleDraft, categories: OverrideCategories): RuleBody | null {
  if (!ruleDraftReady(draft, categories)) return null;
  const body: RuleBody = { match: matchText(draft), account_type: draft.account, result: {} };
  if (draft.direction !== RULE_DIRECTION.ANY) body.direction = draft.direction;
  if (draft.result === RULE_RESULT.SPENDING && draft.newCategory !== null) {
    body.new_category = draft.newCategory.name.trim();
  } else if (draft.result === RULE_RESULT.SPENDING || draft.result === RULE_RESULT.INCOME) {
    body.result.category = draft.category;
  } else if (draft.result !== "") {
    Object.assign(body.result, RESULT_FIELDS[draft.result]);
  }
  if (draft.row !== undefined) {
    body.transaction_id = draft.row.transaction_id;
    body.month_offset = draft.row.month_offset;
  }
  return body;
}

// The draft a stored rule opens with, or null when the form cannot express it (view and delete only).
export function draftFromRule(rule: CashflowRuleView, categories: OverrideCategories): RuleDraft | null {
  if (!rule.editable) return null;
  const draft = emptyRuleDraft();
  draft.match = rule.match;
  draft.storedMatch = rule.match;
  draft.account = rule.account_type === RULE_ACCOUNT.CREDIT ? RULE_ACCOUNT.CREDIT : RULE_ACCOUNT.BANK;
  draft.direction = rule.direction === RULE_DIRECTION.DEBIT || rule.direction === RULE_DIRECTION.CREDIT ? rule.direction : RULE_DIRECTION.ANY;
  if (rule.class === RESULT_FIELDS.investment_income.class) return { ...draft, result: RULE_RESULT.INVESTMENT_INCOME };
  if (rule.move_type === RULE_RESULT.CARD_PAYMENT || rule.class === RESULT_FIELDS.card_payment.class) {
    return { ...draft, result: RULE_RESULT.CARD_PAYMENT };
  }
  if (rule.move_type === RULE_RESULT.OWN_TRANSFER || rule.class === RESULT_FIELDS.own_transfer.class) {
    return { ...draft, result: RULE_RESULT.OWN_TRANSFER };
  }
  if (rule.move_type === RULE_RESULT.INVESTMENT || rule.class === RESULT_FIELDS.investment.class) {
    return { ...draft, result: RULE_RESULT.INVESTMENT };
  }
  if (rule.category === "") return null;
  const result = categories.income.includes(rule.category) ? RULE_RESULT.INCOME : RULE_RESULT.SPENDING;
  return { ...draft, result, category: rule.category };
}

// The preview request body. An edit names its rule; a create does not.
export function previewBody(ruleId: string | null, body: RuleBody): RuleBody & { rule_id?: string } {
  return ruleId === null ? body : { rule_id: ruleId, ...body };
}

// The key that ties a preview to the exact draft it was run for. A preview is current only while its key is.
export function draftKey(ruleId: string | null, body: RuleBody): string {
  return JSON.stringify(previewBody(ruleId, body));
}

// seq counts accepted answers, so two answers for the same key are told apart by the rows list.
export type ReadyPreview = { key: string; seq: number; status: "ready"; preview: CashflowRulePreview };
export type FailedPreview = { key: string; status: "failed"; message: string };
export type PreviewState = ReadyPreview | FailedPreview;

// True when the state holds a preview of this exact key and it succeeded.
export function previewMatchesDraft(state: PreviewState | null, key: string): state is ReadyPreview {
  return state !== null && state.key === key && state.status === "ready";
}

// Save needs a ready draft, a preview of the same draft, and no save in flight.
export function saveEnabled(draft: RuleDraft, categories: OverrideCategories, state: PreviewState | null, key: string, saving: boolean): boolean {
  return !saving && ruleDraftReady(draft, categories) && previewMatchesDraft(state, key);
}

function plural(count: number, one: string, many: string): string {
  return count === 1 ? one : many;
}

// The summary lines under the form, in reading order. Only counts the preview computed are said.
export function previewLines(preview: CashflowRulePreview): string[] {
  const noun = preview.account_type === RULE_ACCOUNT.CREDIT ? "card" : "bank";
  const lines = [`Matches ${preview.matches} of ${preview.total} ${noun} transactions`];
  if (preview.changed === 0) {
    lines.push("No transactions change");
  } else {
    const transactions = `${preview.changed} ${plural(preview.changed, "transaction changes", "transactions change")}`;
    lines.push(`${transactions} over ${preview.changed_months} ${plural(preview.changed_months, "month", "months")}`);
  }
  if (preview.keep_manual_edit > 0) {
    const keep = preview.keep_manual_edit;
    lines.push(`${keep} ${plural(keep, "keeps", "keep")} your manual edit`);
  }
  const overlap = preview.overlap;
  if (overlap !== undefined && overlap.also_matched_older_rules > 0) {
    const older = overlap.also_matched_older_rules;
    lines.push(`Also matched by ${older} older ${plural(older, "rule", "rules")}; this one wins`);
  }
  if (overlap !== undefined && overlap.newer_rules_win > 0) {
    const newer = overlap.newer_rules_win;
    const verb = newer === 1 ? "wins" : "win";
    lines.push(`${newer} newer ${plural(newer, "rule", "rules")} ${verb} on ${overlap.newer_rules_win_rows} of these`);
  }
  return lines;
}

// The reason Save is off for the draft itself, or null when the draft is ready. The preview state is not judged here.
export function ruleDraftHint(draft: RuleDraft, categories: OverrideCategories): string | null {
  if (!matchLongEnough(draft)) return RULE_MATCH_HINT;
  if (draft.result === "") return RULE_RESULT_HINT;
  if (draft.result === RULE_RESULT.SPENDING && draft.newCategory !== null) return newCategoryHint(draft.newCategory);
  if (draft.result === RULE_RESULT.SPENDING || draft.result === RULE_RESULT.INCOME) {
    return categoryOptionsFor(draft.result, categories).includes(draft.category) ? null : RULE_CATEGORY_HINT;
  }
  return null;
}

// True for the server's refusal of a stale revision. The form keeps its values and reloads the rule.
export function isRuleChanged(error: unknown): boolean {
  return error instanceof CashflowFetchError && error.status === RULE_CHANGED_STATUS && error.message === RULE_CHANGED_DETAIL;
}

// True for the server's answer that the rule no longer exists, from a save or a preview.
export function isRuleGone(error: unknown): boolean {
  return error instanceof CashflowFetchError && error.status === RULE_NOT_FOUND_STATUS && error.message === RULE_NOT_FOUND_DETAIL;
}

// The text for a failed preview: the server's fixed text when it sent one, otherwise the preview fallback.
export function previewErrorText(error: unknown): string {
  return error instanceof CashflowFetchError ? error.message : RULE_PREVIEW_FAILED_MESSAGE;
}
