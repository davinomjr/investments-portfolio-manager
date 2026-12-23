import { describe, expect, it } from "vitest";
import {
  CARD_PURCHASE_REASON,
  NOT_MATCH_TEXT,
  NOT_OFFERED_REASON,
  NO_RESULT_REASON,
  applySubmitPlan,
  committedNotice,
  similarBoxReason,
  similarAccount,
  similarCanSave,
  similarChoice,
  similarDirection,
  similarDraft,
  similarPreviewRefusal,
  similarProbeBody,
  similarReason,
  OVERRIDE_NOTE_TEXT,
  overrideNoteText,
} from "./cashflow-apply-similar";
import { NATURAL_KIND, UNTYPED_MOVE, type OverrideForm } from "./cashflow-override";
import { newCategoryDraft } from "./cashflow-new-category";
import { RULE_ACCOUNT, RULE_DIRECTION, RULE_RESULT, ruleBody, type RuleDraft } from "./cashflow-rule-form";
import { initialCreateForm, previewKeyFor, reduceRuleForm, type RuleFormState } from "./cashflow-rule-state";
import type { CashflowRulePreview, CashflowTransaction, CashflowTransactionOverride, OverrideCategories } from "./cashflow-types";
import { BUCKET, MOVE_TYPE, OVERRIDE_KIND } from "./cashflow-types";

const CATS: OverrideCategories = { spending: ["fake-spend-a", "fake-spend-b"], income: ["fake-income-a", "fake-income-b"] };
const INCOME_SOURCE_REASON = "Rules never change income sources or provider transfers.";
const OWN_ACCOUNT_REASON = "Rules never change own-account transfers.";
const SHORT_REASON = "The description is too short to match.";
const NO_FORM_CATEGORY: OverrideCategories = { spending: [], income: [] };
const TEXT = { match: "FAKE SHOP", matchEdited: true };

function row(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "fake-tx-1",
    account_id: "fake-acc",
    account: "fake account",
    account_type: "BANK",
    date: "2026-03-14",
    description: "FAKE SHOP 0042",
    cents: -1000,
    bucket: BUCKET.SPENDING,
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
    move_types: [],
    card_purchase: false,
    ...overrides,
  };
}

function formOf(changes: Partial<OverrideForm> = {}): OverrideForm {
  return { kind: OVERRIDE_KIND.SPENDING, category: "fake-spend-a", monthOffset: 0, moveType: UNTYPED_MOVE, ...changes };
}

function preview(changes: Partial<CashflowRulePreview> = {}): CashflowRulePreview {
  return {
    account_type: "BANK",
    matches: 2,
    total: 9,
    changed: 1,
    changed_months: 1,
    keep_manual_edit: 0,
    months: [],
    rows: { page: 1, page_size: 100, total: 0, items: [] },
    transaction_decided: true,
    transaction_reason: null,
    ...changes,
  };
}

// A create state whose preview was run for its current draft.
function readyState(draft: RuleDraft, changes: Partial<CashflowRulePreview> = {}): RuleFormState {
  const initial = initialCreateForm(draft);
  const key = previewKeyFor(initial, CATS);
  return reduceRuleForm(initial, { type: "previewReady", key, preview: preview(changes) }, CATS);
}

describe("similarAccount and similarDirection", () => {
  it.each([
    { name: "bank row", account: "BANK", cents: -1000, account_type: RULE_ACCOUNT.BANK, direction: RULE_DIRECTION.DEBIT },
    { name: "card row, money out", account: "CREDIT", cents: -1000, account_type: RULE_ACCOUNT.CREDIT, direction: RULE_DIRECTION.DEBIT },
    { name: "card credit, money in", account: "CREDIT", cents: 1000, account_type: RULE_ACCOUNT.CREDIT, direction: RULE_DIRECTION.CREDIT },
    { name: "bank money in", account: "BANK", cents: 250, account_type: RULE_ACCOUNT.BANK, direction: RULE_DIRECTION.CREDIT },
  ])("$name takes its account and direction from the row", ({ account, cents, account_type, direction }) => {
    const r = row({ account_type: account as CashflowTransaction["account_type"], cents });
    expect(similarAccount(r)).toBe(account_type);
    expect(similarDirection(r)).toBe(direction);
  });
});

describe("similarChoice", () => {
  const newName = { ...newCategoryDraft(), name: "Fake New" };
  it.each([
    { name: "spending with a listed category", form: formOf(), newCategory: null, result: RULE_RESULT.SPENDING, category: "fake-spend-a" },
    { name: "spending with an unlisted category", form: formOf({ category: "" }), newCategory: null, result: "", category: "" },
    { name: "spending with a new category", form: formOf({ category: "" }), newCategory: newName, result: RULE_RESULT.SPENDING, category: "" },
    { name: "income with a listed category", form: formOf({ kind: OVERRIDE_KIND.INCOME, category: "fake-income-a" }), newCategory: null, result: RULE_RESULT.INCOME, category: "fake-income-a" },
    { name: "income with an unlisted category", form: formOf({ kind: OVERRIDE_KIND.INCOME, category: "" }), newCategory: null, result: "", category: "" },
    { name: "move card payment", form: formOf({ kind: OVERRIDE_KIND.MOVE, moveType: MOVE_TYPE.CARD_PAYMENT }), newCategory: null, result: RULE_RESULT.CARD_PAYMENT, category: "" },
    { name: "move own transfer", form: formOf({ kind: OVERRIDE_KIND.MOVE, moveType: MOVE_TYPE.OWN_TRANSFER }), newCategory: null, result: RULE_RESULT.OWN_TRANSFER, category: "" },
    { name: "move investment", form: formOf({ kind: OVERRIDE_KIND.MOVE, moveType: MOVE_TYPE.INVESTMENT }), newCategory: null, result: RULE_RESULT.INVESTMENT, category: "" },
    { name: "untyped move", form: formOf({ kind: OVERRIDE_KIND.MOVE, moveType: UNTYPED_MOVE }), newCategory: null, result: "", category: "" },
    { name: "investment income", form: formOf({ kind: OVERRIDE_KIND.INVESTMENT_INCOME }), newCategory: null, result: RULE_RESULT.INVESTMENT_INCOME, category: "" },
  ])("$name", ({ form, newCategory, result, category }) => {
    const choice = similarChoice(row(), form, CATS, newCategory);
    expect(choice.result).toBe(result);
    expect(choice.category).toBe(category);
    expect(choice.newCategory).toBe(newCategory !== null && result === RULE_RESULT.SPENDING && category === "" ? newCategory : null);
  });
});

describe("similarChoice under Natural", () => {
  const newName = { ...newCategoryDraft(), name: "Fake New" };
  const natural = (changes: Partial<OverrideForm> = {}) => formOf({ kind: NATURAL_KIND, ...changes });
  const storedOverride = (category: string): CashflowTransactionOverride => ({ category, month_offset: null, kind: null, reviewed: null });
  it.each([
    { name: "picked category that differs from the opening one", r: row(), form: natural({ category: "fake-spend-b" }), newCategory: null, result: RULE_RESULT.SPENDING, category: "fake-spend-b" },
    { name: "new spending name on a spending row", r: row(), form: natural({ category: "" }), newCategory: newName, result: RULE_RESULT.SPENDING, category: "" },
    { name: "stored category-only edit, form shows it", r: row({ category: "fake-spend-b", override: storedOverride("fake-spend-b") }), form: natural({ category: "fake-spend-b" }), newCategory: null, result: RULE_RESULT.SPENDING, category: "fake-spend-b" },
    { name: "picked income category on an income row", r: row({ natural_kind: OVERRIDE_KIND.INCOME, bucket: BUCKET.INCOME, category: "fake-income-a" }), form: natural({ category: "fake-income-b" }), newCategory: null, result: RULE_RESULT.INCOME, category: "fake-income-b" },
    { name: "new name on an income row gives none", r: row({ natural_kind: OVERRIDE_KIND.INCOME, bucket: BUCKET.INCOME, category: "fake-income-a" }), form: natural({ category: "" }), newCategory: newName, result: "", category: "" },
    { name: "untouched form gives none", r: row(), form: natural(), newCategory: null, result: "", category: "" },
    { name: "month-only change gives none", r: row(), form: natural({ monthOffset: 1 }), newCategory: null, result: "", category: "" },
    { name: "untouched, vanished stored category gives none", r: row({ override: storedOverride("fake-gone") }), form: natural(), newCategory: null, result: "", category: "" },
    { name: "month-only, vanished stored category gives none", r: row({ override: storedOverride("fake-gone") }), form: natural({ monthOffset: 1 }), newCategory: null, result: "", category: "" },
    { name: "untouched, unfit stored category gives none", r: row({ category: "fake-income-a", override: storedOverride("fake-income-a") }), form: natural({ category: "fake-income-a" }), newCategory: null, result: "", category: "" },
    { name: "month-only, unfit stored category gives none", r: row({ category: "fake-income-a", override: storedOverride("fake-income-a") }), form: natural({ category: "fake-income-a", monthOffset: -1 }), newCategory: null, result: "", category: "" },
    { name: "picked category not in the list gives none", r: row(), form: natural({ category: "fake-unknown" }), newCategory: null, result: "", category: "" },
    { name: "picked category on a move row gives none", r: row({ natural_kind: OVERRIDE_KIND.MOVE, bucket: BUCKET.MOVE }), form: natural({ category: "fake-spend-b" }), newCategory: null, result: "", category: "" },
  ])("$name", ({ r, form, newCategory, result, category }) => {
    const choice = similarChoice(r, form, CATS, newCategory);
    expect(choice.result).toBe(result);
    expect(choice.category).toBe(category);
    expect(choice.newCategory !== null).toBe(newCategory !== null && result === RULE_RESULT.SPENDING);
  });
});

describe("similarBoxReason", () => {
  const draft = similarDraft(row(), formOf(), CATS, null, TEXT);
  const refused = preview({ transaction_decided: false, transaction_reason: null });
  const typedIncome = preview({ transaction_decided: false, transaction_reason: INCOME_SOURCE_REASON });
  it.each([
    { name: "checked, the text does not match", checked: true, probeReason: null, p: refused, reason: NOT_MATCH_TEXT },
    { name: "unchecked, the text does not match: not locked", checked: false, probeReason: null, p: refused, reason: null },
    { name: "checked, the typed text is refused with a reason", checked: true, probeReason: null, p: typedIncome, reason: INCOME_SOURCE_REASON },
    { name: "unchecked, the typed text was refused with a reason: not locked", checked: false, probeReason: null, p: typedIncome, reason: null },
    { name: "unchecked, the row's own reason still shows", checked: false, probeReason: SHORT_REASON, p: null, reason: SHORT_REASON },
    { name: "checked, the row's own reason shows", checked: true, probeReason: SHORT_REASON, p: null, reason: SHORT_REASON },
    { name: "checked, the text takes the rule", checked: true, probeReason: null, p: preview(), reason: null },
    { name: "no preview yet", checked: true, probeReason: null, p: null, reason: null },
  ])("$name", ({ checked, probeReason, p, reason }) => {
    expect(similarBoxReason({ checked, row: row(), draft, probeReason, preview: p })).toBe(reason);
  });
});

describe("similarPreviewRefusal and committedNotice", () => {
  it.each([
    { name: "refused without a reason", p: preview({ transaction_decided: false, transaction_reason: null }), text: NOT_MATCH_TEXT },
    { name: "refused with a reason", p: preview({ transaction_decided: false, transaction_reason: SHORT_REASON }), text: null },
    { name: "decided", p: preview({ transaction_decided: true, transaction_reason: null }), text: null },
    { name: "not asked about a row", p: preview({ transaction_decided: null }), text: null },
    { name: "no preview yet", p: null, text: null },
  ])("$name", ({ p, text }) => {
    expect(similarPreviewRefusal(p)).toBe(text);
  });

  it("names the committed row's date and only committed rows", () => {
    expect(committedNotice(row({ bucket: BUCKET.COMMITTED, date: "2027-02-10" }))).toBe("This transaction is committed. The rule applies to it from 2027-02-10.");
    expect(committedNotice(row())).toBeNull();
  });
});

describe("applySubmitPlan", () => {
  const draft = similarDraft(row(), formOf(), CATS, null, TEXT);
  const body = ruleBody(draft, CATS);
  const state = readyState(draft);
  const key = previewKeyFor(state, CATS);
  const base = { overrideCanSave: true, ruleCanSave: true, body, previewedKey: key, key };

  it("checked sends exactly the previewed rule and no override write", () => {
    const plan = applySubmitPlan({ ...base, checked: true });
    expect(plan).toEqual({ kind: "rule", body });
    expect(plan.kind).not.toBe("override");
  });

  it.each([
    { name: "the preview is for an earlier draft", changes: { previewedKey: "stale" } },
    { name: "the rule cannot be saved", changes: { ruleCanSave: false } },
    { name: "there is no body", changes: { body: null } },
  ])("checked sends nothing when $name", ({ changes }) => {
    expect(applySubmitPlan({ ...base, checked: true, ...changes })).toEqual({ kind: "none" });
  });

  it.each([
    { name: "the override can be saved", overrideCanSave: true, kind: "override" },
    { name: "the override cannot be saved", overrideCanSave: false, kind: "none" },
  ])("unchecked, $name, never makes a rule", ({ overrideCanSave, kind }) => {
    expect(applySubmitPlan({ ...base, checked: false, overrideCanSave })).toEqual({ kind });
  });
});

describe("similarDraft and the request body", () => {
  it.each([
    {
      name: "bank money out to a listed category",
      row: row(),
      form: formOf(),
      newCategory: null,
      body: {
        match: "FAKE SHOP",
        account_type: "BANK",
        direction: "debit",
        result: { category: "fake-spend-a" },
        transaction_id: "fake-tx-1",
        month_offset: 0,
      },
    },
    {
      name: "card money out to a new category, a month back",
      row: row({ account_type: "CREDIT" }),
      form: formOf({ category: "", monthOffset: -1 }),
      newCategory: { ...newCategoryDraft(), name: " Fake New " },
      body: {
        match: "FAKE SHOP",
        account_type: "CREDIT",
        direction: "debit",
        result: {},
        new_category: "Fake New",
        transaction_id: "fake-tx-1",
        month_offset: -1,
      },
    },
    {
      name: "card money in typed card payment, a month forward",
      row: row({ account_type: "CREDIT", cents: 1000 }),
      form: formOf({ kind: OVERRIDE_KIND.MOVE, moveType: MOVE_TYPE.CARD_PAYMENT, monthOffset: 1 }),
      newCategory: null,
      body: {
        match: "FAKE SHOP",
        account_type: "CREDIT",
        direction: "credit",
        result: { class: "card_payment", move_type: "card_payment" },
        transaction_id: "fake-tx-1",
        month_offset: 1,
      },
    },
    {
      name: "bank money in to an income category keeps the month",
      row: row({ cents: 500 }),
      form: formOf({ kind: OVERRIDE_KIND.INCOME, category: "fake-income-a" }),
      newCategory: null,
      body: {
        match: "FAKE SHOP",
        account_type: "BANK",
        direction: "credit",
        result: { category: "fake-income-a" },
        transaction_id: "fake-tx-1",
        month_offset: 0,
      },
    },
  ])("$name", ({ row: r, form, newCategory, body }) => {
    const draft = similarDraft(r, form, CATS, newCategory, TEXT);
    expect(ruleBody(draft, CATS)).toEqual(body);
  });

  it("sends the stored text unchanged until it is edited", () => {
    const draft = similarDraft(row(), formOf(), CATS, null, { match: " FAKE SHOP ", matchEdited: false });
    expect(ruleBody(draft, CATS)?.match).toBe(" FAKE SHOP ");
  });

  it("names the row on the probe with its account and direction", () => {
    expect(similarProbeBody(row({ account_type: "CREDIT", cents: 300 }))).toEqual({
      account_type: "CREDIT",
      direction: "credit",
      transaction_id: "fake-tx-1",
    });
  });
});

describe("similarReason", () => {
  const spending = similarDraft(row(), formOf(), CATS, null, TEXT);
  const income = similarDraft(row(), formOf({ kind: OVERRIDE_KIND.INCOME, category: "fake-income-a" }), CATS, null, TEXT);
  const noResult = similarDraft(row(), formOf({ kind: NATURAL_KIND }), CATS, null, TEXT);
  const cardIncome = similarDraft(
    row({ account_type: "CREDIT", card_purchase: true }),
    formOf({ kind: OVERRIDE_KIND.INCOME, category: "fake-income-a" }),
    CATS,
    null,
    TEXT,
  );

  it.each([
    { name: "income source from the server", r: row(), draft: spending, server: INCOME_SOURCE_REASON, reason: INCOME_SOURCE_REASON },
    { name: "own account from the server", r: row(), draft: spending, server: OWN_ACCOUNT_REASON, reason: OWN_ACCOUNT_REASON },
    { name: "short description from the server", r: row(), draft: spending, server: SHORT_REASON, reason: SHORT_REASON },
    { name: "server's no-result answer is ignored when a result is chosen", r: row(), draft: spending, server: NO_RESULT_REASON, reason: null },
    { name: "card purchase given a non-spending result", r: row({ account_type: "CREDIT", card_purchase: true }), draft: cardIncome, server: null, reason: CARD_PURCHASE_REASON },
    { name: "card purchase given spending", r: row({ account_type: "CREDIT", card_purchase: true }), draft: similarDraft(row({ account_type: "CREDIT", card_purchase: true }), formOf(), CATS, null, TEXT), server: null, reason: null },
    { name: "no result chosen", r: row(), draft: noResult, server: null, reason: NO_RESULT_REASON },
    { name: "result the direction does not offer", r: row(), draft: income, server: null, reason: NOT_OFFERED_REASON },
    {
      name: "a row and result that can take a rule",
      r: row({ cents: 500 }),
      draft: similarDraft(row({ cents: 500 }), formOf({ kind: OVERRIDE_KIND.INCOME, category: "fake-income-a" }), CATS, null, TEXT),
      server: null,
      reason: null,
    },
  ])("$name", ({ r, draft, server, reason }) => {
    expect(similarReason(r, draft, server)).toBe(reason);
  });
});

describe("similarCanSave", () => {
  const draft = similarDraft(row(), formOf(), CATS, null, TEXT);

  it("allows a ready draft whose preview says the row takes the rule", () => {
    expect(similarCanSave(readyState(draft), CATS, null)).toBe(true);
  });

  it.each([
    { name: "the row cannot take the rule", changes: { transaction_decided: false, transaction_reason: SHORT_REASON } },
    { name: "the server did not decide the row", changes: { transaction_decided: null } },
    { name: "the server did not say", changes: { transaction_decided: undefined } },
  ])("refuses when $name", ({ changes }) => {
    expect(similarCanSave(readyState(draft, changes), CATS, null)).toBe(false);
  });

  it("refuses while the form shows a reason", () => {
    expect(similarCanSave(readyState(draft), CATS, NO_RESULT_REASON)).toBe(false);
  });

  it("refuses without a preview", () => {
    expect(similarCanSave(initialCreateForm(draft), CATS, null)).toBe(false);
  });

  it("refuses while a save is in flight", () => {
    expect(similarCanSave({ ...readyState(draft), saving: true }, CATS, null)).toBe(false);
  });

  it("drops a preview answered for an earlier draft", () => {
    const before = initialCreateForm(draft);
    const key = previewKeyFor(before, CATS);
    const edited = similarDraft(row(), formOf(), CATS, null, { match: "FAKE SHOPX", matchEdited: true });
    const moved = reduceRuleForm({ ...before, draft: edited }, { type: "previewReady", key, preview: preview() }, CATS);
    expect(moved.preview).toBeNull();
    expect(similarCanSave(moved, CATS, null)).toBe(false);
  });

  it("refuses once the draft moves on from the previewed one", () => {
    const ready = readyState(draft);
    const moved = { ...ready, draft: similarDraft(row(), formOf({ monthOffset: 1 }), CATS, null, TEXT) };
    expect(similarCanSave(moved, CATS, null)).toBe(false);
  });

  it("refuses when the choice has no category the form can name", () => {
    const none = similarDraft(row(), formOf({ category: "" }), NO_FORM_CATEGORY, null, TEXT);
    expect(similarCanSave(readyState(none), NO_FORM_CATEGORY, null)).toBe(false);
  });
});

describe("overrideNoteText", () => {
  it.each([
    [false, OVERRIDE_NOTE_TEXT],
    [true, null],
  ])("applyChecked %s shows %j", (applyChecked, expected) => {
    expect(overrideNoteText(applyChecked)).toBe(expected);
  });

  it("keeps the single-row wording when the box is off", () => {
    expect(OVERRIDE_NOTE_TEXT).toBe("An override changes only what is set and survives re-syncs.");
  });
});
