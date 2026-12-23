import { describe, expect, it } from "vitest";
import type { CashflowTransaction, OverrideCategories } from "./cashflow-types";
import { ACCOUNT_TYPE, MOVE_TYPE, OVERRIDE_KIND } from "./cashflow-types";
import {
  NATURAL_KIND,
  REVIEW_ACTION,
  UNTYPED_MOVE,
  UNTYPED_MOVE_LABEL,
  buildOverridePatch,
  canSaveOverride,
  categoryHint,
  countedOnOtherSide,
  formFromRow,
  formWithKind,
  moveTypeOptions,
  type OverrideForm,
} from "./cashflow-override";

// Fake data only. The move types per row shape are the server's list; these rows carry it as the API does.
const CATEGORIES: OverrideCategories = {
  spending: ["fake-spend-a", "fake-spend-b"],
  income: ["fake-income-a"],
};

const BANK_TYPES = [MOVE_TYPE.CARD_PAYMENT, MOVE_TYPE.OWN_TRANSFER, MOVE_TYPE.INVESTMENT];
const CARD_CREDIT_TYPES = [MOVE_TYPE.CARD_PAYMENT];

function row(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "fake-tx-move",
    account_id: "fake-acc",
    account: "fake account",
    account_type: ACCOUNT_TYPE.BANK,
    date: "2026-03-14",
    description: "fake description",
    cents: -1000,
    bucket: "spending",
    natural_kind: OVERRIDE_KIND.SPENDING,
    sub: "",
    category: "fake-spend-a",
    review_reason: "",
    effective_month: "2026-03",
    effective_date: "2026-03-14",
    status: "POSTED",
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: BANK_TYPES,
    card_purchase: false,
    ...overrides,
  };
}

const purchase = (overrides: Partial<CashflowTransaction> = {}) =>
  row({ account_type: ACCOUNT_TYPE.CREDIT, cents: -4500, move_types: [], card_purchase: true, ...overrides });

const cardCredit = (overrides: Partial<CashflowTransaction> = {}) =>
  row({ account_type: ACCOUNT_TYPE.CREDIT, cents: 3000, move_types: CARD_CREDIT_TYPES, card_purchase: false, ...overrides });

const movedRow = (move_type: "investment" | "own_transfer" | "card_payment" | null, overrides: Partial<CashflowTransaction> = {}) =>
  row({
    natural_kind: OVERRIDE_KIND.MOVE,
    bucket: "move",
    override: { category: "", month_offset: null, kind: OVERRIDE_KIND.MOVE, reviewed: null, move_type },
    ...overrides,
  });

function formFor(r: CashflowTransaction, changes: Partial<OverrideForm> = {}): OverrideForm {
  return { ...formFromRow(r), ...changes };
}

describe("moveTypeOptions", () => {
  it.each([
    ["bank row", row(), [MOVE_TYPE.CARD_PAYMENT, MOVE_TYPE.OWN_TRANSFER, MOVE_TYPE.INVESTMENT]],
    ["card credit", cardCredit(), [MOVE_TYPE.CARD_PAYMENT]],
  ])("offers the server's types on a %s", (_, r, want) => {
    expect(moveTypeOptions(r).map((o) => o.value)).toEqual(want);
  });

  it("offers only the untyped move on a card purchase, labelled as manual", () => {
    expect(moveTypeOptions(purchase())).toEqual([{ value: UNTYPED_MOVE, label: UNTYPED_MOVE_LABEL }]);
    expect(UNTYPED_MOVE_LABEL).toBe("Other moves (manual)");
  });
});

describe("formFromRow move type", () => {
  it("takes the stored type", () => {
    expect(formFromRow(movedRow(MOVE_TYPE.INVESTMENT)).moveType).toBe(MOVE_TYPE.INVESTMENT);
  });

  it("is untyped when no type is stored", () => {
    expect(formFromRow(movedRow(null)).moveType).toBe(UNTYPED_MOVE);
    expect(formFromRow(row()).moveType).toBe(UNTYPED_MOVE);
  });
});

describe("formWithKind move type", () => {
  it("starts a new move untyped, so a type must be chosen", () => {
    const r = row();
    const next = formWithKind(r, formFor(r), OVERRIDE_KIND.MOVE, CATEGORIES);
    expect(next.kind).toBe(OVERRIDE_KIND.MOVE);
    expect(next.moveType).toBe(UNTYPED_MOVE);
  });

  it("returns a stored type when the owner goes back to the stored move", () => {
    const r = movedRow(MOVE_TYPE.OWN_TRANSFER);
    const away = formWithKind(r, formFor(r), OVERRIDE_KIND.SPENDING, CATEGORIES);
    expect(away.moveType).toBe(UNTYPED_MOVE);
    const back = formWithKind(r, away, OVERRIDE_KIND.MOVE, CATEGORIES);
    expect(back.moveType).toBe(MOVE_TYPE.OWN_TRANSFER);
  });

  it("clears the type when the kind leaves move", () => {
    const r = movedRow(MOVE_TYPE.INVESTMENT);
    expect(formWithKind(r, formFor(r), OVERRIDE_KIND.INCOME, CATEGORIES).moveType).toBe(UNTYPED_MOVE);
  });
});

describe("buildOverridePatch move type body", () => {
  it.each([
    [
      "natural bank row to a typed move",
      row(),
      { kind: OVERRIDE_KIND.MOVE, moveType: MOVE_TYPE.INVESTMENT },
      { kind: "move", category: null, move_type: "investment" },
    ],
    [
      "card purchase to an untyped move sends an explicit null",
      purchase(),
      { kind: OVERRIDE_KIND.MOVE, moveType: UNTYPED_MOVE },
      { kind: "move", category: null, move_type: null },
    ],
    [
      "changing the type of a stored move sends only the type",
      movedRow(MOVE_TYPE.INVESTMENT),
      { moveType: MOVE_TYPE.OWN_TRANSFER },
      { move_type: "own_transfer" },
    ],
    [
      "a month change on an untyped move leaves the type out",
      movedRow(null),
      { monthOffset: 1 },
      { month_offset: 1 },
    ],
    [
      "leaving move sends no type",
      movedRow(MOVE_TYPE.INVESTMENT),
      { kind: OVERRIDE_KIND.SPENDING, category: "fake-spend-a" },
      { kind: "spending", category: "fake-spend-a" },
    ],
  ])("%s", (_, r, changes, body) => {
    const form = formFor(r, changes as Partial<OverrideForm>);
    expect(buildOverridePatch(r, form, REVIEW_ACTION.SAVE, CATEGORIES)).toEqual(body);
  });

  it("a review action on an untyped move sends only the review", () => {
    const r = movedRow(null);
    expect(buildOverridePatch(r, formFor(r), REVIEW_ACTION.MARK_REVIEWED, CATEGORIES)).toEqual({ reviewed: true });
  });
});

describe("canSaveOverride move type", () => {
  it.each([
    ["new bank move without a type is blocked", row(), { kind: OVERRIDE_KIND.MOVE, moveType: UNTYPED_MOVE }, false],
    ["new bank move with a type is allowed", row(), { kind: OVERRIDE_KIND.MOVE, moveType: MOVE_TYPE.OWN_TRANSFER }, true],
    ["card purchase move untyped is allowed", purchase(), { kind: OVERRIDE_KIND.MOVE, moveType: UNTYPED_MOVE }, true],
    ["legacy untyped move, month only, is allowed", movedRow(null), { monthOffset: -1 }, true],
    ["legacy untyped move cannot be cleared to untyped on a bank row", movedRow(MOVE_TYPE.INVESTMENT), { moveType: UNTYPED_MOVE }, false],
  ])("%s", (_, r, changes, want) => {
    expect(canSaveOverride(r, formFor(r, changes as Partial<OverrideForm>), CATEGORIES)).toBe(want);
  });

  it("names the type when Save waits for one", () => {
    const r = row();
    expect(categoryHint(r, formFor(r, { kind: OVERRIDE_KIND.MOVE, moveType: UNTYPED_MOVE }), CATEGORIES)).toBe(
      "Choose a type for this move to save.",
    );
  });
});

describe("countedOnOtherSide", () => {
  it.each([
    ["card credit typed Card payment", cardCredit(), MOVE_TYPE.CARD_PAYMENT, true],
    ["bank money in typed Own transfer", row({ cents: 800 }), MOVE_TYPE.OWN_TRANSFER, true],
    ["bank money out typed Own transfer", row({ cents: -800 }), MOVE_TYPE.OWN_TRANSFER, false],
    ["bank money in typed Card payment", row({ cents: 800 }), MOVE_TYPE.CARD_PAYMENT, false],
    ["bank money in typed Investment", row({ cents: 800 }), MOVE_TYPE.INVESTMENT, false],
    ["untyped", row({ cents: 800 }), UNTYPED_MOVE, false],
  ])("%s", (_, r, move, want) => {
    expect(countedOnOtherSide(r, move)).toBe(want);
  });
});

describe("move type request body shapes are the ones the server accepts", () => {
  it("never sends a type with a kind other than move", () => {
    const r = row();
    const form: OverrideForm = { ...formFor(r), kind: OVERRIDE_KIND.SPENDING, category: "fake-spend-b", moveType: MOVE_TYPE.INVESTMENT };
    expect(buildOverridePatch(r, form, REVIEW_ACTION.SAVE, CATEGORIES)).not.toHaveProperty("move_type");
  });

  it("keeps the natural choice free of a type", () => {
    const r = movedRow(MOVE_TYPE.INVESTMENT);
    const form = formWithKind(r, formFor(r), NATURAL_KIND, CATEGORIES);
    expect(buildOverridePatch(r, form, REVIEW_ACTION.SAVE, CATEGORIES)).toEqual({ kind: null, category: null });
  });
});
