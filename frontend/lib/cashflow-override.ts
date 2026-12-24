import type { CashflowTransaction, MoveType, NaturalKind, OverrideCategories, OverrideKind } from "./cashflow-types";
import { ACCOUNT_TYPE, MOVE_TYPE, OVERRIDE_KIND } from "./cashflow-types";
import type { OverridePatch } from "./cashflow-client";

// The form's "no override" choice. The row keeps its bucket until the owner picks a kind.
export const NATURAL_KIND = "natural" as const;
export type KindChoice = OverrideKind | typeof NATURAL_KIND;

// The form's untyped move. On a card purchase it is a real choice ("Other moves (manual)"); on
// other rows it means no type is chosen yet, and Save waits for one.
export const UNTYPED_MOVE = "" as const;
export type MoveTypeChoice = MoveType | typeof UNTYPED_MOVE;
export const UNTYPED_MOVE_LABEL = "Other moves (manual)";
export const MOVE_TYPE_LABEL: Record<MoveType, string> = {
  [MOVE_TYPE.CARD_PAYMENT]: "Card payment",
  [MOVE_TYPE.OWN_TRANSFER]: "Own transfer",
  [MOVE_TYPE.INVESTMENT]: "Investment",
};
export const KIND_LABEL: Record<KindChoice, string> = {
  [NATURAL_KIND]: "Natural (from the bucket)",
  [OVERRIDE_KIND.SPENDING]: "Spending",
  [OVERRIDE_KIND.INCOME]: "Income",
  [OVERRIDE_KIND.MOVE]: "Move",
  [OVERRIDE_KIND.INVESTMENT_INCOME]: "Investment income",
};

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
  moveType: MoveTypeChoice;
};

export type MoveTypeOption = {
  value: MoveTypeChoice;
  label: string;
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
    moveType: row.override?.move_type ?? UNTYPED_MOVE,
  };
}

// The move types the form offers for a row, from the server's list. A card purchase offers only
// the untyped move. An older backend omits move_types, so a missing list counts as empty.
export function moveTypeOptions(row: CashflowTransaction): MoveTypeOption[] {
  if (row.card_purchase) return [{ value: UNTYPED_MOVE, label: UNTYPED_MOVE_LABEL }];
  return (row.move_types ?? []).map((value) => ({ value, label: MOVE_TYPE_LABEL[value] }));
}

// A Move needs a type on every row except a card purchase.
export function moveTypeRequired(row: CashflowTransaction, kind: KindChoice): boolean {
  return kind === OVERRIDE_KIND.MOVE && !row.card_purchase;
}

// True when the chosen type puts the row on no Moves line: a card credit typed Card payment, or
// money in typed Own transfer.
export function countedOnOtherSide(row: CashflowTransaction, moveType: MoveTypeChoice): boolean {
  if (moveType === MOVE_TYPE.CARD_PAYMENT) return row.account_type === ACCOUNT_TYPE.CREDIT;
  if (moveType === MOVE_TYPE.OWN_TRANSFER) return row.cents !== null && row.cents > 0;
  return false;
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

// The server refuses to mark a dollar row reviewed while it has no rate, because it has no amount
// in reais yet. A dollar row is one the server sent a dollar amount for. Unmarking is always allowed.
export function markReviewedRefused(row: CashflowTransaction): boolean {
  const hasDollars = row.dollar_cents !== undefined && row.dollar_cents !== null;
  const hasRate = typeof row.rate === "string" && row.rate !== "";
  return hasDollars && !hasRate;
}

// Mark Reviewed is offered on an unreviewed row, and on a reviewed row whose stored category is
// a known override category that its effective kind does not take: Mark Reviewed drops that
// category, so the row can leave the queue. Otherwise a reviewed row gets Mark Unreviewed.
// Null when the only action would be Mark Reviewed and the server refuses it.
export function reviewActionFor(row: CashflowTransaction, categories: OverrideCategories): ReviewAction | null {
  if (row.override?.reviewed === true && !storedCategoryUnfit(row, categories)) return REVIEW_ACTION.MARK_UNREVIEWED;
  return markReviewedRefused(row) ? null : REVIEW_ACTION.MARK_REVIEWED;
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

// The default choice is offered on a Natural row only when a category is stored: choosing it sends
// category null and clears the owner's category, so the row returns to its rule or seed mapping.
export function defaultCategoryOffered(row: CashflowTransaction, form: OverrideForm): boolean {
  return form.kind === NATURAL_KIND && (row.override?.category ?? "") !== "";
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
  if (kind === initial.kind) return { ...form, kind, category: initial.category, moveType: initial.moveType };
  if (kind === NATURAL_KIND) return { ...form, kind, category: "", moveType: UNTYPED_MOVE };
  const moveType = kind === OVERRIDE_KIND.MOVE ? form.moveType : UNTYPED_MOVE;
  const fits = categoryOptions(kind, row.natural_kind, categories).includes(form.category);
  return { ...form, kind, category: fits ? form.category : "", moveType };
}

// A move that needs a type, sent without one, is refused by the server; a patch that touches
// neither kind nor type is not held to it, so an untyped move still takes a review or a month.
function moveTypeMissing(row: CashflowTransaction, form: OverrideForm, patch: OverridePatch): boolean {
  if (!moveTypeRequired(row, form.kind) || form.moveType !== UNTYPED_MOVE) return false;
  return patch.kind !== undefined || patch.move_type !== undefined;
}

// Save is blocked only when the patch would set a kind or category that Save cannot send
// validly. A month-only change, a review action or Natural never needs a category.
// A category sent under Natural is judged against the natural kind, which is the kind without
// rules: a category that does not fit it needs the kind chosen first.
export function canSaveOverride(row: CashflowTransaction, form: OverrideForm, categories: OverrideCategories): boolean {
  const patch = buildOverridePatch(row, form, REVIEW_ACTION.SAVE, categories);
  if (moveTypeMissing(row, form, patch)) return false;
  if (noAmountRefusesKind(row, patch)) return false;
  if (patch.kind === undefined && patch.category === undefined) return true;
  if (!categoryRequired(form.kind)) return typeof patch.category !== "string" || categoryOptions(form.kind, row.natural_kind, categories).includes(patch.category);
  return categoryOptions(form.kind, row.natural_kind, categories).includes(form.category);
}

// The server refuses a kind or move type on a row with no amount in reais; the form says why.
export const NO_AMOUNT_KIND_HINT = "This row has no amount in reais, so it can't take a kind. Mark it reviewed instead.";
// Mark Reviewed is hidden on a dollar row with no rate, so the hint says when the row can take a kind.
const NO_RATE_KIND_HINT = "This row has no amount in reais, so it can't take a kind. It stays until a rate exists.";

export function noAmountKindHint(row: CashflowTransaction): string {
  return markReviewedRefused(row) ? NO_RATE_KIND_HINT : NO_AMOUNT_KIND_HINT;
}

function noAmountRefusesKind(row: CashflowTransaction, patch: OverridePatch): boolean {
  if (row.cents !== null) return false;
  return Boolean(patch.kind) || Boolean(patch.move_type);
}

// Hint text under the form when Save is blocked, or null when it is not.
export function categoryHint(row: CashflowTransaction, form: OverrideForm, categories: OverrideCategories): string | null {
  if (canSaveOverride(row, form, categories)) return null;
  if (noAmountRefusesKind(row, buildOverridePatch(row, form, REVIEW_ACTION.SAVE, categories))) return noAmountKindHint(row);
  if (moveTypeMissing(row, form, buildOverridePatch(row, form, REVIEW_ACTION.SAVE, categories))) return "Choose a type for this move to save.";
  if (form.kind === NATURAL_KIND) return "Choose the kind for this category to save.";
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
  // A move's type is sent whenever it is set or changed; leaving Move clears it on the server.
  if (form.kind === OVERRIDE_KIND.MOVE && (form.kind !== initial.kind || form.moveType !== initial.moveType)) {
    patch.move_type = form.moveType === UNTYPED_MOVE ? null : form.moveType;
  }
  if (form.monthOffset !== initial.monthOffset) {
    patch.month_offset = form.monthOffset === NO_OFFSET ? null : form.monthOffset;
  }
  if (action === REVIEW_ACTION.MARK_REVIEWED) patch.reviewed = true;
  if (action === REVIEW_ACTION.MARK_UNREVIEWED) patch.reviewed = false;
  return patch;
}
