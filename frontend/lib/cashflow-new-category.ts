import { CashflowFetchError } from "./cashflow-messages";
import type { OverridePatch } from "./cashflow-client";
import { NATURAL_KIND, buildOverridePatch, type KindChoice, type OverrideForm, type ReviewAction } from "./cashflow-override";
import type { CashflowTransaction, NaturalKind, OverrideCategories } from "./cashflow-types";
import { OVERRIDE_KIND } from "./cashflow-types";

// The select value for "+ New category…". NUL is a control character, which no stored name can hold.
export const NEW_CATEGORY_VALUE = "\u0000new-category";
export const NEW_CATEGORY_LABEL = "+ New category…";
export const NEW_CATEGORY_NAME_MIN = 1;
export const NEW_CATEGORY_NAME_MAX = 30;
export const TAKEN_MESSAGE = "Already exists";

// The server's 409 for a name taken ignoring case and accents. Its detail text is the only signal.
const TAKEN_STATUS = 409;
const TAKEN_DETAIL = "category already exists";
const LENGTH_HINT = `Type a name of ${NEW_CATEGORY_NAME_MIN} to ${NEW_CATEGORY_NAME_MAX} characters.`;

// The typed name and whether the server refused it. The typed name is kept on every failure.
export type NewCategoryDraft = {
  name: string;
  taken: boolean;
};

export function newCategoryDraft(): NewCategoryDraft {
  return { name: "", taken: false };
}

// Spending only: the entry is offered where the kind, or the natural one, resolves to spending.
export function newCategoryOffered(kind: KindChoice, naturalKind: NaturalKind): boolean {
  const resolved = kind === NATURAL_KIND ? naturalKind : kind;
  return resolved === OVERRIDE_KIND.SPENDING;
}

// Length is counted in characters, as the server counts runes, after trimming. The server is the authority.
export function newCategoryNameValid(name: string): boolean {
  const length = [...name.trim()].length;
  return length >= NEW_CATEGORY_NAME_MIN && length <= NEW_CATEGORY_NAME_MAX;
}

// Case and Latin combining marks are ignored. The server folds all Unicode marks, so a non-Latin
// mark could be taken on the server and not here; the 409 still catches it.
export function foldCategoryName(name: string): string {
  return name.trim().toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").normalize("NFC");
}

// The stored spending category the typed name would collide with, or null. Only a spending
// category is offered as "use it", because the form is always for spending.
export function existingSpendingCategory(name: string, categories: OverrideCategories): string | null {
  const folded = foldCategoryName(name);
  if (folded === "") return null;
  return categories.spending.find((stored) => foldCategoryName(stored) === folded) ?? null;
}

// The hint for an invalid length. A taken name is shown by the component, not here.
export function newCategoryHint(draft: NewCategoryDraft): string | null {
  return newCategoryNameValid(draft.name) ? null : LENGTH_HINT;
}

// Save waits for a valid name that the server has not refused.
export function newCategoryReady(draft: NewCategoryDraft): boolean {
  return newCategoryNameValid(draft.name) && !draft.taken;
}

export function editNewCategoryName(draft: NewCategoryDraft, name: string): NewCategoryDraft {
  return { ...draft, name, taken: false };
}

export function markNewCategoryTaken(draft: NewCategoryDraft): NewCategoryDraft {
  return { ...draft, taken: true };
}

// True only for the server's taken-name refusal. Every other failure leaves the draft as it is.
export function isCategoryTaken(error: unknown): boolean {
  return error instanceof CashflowFetchError && error.status === TAKEN_STATUS && error.message === TAKEN_DETAIL;
}

// The PATCH for a save that creates the typed category. The new name replaces the category field:
// the server stores it and points the row at it. Kind, review and month changes are unchanged.
export function buildNewCategoryPatch(
  row: CashflowTransaction,
  form: OverrideForm,
  action: ReviewAction,
  categories: OverrideCategories,
  name: string,
): OverridePatch {
  const patch = buildOverridePatch(row, form, action, categories);
  delete patch.category;
  return { ...patch, new_category: name.trim() };
}
