import { NATURAL_KIND, UNTYPED_MOVE, type OverrideForm } from "./cashflow-override";
import type { NewCategoryDraft } from "./cashflow-new-category";
import {
  RULE_ACCOUNT,
  RULE_DIRECTION,
  RULE_RESULT,
  emptyRuleDraft,
  offeredResults,
  type RuleAccount,
  type RuleBody,
  type RuleDirection,
  type RuleDraft,
  type RuleResult,
} from "./cashflow-rule-form";
import { ruleFormCanSave, type RuleFormState } from "./cashflow-rule-state";
import {
  ACCOUNT_TYPE,
  BUCKET,
  MOVE_TYPE,
  OVERRIDE_KIND,
  type CashflowRulePreview,
  type CashflowTransaction,
  type MoveType,
  type OverrideCategories,
} from "./cashflow-types";

export const APPLY_SIMILAR_LABEL = "Apply to all similar transactions";
export const OVERRIDE_NOTE_TEXT = "An override changes only what is set and survives re-syncs.";

// The override note describes a single-row override. With the box on, Save creates a rule instead, so the note is hidden.
export function overrideNoteText(applyChecked: boolean): string | null {
  return applyChecked ? null : OVERRIDE_NOTE_TEXT;
}
export const APPLY_SIMILAR_MATCH_LABEL = "Match Text";
// The server's reason for a row with no result. The form computes it itself, so this is the only text it may show for that case.
export const NO_RESULT_REASON = "Choose what similar transactions should become.";
export const CARD_PURCHASE_REASON = "A card purchase can only take a spending category.";
// Not a server text: the server refuses the result too, but its reason depends on the row, so the form says it in its own words.
export const NOT_OFFERED_REASON = "This result does not fit the direction of this transaction.";
// The preview refused the text without a reason: the text does not reach this row.
export const NOT_MATCH_TEXT = "This text does not match this transaction.";

const MOVE_RESULT: Record<MoveType, RuleResult> = {
  [MOVE_TYPE.CARD_PAYMENT]: RULE_RESULT.CARD_PAYMENT,
  [MOVE_TYPE.OWN_TRANSFER]: RULE_RESULT.OWN_TRANSFER,
  [MOVE_TYPE.INVESTMENT]: RULE_RESULT.INVESTMENT,
};

export type ChosenResult = Pick<RuleDraft, "result" | "category" | "newCategory">;

const NO_RESULT: ChosenResult = { result: "", category: "", newCategory: null };

// The account type a rule for this row takes: the row's own account.
export function similarAccount(row: CashflowTransaction): RuleAccount {
  return row.account_type === ACCOUNT_TYPE.CREDIT ? RULE_ACCOUNT.CREDIT : RULE_ACCOUNT.BANK;
}

// Money out is a debit and money in a credit, as the row's amount shows it.
// A row with no amount has no sign; the rules page never offers one for such a row.
export function similarDirection(row: CashflowTransaction): Exclude<RuleDirection, ""> {
  return row.cents !== null && row.cents < 0 ? RULE_DIRECTION.DEBIT : RULE_DIRECTION.CREDIT;
}

// The result the override form has chosen. A picked kind is read as it is. Natural reads the row's own kind, and only
// a picked, stored or new category counts there: an untouched or month-only form gives no result.
export function similarChoice(row: CashflowTransaction, form: OverrideForm, categories: OverrideCategories, newCategory: NewCategoryDraft | null): ChosenResult {
  switch (form.kind) {
    case OVERRIDE_KIND.SPENDING:
      if (newCategory !== null) return { result: RULE_RESULT.SPENDING, category: "", newCategory };
      if (!categories.spending.includes(form.category)) return NO_RESULT;
      return { result: RULE_RESULT.SPENDING, category: form.category, newCategory: null };
    case OVERRIDE_KIND.INCOME:
      if (!categories.income.includes(form.category)) return NO_RESULT;
      return { result: RULE_RESULT.INCOME, category: form.category, newCategory: null };
    case OVERRIDE_KIND.MOVE:
      if (form.moveType === UNTYPED_MOVE) return NO_RESULT;
      return { result: MOVE_RESULT[form.moveType], category: "", newCategory: null };
    case OVERRIDE_KIND.INVESTMENT_INCOME:
      return { result: RULE_RESULT.INVESTMENT_INCOME, category: "", newCategory: null };
    case NATURAL_KIND:
      return naturalChoice(row, form, categories, newCategory);
  }
}

// A Natural form takes the result of the row's own kind. A category counts when the owner picked one that differs from
// the opening value, or a stored category-only edit is there; a new name counts only where Natural is spending.
function naturalChoice(row: CashflowTransaction, form: OverrideForm, categories: OverrideCategories, newCategory: NewCategoryDraft | null): ChosenResult {
  if (newCategory !== null) {
    return row.natural_kind === OVERRIDE_KIND.SPENDING ? { result: RULE_RESULT.SPENDING, category: "", newCategory } : NO_RESULT;
  }
  // A stored category counts only when the form shows it: a vanished or unfit one is not the owner's choice here.
  const changed = form.category !== row.category || row.override?.category === form.category;
  if (form.category === "" || !changed) return NO_RESULT;
  if (row.natural_kind === OVERRIDE_KIND.SPENDING && categories.spending.includes(form.category)) {
    return { result: RULE_RESULT.SPENDING, category: form.category, newCategory: null };
  }
  if (row.natural_kind === OVERRIDE_KIND.INCOME && categories.income.includes(form.category)) {
    return { result: RULE_RESULT.INCOME, category: form.category, newCategory: null };
  }
  return NO_RESULT;
}

// The draft a row's "Apply to similar" save would send. Account and direction come from the row; the result from the form.
export function similarDraft(
  row: CashflowTransaction,
  form: OverrideForm,
  categories: OverrideCategories,
  newCategory: NewCategoryDraft | null,
  text: { match: string; matchEdited: boolean },
): RuleDraft {
  return {
    ...emptyRuleDraft(),
    match: text.match,
    // An unedited suggestion is its own stored text, so it is sent as it is; an edited one never equals it.
    storedMatch: text.matchEdited ? "" : text.match,
    account: similarAccount(row),
    direction: similarDirection(row),
    ...similarChoice(row, form, categories, newCategory),
    row: { transaction_id: row.id, month_offset: form.monthOffset },
  };
}

// The probe request for a row: no text and no result, so the answer is the row's own reason and a suggested text.
export function similarProbeBody(row: CashflowTransaction) {
  return { account_type: similarAccount(row), direction: similarDirection(row), transaction_id: row.id };
}

// The reason the box is disabled, or null. The server's reason wins; the form's own checks cover the rest.
// The server's no-result answer is ignored: the form decides that itself, because the result is chosen after the probe.
export function similarReason(row: CashflowTransaction, draft: RuleDraft, serverReason: string | null): string | null {
  if (serverReason !== null && serverReason !== NO_RESULT_REASON) return serverReason;
  if (row.card_purchase && draft.result !== "" && draft.result !== RULE_RESULT.SPENDING) return CARD_PURCHASE_REASON;
  if (draft.result === "") return NO_RESULT_REASON;
  if (!offeredResults(draft.account, draft.direction).includes(draft.result)) return NOT_OFFERED_REASON;
  return null;
}

// The text the preview refused without naming a reason: the save would be refused, so the form says why.
export function similarPreviewRefusal(preview: CashflowRulePreview | null): string | null {
  if (preview === null || preview.transaction_decided !== false) return null;
  return (preview.transaction_reason ?? null) === null ? NOT_MATCH_TEXT : null;
}

// The box's reason. Reasons the typed text causes come from the preview and apply only while the box is on, so
// unchecking never leaves the box locked. The row's own probe reason is not about the text and always applies.
export function similarBoxReason(input: {
  checked: boolean;
  row: CashflowTransaction;
  draft: RuleDraft;
  probeReason: string | null;
  preview: CashflowRulePreview | null;
}): string | null {
  const typed = input.checked ? input.preview : null;
  return similarReason(input.row, input.draft, typed?.transaction_reason ?? input.probeReason) ?? similarPreviewRefusal(typed);
}

// A committed row is future-dated: the rule applies to it from its date, and the form says so.
export function committedNotice(row: CashflowTransaction): string | null {
  return row.bucket === BUCKET.COMMITTED ? `This transaction is committed. The rule applies to it from ${row.date}.` : null;
}

// Save needs no disabled reason, a ready draft with a current preview, and a preview that says the row takes the rule.
export function similarCanSave(state: RuleFormState, categories: OverrideCategories, reason: string | null): boolean {
  if (reason !== null || !ruleFormCanSave(state, categories)) return false;
  const preview = state.preview;
  if (preview === null || preview.status !== "ready") return false;
  return preview.preview.transaction_decided === true && (preview.preview.transaction_reason ?? null) === null;
}

export type SubmitPlan = { kind: "none" } | { kind: "override" } | { kind: "rule"; body: RuleBody };

// What Save does. Checked: one rule create with the body that was previewed, and no override write. Unchecked: the
// override write only, and never a rule.
export function applySubmitPlan(input: {
  checked: boolean;
  overrideCanSave: boolean;
  ruleCanSave: boolean;
  body: RuleBody | null;
  previewedKey: string | null;
  key: string;
}): SubmitPlan {
  if (!input.checked) return input.overrideCanSave ? { kind: "override" } : { kind: "none" };
  if (!input.ruleCanSave || input.body === null || input.previewedKey !== input.key) return { kind: "none" };
  return { kind: "rule", body: input.body };
}
