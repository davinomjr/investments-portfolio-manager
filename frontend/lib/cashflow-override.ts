import type { CashflowTransaction, NaturalKind, OverrideCategories, OverrideKind } from "./cashflow-types";
import { OVERRIDE_KIND } from "./cashflow-types";
import type { OverridePatch } from "./cashflow-client";

// The form's "no override" choice. The row keeps its bucket until the owner picks a kind.
export const NATURAL_KIND = "natural" as const;
export type KindChoice = OverrideKind | typeof NATURAL_KIND;

export const REVIEW_ACTION = {
  SAVE: "save",
  MARK_REVIEWED: "mark_reviewed",
  MARK_UNREVIEWED: "mark_unreviewed",
} as const;
export type ReviewAction = (typeof REVIEW_ACTION)[keyof typeof REVIEW_ACTION];

export type OverrideForm = {
  kind: KindChoice;
  // "" means no category chosen: the seed mapping applies.
  category: string;
  monthOffset: number;
};

export type MonthOffsetOption = {
  offset: number;
  label: string;
};

const MONTH_NAMES = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
] as const;

const NO_OFFSET = 0;
const MONTH_OFFSETS = [-1, 0, 1] as const;

// The form starts from what the row shows now: the owner's kind or the natural one, the
// category it is counted under, and the stored month offset.
export function formFromRow(row: CashflowTransaction): OverrideForm {
  return {
    kind: row.override?.kind ?? NATURAL_KIND,
    category: row.category,
    monthOffset: row.override?.month_offset ?? NO_OFFSET,
  };
}

// The categories an owner can pick for a kind. Move and investment income take none, and the
// natural choice follows the row's natural kind, not its bucket.
export function categoryOptions(kind: KindChoice, naturalKind: NaturalKind, categories: OverrideCategories): string[] {
  const resolved = kind === NATURAL_KIND ? naturalKind : kind;
  if (resolved === OVERRIDE_KIND.SPENDING) return categories.spending;
  if (resolved === OVERRIDE_KIND.INCOME) return categories.income;
  return [];
}

// Offsets are relative to the row's own month, from its date.
export function monthOffsetOptions(date: string): MonthOffsetOption[] {
  const year = Number(date.slice(0, 4));
  const monthIndex = Number(date.slice(5, 7)) - 1;
  return MONTH_OFFSETS.map((offset) => {
    const shifted = new Date(Date.UTC(year, monthIndex + offset, 1));
    return { offset, label: `${MONTH_NAMES[shifted.getUTCMonth()]} ${shifted.getUTCFullYear()}` };
  });
}

// Mark Reviewed is offered on an unreviewed row, and on a reviewed row whose stored category is
// a known override category that its effective kind does not take: Mark Reviewed drops that
// category, so the row can leave the queue. Otherwise a reviewed row gets Mark Unreviewed.
export function reviewActionFor(row: CashflowTransaction, categories: OverrideCategories): ReviewAction {
  if (row.override?.reviewed !== true) return REVIEW_ACTION.MARK_REVIEWED;
  return storedCategoryUnfit(row, categories) ? REVIEW_ACTION.MARK_REVIEWED : REVIEW_ACTION.MARK_UNREVIEWED;
}

// A stored category is unfit when it is known and the effective kind (the owner's kind, else the
// natural one) does not take it. A row with no effective kind has nothing to be unfit for.
function storedCategoryUnfit(row: CashflowTransaction, categories: OverrideCategories): boolean {
  const stored = row.override?.category ?? "";
  const known = categories.spending.includes(stored) || categories.income.includes(stored);
  if (stored === "" || !known) return false;
  const kind = row.override?.kind ?? row.natural_kind;
  if (kind === "") return false;
  return !categoryOptions(kind, row.natural_kind, categories).includes(stored);
}

// An explicit spending or income kind needs a category from the list. Natural does not: the seed
// mapping applies, and Move and investment income take none.
export function categoryRequired(kind: KindChoice): boolean {
  return kind === OVERRIDE_KIND.SPENDING || kind === OVERRIDE_KIND.INCOME;
}

// The form after the owner picks a kind. Back on the initial kind restores the stored category.
// Any other kind keeps the category only when it fits; Natural clears it, so Save sends null.
export function formWithKind(row: CashflowTransaction, form: OverrideForm, kind: KindChoice, categories: OverrideCategories): OverrideForm {
  const initial = formFromRow(row);
  if (kind === initial.kind) return { ...form, kind, category: initial.category };
  if (kind === NATURAL_KIND) return { ...form, kind, category: "" };
  const fits = categoryOptions(kind, row.natural_kind, categories).includes(form.category);
  return { ...form, kind, category: fits ? form.category : "" };
}

// Save is blocked only when the patch would set a kind or category that Save cannot send
// validly. A month-only change, a review action or Natural never needs a category.
export function canSaveOverride(row: CashflowTransaction, form: OverrideForm, categories: OverrideCategories): boolean {
  const patch = buildOverridePatch(row, form, REVIEW_ACTION.SAVE, categories);
  if (patch.kind === undefined && patch.category === undefined) return true;
  if (!categoryRequired(form.kind)) return true;
  return categoryOptions(form.kind, row.natural_kind, categories).includes(form.category);
}

// Hint text under the form when Save is blocked, or null when it is not.
export function categoryHint(row: CashflowTransaction, form: OverrideForm, categories: OverrideCategories): string | null {
  if (canSaveOverride(row, form, categories)) return null;
  return "Choose a category for this kind to save.";
}

// Only changed fields are sent. Writing a field marks the row reviewed on the server, so Save
// sends no reviewed key; the review actions send it explicitly.
//
// A kind change always sends the category the form shows when it fits the new kind, even if it
// is unchanged, because the stored category can differ from the one displayed. Otherwise the
// category is cleared. Writing a category alone sends just that category.
export function buildOverridePatch(
  row: CashflowTransaction,
  form: OverrideForm,
  action: ReviewAction,
  categories: OverrideCategories,
): OverridePatch {
  const initial = formFromRow(row);
  const patch: OverridePatch = {};
  if (form.kind !== initial.kind) {
    patch.kind = form.kind === NATURAL_KIND ? null : form.kind;
    const fits = categoryOptions(form.kind, row.natural_kind, categories).includes(form.category);
    patch.category = fits ? form.category : null;
  } else if (form.category !== initial.category) {
    patch.category = form.category === "" ? null : form.category;
  }
  if (form.monthOffset !== initial.monthOffset) {
    patch.month_offset = form.monthOffset === NO_OFFSET ? null : form.monthOffset;
  }
  if (action === REVIEW_ACTION.MARK_REVIEWED) patch.reviewed = true;
  if (action === REVIEW_ACTION.MARK_UNREVIEWED) patch.reviewed = false;
  return patch;
}
