import { describe, expect, it } from "vitest";
import type { OverridePatch } from "./cashflow-client";
import { CashflowFetchError } from "./cashflow-messages";
import {
  NATURAL_KIND,
  REVIEW_ACTION,
  formFromRow,
  type OverrideForm,
  type ReviewAction,
} from "./cashflow-override";
import {
  buildNewCategoryPatch,
  editNewCategoryName,
  existingSpendingCategory,
  foldCategoryName,
  isCategoryTaken,
  markNewCategoryTaken,
  newCategoryDraft,
  newCategoryHint,
  newCategoryNameValid,
  newCategoryOffered,
  newCategoryReady,
} from "./cashflow-new-category";
import type { CashflowTransaction, OverrideCategories } from "./cashflow-types";
import { OVERRIDE_KIND } from "./cashflow-types";

const CATEGORIES: OverrideCategories = {
  spending: ["fake-spend-a", "Água Fake"],
  income: ["fake-income-a"],
};

function row(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "fake-tx-1",
    account_id: "fake-acc",
    account: "fake account",
    account_type: "BANK",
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
    move_types: [],
    card_purchase: false,
    ...overrides,
  };
}

const NEW_NAME = "fake new category";

describe("newCategoryOffered", () => {
  it.each([
    ["spending kind", OVERRIDE_KIND.SPENDING, OVERRIDE_KIND.SPENDING, true],
    ["income kind", OVERRIDE_KIND.INCOME, OVERRIDE_KIND.SPENDING, false],
    ["move kind", OVERRIDE_KIND.MOVE, OVERRIDE_KIND.SPENDING, false],
    ["investment income kind", OVERRIDE_KIND.INVESTMENT_INCOME, OVERRIDE_KIND.SPENDING, false],
    ["natural on a spending row", NATURAL_KIND, OVERRIDE_KIND.SPENDING, true],
    ["natural on an income row", NATURAL_KIND, OVERRIDE_KIND.INCOME, false],
    ["natural with no natural kind", NATURAL_KIND, "" as const, false],
  ])("%s", (_name, kind, naturalKind, want) => {
    expect(newCategoryOffered(kind, naturalKind)).toBe(want);
  });
});

describe("newCategoryNameValid", () => {
  it.each([
    ["one character", "a", true],
    ["trimmed to one character", "  a  ", true],
    ["thirty characters", "a".repeat(30), true],
    ["thirty-one characters", "a".repeat(31), false],
    ["thirty accented characters", "ç".repeat(30), true],
    ["thirty one-emoji characters", "🙂".repeat(30), true],
    ["empty", "", false],
    ["spaces only", "   ", false],
  ])("%s", (_name, name, want) => {
    expect(newCategoryNameValid(name)).toBe(want);
  });
});

describe("foldCategoryName", () => {
  it.each([
    ["lowercases", "FAKE Spend", "fake spend"],
    ["strips accents", "Água Fake", "agua fake"],
    ["strips cedilla", "Ação Fake", "acao fake"],
    ["trims", "  fake  ", "fake"],
  ])("%s", (_name, input, want) => {
    expect(foldCategoryName(input)).toBe(want);
  });
});

describe("existingSpendingCategory", () => {
  it.each([
    ["same name in other case", "FAKE-SPEND-A", "fake-spend-a"],
    ["accent-free spelling of an accented name", "agua fake", "Água Fake"],
    ["income-only name is not offered", "fake-income-a", null],
    ["unknown name", "fake unknown", null],
    ["blank name", "   ", null],
  ])("%s", (_name, input, want) => {
    expect(existingSpendingCategory(input, CATEGORIES)).toBe(want);
  });
});

describe("taken-name handling", () => {
  it("recognises the server's taken-name refusal only", () => {
    expect(isCategoryTaken(new CashflowFetchError(409, "category already exists"))).toBe(true);
    expect(isCategoryTaken(new CashflowFetchError(409, "rule changed"))).toBe(false);
    expect(isCategoryTaken(new CashflowFetchError(400, "category already exists"))).toBe(false);
    expect(isCategoryTaken(new CashflowFetchError(500))).toBe(false);
    expect(isCategoryTaken(new Error("category already exists"))).toBe(false);
  });

  it("marks the draft taken and keeps the typed name", () => {
    const draft = { name: "FAKE-SPEND-A", taken: false };
    expect(markNewCategoryTaken(draft)).toEqual({ name: "FAKE-SPEND-A", taken: true });
  });

  it("clears taken when the owner edits the name", () => {
    const taken = { name: "fake-spend-a", taken: true };
    expect(editNewCategoryName(taken, "fake-spend-b")).toEqual({ name: "fake-spend-b", taken: false });
  });
});

describe("draft readiness and hint", () => {
  it.each([
    ["empty draft", { name: "", taken: false }, false, "Type a name of 1 to 30 characters."],
    ["valid name", { name: NEW_NAME, taken: false }, true, null],
    ["taken name", { name: NEW_NAME, taken: true }, false, null],
    ["too long", { name: "a".repeat(31), taken: false }, false, "Type a name of 1 to 30 characters."],
  ])("%s", (_name, draft, ready, hint) => {
    expect(newCategoryReady(draft)).toBe(ready);
    expect(newCategoryHint(draft)).toBe(hint);
  });

  it("starts empty and not taken", () => {
    expect(newCategoryDraft()).toEqual({ name: "", taken: false });
  });
});

describe("buildNewCategoryPatch", () => {
  it("sends only the new category when the row's kind and month do not change", () => {
    const r = row();
    const form: OverrideForm = formFromRow(r);
    const patch = buildNewCategoryPatch(r, form, REVIEW_ACTION.SAVE, CATEGORIES, `  ${NEW_NAME}  `);
    expect(patch).toEqual({ new_category: NEW_NAME });
    expect(JSON.stringify(patch)).toBe(`{"new_category":"${NEW_NAME}"}`);
  });

  it("sends the kind with the new category when the owner switches a move to spending", () => {
    const r = row({ natural_kind: OVERRIDE_KIND.MOVE, category: "", bucket: "move", move_types: ["card_payment"] });
    const form: OverrideForm = { kind: OVERRIDE_KIND.SPENDING, category: "", monthOffset: 0, moveType: "" };
    expect(buildNewCategoryPatch(r, form, REVIEW_ACTION.SAVE, CATEGORIES, NEW_NAME)).toEqual({
      kind: OVERRIDE_KIND.SPENDING,
      new_category: NEW_NAME,
    });
  });

  it("drops an existing category the form had picked before the owner chose a new one", () => {
    const r = row();
    const form: OverrideForm = { ...formFromRow(r), category: "fake-spend-a" };
    const other = row({ category: "fake-spend-b" });
    const patch = buildNewCategoryPatch(other, form, REVIEW_ACTION.SAVE, CATEGORIES, NEW_NAME);
    expect(patch).not.toHaveProperty("category");
    expect(patch).toEqual({ new_category: NEW_NAME });
  });

  it("keeps the month and the review action in the same request", () => {
    const r = row();
    const form: OverrideForm = { ...formFromRow(r), monthOffset: 1 };
    expect(buildNewCategoryPatch(r, form, REVIEW_ACTION.MARK_REVIEWED, CATEGORIES, NEW_NAME)).toEqual({
      new_category: NEW_NAME,
      month_offset: 1,
      reviewed: true,
    });
  });

  it("does not send a category key on any path", () => {
    const r = row({ natural_kind: OVERRIDE_KIND.INCOME, category: "fake-income-a", bucket: "income" });
    const form: OverrideForm = { kind: OVERRIDE_KIND.SPENDING, category: "", monthOffset: 0, moveType: "" };
    expect(buildNewCategoryPatch(r, form, REVIEW_ACTION.SAVE, CATEGORIES, NEW_NAME)).not.toHaveProperty("category");
  });
});

describe("buildNewCategoryPatch exact body by starting override, chosen kind and review action", () => {
  const plain = row();
  const spendingOverride = row({
    category: "fake-spend-b",
    override: { category: "fake-spend-b", month_offset: null, kind: OVERRIDE_KIND.SPENDING, reviewed: false },
  });
  const incomeRow = row({ natural_kind: OVERRIDE_KIND.INCOME, bucket: "income", category: "fake-income-a" });
  const moveRow = row({ natural_kind: OVERRIDE_KIND.MOVE, bucket: "move", category: "", move_types: ["card_payment"] });
  const typedMoveRow = row({
    natural_kind: OVERRIDE_KIND.MOVE,
    bucket: "move",
    category: "",
    move_types: ["card_payment"],
    override: { category: "", month_offset: null, kind: OVERRIDE_KIND.MOVE, reviewed: false, move_type: "card_payment" },
  });
  const spendingChosen: OverrideForm = { kind: OVERRIDE_KIND.SPENDING, category: "", monthOffset: 0, moveType: "" };

  const cases: Array<{ name: string; start: CashflowTransaction; form: OverrideForm; action: ReviewAction; body: OverridePatch }> = [
    { name: "plain spending row, save", start: plain, form: formFromRow(plain), action: REVIEW_ACTION.SAVE, body: { new_category: NEW_NAME } },
    {
      name: "plain spending row, mark reviewed",
      start: plain,
      form: formFromRow(plain),
      action: REVIEW_ACTION.MARK_REVIEWED,
      body: { new_category: NEW_NAME, reviewed: true },
    },
    {
      name: "plain spending row, mark unreviewed",
      start: plain,
      form: formFromRow(plain),
      action: REVIEW_ACTION.MARK_UNREVIEWED,
      body: { new_category: NEW_NAME, reviewed: false },
    },
    {
      name: "plain spending row, month one back",
      start: plain,
      form: { ...formFromRow(plain), monthOffset: -1 },
      action: REVIEW_ACTION.SAVE,
      body: { month_offset: -1, new_category: NEW_NAME },
    },
    {
      name: "stored spending override, kind kept",
      start: spendingOverride,
      form: formFromRow(spendingOverride),
      action: REVIEW_ACTION.SAVE,
      body: { new_category: NEW_NAME },
    },
    {
      name: "plain row, another category picked first",
      start: plain,
      form: { ...formFromRow(plain), category: "fake-spend-b" },
      action: REVIEW_ACTION.SAVE,
      body: { new_category: NEW_NAME },
    },
    {
      name: "income row switched to spending",
      start: incomeRow,
      form: spendingChosen,
      action: REVIEW_ACTION.SAVE,
      body: { kind: OVERRIDE_KIND.SPENDING, new_category: NEW_NAME },
    },
    {
      name: "income row switched to spending, mark reviewed",
      start: incomeRow,
      form: spendingChosen,
      action: REVIEW_ACTION.MARK_REVIEWED,
      body: { kind: OVERRIDE_KIND.SPENDING, new_category: NEW_NAME, reviewed: true },
    },
    {
      name: "untyped move row switched to spending",
      start: moveRow,
      form: spendingChosen,
      action: REVIEW_ACTION.SAVE,
      body: { kind: OVERRIDE_KIND.SPENDING, new_category: NEW_NAME },
    },
    {
      name: "typed move override switched to spending",
      start: typedMoveRow,
      form: spendingChosen,
      action: REVIEW_ACTION.SAVE,
      body: { kind: OVERRIDE_KIND.SPENDING, new_category: NEW_NAME },
    },
  ];

  it.each(cases)("$name", ({ start, form, action, body }) => {
    expect(buildNewCategoryPatch(start, form, action, CATEGORIES, NEW_NAME)).toStrictEqual(body);
  });
});
