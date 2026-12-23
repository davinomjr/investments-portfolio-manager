import { describe, expect, it } from "vitest";
import { CashflowFetchError } from "./cashflow-messages";
import { newCategoryDraft } from "./cashflow-new-category";
import {
  RULE_ACCOUNT,
  RULE_DIRECTION,
  RULE_RESULT,
  changeRuleDraft,
  draftFromRule,
  draftKey,
  emptyRuleDraft,
  isRuleChanged,
  isRuleGone,
  offeredResults,
  otherSideNote,
  previewBody,
  previewLines,
  previewMatchesDraft,
  ruleBody,
  ruleDraftHint,
  saveEnabled,
  type PreviewState,
  type RuleBody,
  type RuleDraft,
} from "./cashflow-rule-form";
import type { CashflowRulePreview, CashflowRuleView, OverrideCategories } from "./cashflow-types";

const CATEGORIES: OverrideCategories = { spending: ["fake-spend-a", "fake-spend-b"], income: ["fake-income-a"] };
const FAKE_MATCH = "FAKE NEEDLE";

function draft(changes: Partial<RuleDraft> = {}): RuleDraft {
  return { ...emptyRuleDraft(), match: FAKE_MATCH, ...changes };
}

function storedRule(changes: Partial<CashflowRuleView> = {}): CashflowRuleView {
  return {
    id: "r-fake1",
    match: FAKE_MATCH,
    account_type: "BANK",
    direction: "debit",
    class: "",
    category: "fake-spend-a",
    move_type: "",
    count: 2,
    last_match_date: null,
    revision: 3,
    editable: true,
    invalid_reason: null,
    ...changes,
  };
}

function preview(changes: Partial<CashflowRulePreview> = {}): CashflowRulePreview {
  return {
    account_type: "BANK",
    matches: 4,
    total: 20,
    changed: 0,
    changed_months: 0,
    keep_manual_edit: 0,
    months: [],
    rows: { page: 1, page_size: 100, total: 0, items: [] },
    ...changes,
  };
}

describe("offeredResults", () => {
  it.each([
    { name: "bank money out", account: "BANK", direction: "debit", result: ["spending", "card_payment", "own_transfer", "investment", "investment_income"] },
    { name: "bank money in", account: "BANK", direction: "credit", result: ["spending", "income", "card_payment", "own_transfer", "investment", "investment_income"] },
    { name: "bank any direction keeps what both sides take", account: "BANK", direction: "", result: ["spending", "card_payment", "own_transfer", "investment", "investment_income"] },
    { name: "card money out is spending only", account: "CREDIT", direction: "debit", result: ["spending"] },
    { name: "card money in adds card payment", account: "CREDIT", direction: "credit", result: ["spending", "card_payment"] },
    { name: "card any direction is spending only", account: "CREDIT", direction: "", result: ["spending"] },
  ])("$name", ({ account, direction, result }) => {
    expect(offeredResults(account as "BANK" | "CREDIT", direction as "" | "debit" | "credit")).toEqual(result);
  });
});

describe("changeRuleDraft", () => {
  it("clears a result that the new direction does not offer", () => {
    const next = changeRuleDraft(draft({ result: RULE_RESULT.INCOME, category: "fake-income-a", direction: RULE_DIRECTION.CREDIT }), {
      direction: RULE_DIRECTION.DEBIT,
    });
    expect(next.result).toBe("");
    expect(next.category).toBe("");
  });

  it("keeps a result the new account still offers", () => {
    const next = changeRuleDraft(draft({ result: RULE_RESULT.SPENDING, category: "fake-spend-a" }), { direction: RULE_DIRECTION.CREDIT });
    expect(next.result).toBe(RULE_RESULT.SPENDING);
    expect(next.category).toBe("fake-spend-a");
  });

  it("clears an own transfer when the account becomes a card", () => {
    const next = changeRuleDraft(draft({ result: RULE_RESULT.OWN_TRANSFER }), { account: RULE_ACCOUNT.CREDIT });
    expect(next.result).toBe("");
  });
});

describe("otherSideNote", () => {
  it.each([
    { name: "card payment on a card", account: "CREDIT", direction: "credit", result: "card_payment", note: "Counted on the other side" },
    { name: "card payment on a bank account", account: "BANK", direction: "debit", result: "card_payment", note: null },
    { name: "own transfer money in", account: "BANK", direction: "credit", result: "own_transfer", note: "Counted on the other side" },
    { name: "own transfer money out", account: "BANK", direction: "debit", result: "own_transfer", note: null },
    { name: "own transfer any direction names only money in", account: "BANK", direction: "", result: "own_transfer", note: "Money in is counted on the other side" },
    { name: "no result yet", account: "BANK", direction: "debit", result: "", note: null },
  ])("$name", ({ account, direction, result, note }) => {
    expect(otherSideNote(account as "BANK" | "CREDIT", direction as "" | "debit" | "credit", result as "" | "own_transfer" | "card_payment")).toBe(note);
  });
});

describe("ruleBody", () => {
  it.each([
    {
      name: "spending category, money out",
      changes: { result: RULE_RESULT.SPENDING, category: "fake-spend-a", direction: RULE_DIRECTION.DEBIT },
      body: { match: FAKE_MATCH, account_type: "BANK", direction: "debit", result: { category: "fake-spend-a" } },
    },
    {
      name: "income category, money in",
      changes: { result: RULE_RESULT.INCOME, category: "fake-income-a", direction: RULE_DIRECTION.CREDIT },
      body: { match: FAKE_MATCH, account_type: "BANK", direction: "credit", result: { category: "fake-income-a" } },
    },
    {
      name: "card payment",
      changes: { account: RULE_ACCOUNT.CREDIT, direction: RULE_DIRECTION.CREDIT, result: RULE_RESULT.CARD_PAYMENT },
      body: { match: FAKE_MATCH, account_type: "CREDIT", direction: "credit", result: { class: "card_payment", move_type: "card_payment" } },
    },
    {
      name: "own transfer",
      changes: { result: RULE_RESULT.OWN_TRANSFER },
      body: { match: FAKE_MATCH, account_type: "BANK", result: { class: "same_person_transfer", move_type: "own_transfer" } },
    },
    {
      name: "investment",
      changes: { result: RULE_RESULT.INVESTMENT },
      body: { match: FAKE_MATCH, account_type: "BANK", result: { class: "investment_move", move_type: "investment" } },
    },
    {
      name: "investment income",
      changes: { result: RULE_RESULT.INVESTMENT_INCOME },
      body: { match: FAKE_MATCH, account_type: "BANK", result: { class: "investment_income" } },
    },
  ])("$name", ({ changes, body }) => {
    expect(ruleBody(draft(changes), CATEGORIES)).toEqual(body);
  });

  it("sends a typed new spending category by name, with an empty result", () => {
    const body = ruleBody(draft({ result: RULE_RESULT.SPENDING, newCategory: { name: "  fake-new  ", taken: false } }), CATEGORIES);
    expect(body).toEqual({ match: FAKE_MATCH, account_type: "BANK", result: {}, new_category: "fake-new" });
  });

  it("trims match text the owner typed", () => {
    const typed = changeRuleDraft(draft({ result: RULE_RESULT.INVESTMENT }), { match: "  FAKE NEEDLE  " });
    expect(ruleBody(typed, CATEGORIES)?.match).toBe(FAKE_MATCH);
  });

  it("sends the stored match byte for byte again once the owner restores it", () => {
    const stored = draftFromRule(storedRule({ match: "FAKE NEEDLE " }), CATEGORIES) as RuleDraft;
    const typed = changeRuleDraft(stored, { match: "  OTHER  " });
    expect(ruleBody(typed, CATEGORIES)?.match).toBe("OTHER");
    const restored = changeRuleDraft(typed, { match: "FAKE NEEDLE " });
    expect(ruleBody(restored, CATEGORIES)?.match).toBe("FAKE NEEDLE ");
  });

  it("sends a stored match byte for byte until the owner edits it", () => {
    const stored = draftFromRule(storedRule({ match: "FAKE NEEDLE " }), CATEGORIES) as RuleDraft;
    const recategorised = changeRuleDraft(stored, { result: RULE_RESULT.SPENDING, category: "fake-spend-b" });
    expect(ruleBody(recategorised, CATEGORIES)).toEqual({
      match: "FAKE NEEDLE ",
      account_type: "BANK",
      direction: "debit",
      result: { category: "fake-spend-b" },
    });
  });

  it.each([
    { name: "match under three characters", changes: { match: "ab", result: RULE_RESULT.INVESTMENT } },
    { name: "no result", changes: {} },
    { name: "category no longer listed", changes: { result: RULE_RESULT.SPENDING, category: "fake-gone" } },
    { name: "taken new category name is not ready", changes: { result: RULE_RESULT.SPENDING, newCategory: { name: "fake-x", taken: true } } },
    { name: "result not offered for the direction", changes: { result: RULE_RESULT.INCOME, category: "fake-income-a", direction: RULE_DIRECTION.DEBIT } },
  ])("is null for $name", ({ changes }) => {
    expect(ruleBody(draft(changes), CATEGORIES)).toBeNull();
  });
});

describe("draftFromRule", () => {
  it("returns null for a rule the form cannot express", () => {
    expect(draftFromRule(storedRule({ editable: false }), CATEGORIES)).toBeNull();
  });

  it.each([
    { name: "spending category", rule: storedRule(), result: RULE_RESULT.SPENDING, category: "fake-spend-a" },
    { name: "income category", rule: storedRule({ direction: "credit", category: "fake-income-a" }), result: RULE_RESULT.INCOME, category: "fake-income-a" },
    { name: "card payment by class", rule: storedRule({ account_type: "CREDIT", class: "card_payment", category: "" }), result: RULE_RESULT.CARD_PAYMENT, category: "" },
    { name: "own transfer by move type", rule: storedRule({ class: "same_person_transfer", move_type: "own_transfer", category: "" }), result: RULE_RESULT.OWN_TRANSFER, category: "" },
    { name: "investment by move type", rule: storedRule({ class: "investment_move", move_type: "investment", category: "" }), result: RULE_RESULT.INVESTMENT, category: "" },
    { name: "investment income", rule: storedRule({ class: "investment_income", category: "" }), result: RULE_RESULT.INVESTMENT_INCOME, category: "" },
  ])("opens $name", ({ rule, result, category }) => {
    const opened = draftFromRule(rule, CATEGORIES);
    expect(opened?.result).toBe(result);
    expect(opened?.category).toBe(category);
    expect(opened?.match).toBe(FAKE_MATCH);
  });

  it("carries the direction and account of the stored rule", () => {
    const opened = draftFromRule(storedRule({ account_type: "CREDIT", direction: "" }), CATEGORIES);
    expect(opened?.account).toBe(RULE_ACCOUNT.CREDIT);
    expect(opened?.direction).toBe(RULE_DIRECTION.ANY);
  });
});

describe("preview keys", () => {
  const body = ruleBody(draft({ result: RULE_RESULT.INVESTMENT }), CATEGORIES) as RuleBody;

  it("adds the rule id only for an edit", () => {
    expect(previewBody(null, body)).toEqual(body);
    expect(previewBody("r-fake1", body)).toEqual({ rule_id: "r-fake1", ...body });
  });

  it("changes with the rule and the draft", () => {
    const other = ruleBody(draft({ result: RULE_RESULT.OWN_TRANSFER }), CATEGORIES) as RuleBody;
    expect(draftKey(null, body)).not.toBe(draftKey("r-fake1", body));
    expect(draftKey(null, body)).not.toBe(draftKey(null, other));
    expect(draftKey(null, body)).toBe(draftKey(null, { ...body }));
  });
});

describe("saveEnabled", () => {
  const ready = draft({ result: RULE_RESULT.INVESTMENT });
  const key = draftKey(null, ruleBody(ready, CATEGORIES) as RuleBody);
  const good: PreviewState = { key, seq: 1, status: "ready", preview: preview() };

  it.each([
    { name: "no preview yet", state: null, saving: false, draftValue: ready, enabled: false },
    { name: "preview of an older draft", state: { ...good, key: "old" }, saving: false, draftValue: ready, enabled: false },
    { name: "failed preview", state: { key, status: "failed" as const, message: "invalid rule" }, saving: false, draftValue: ready, enabled: false },
    { name: "save in flight", state: good, saving: true, draftValue: ready, enabled: false },
    { name: "draft not ready", state: good, saving: false, draftValue: draft({ result: RULE_RESULT.INVESTMENT, match: "ab" }), enabled: false },
    { name: "preview of the current draft", state: good, saving: false, draftValue: ready, enabled: true },
  ])("$name", ({ state, saving, draftValue, enabled }) => {
    expect(saveEnabled(draftValue, CATEGORIES, state, key, saving)).toBe(enabled);
  });

  it("recognises only a ready preview of the same key", () => {
    expect(previewMatchesDraft(good, key)).toBe(true);
    expect(previewMatchesDraft({ key, status: "failed", message: "invalid rule" }, key)).toBe(false);
  });
});

describe("previewLines", () => {
  it("says what the preview counts, in order", () => {
    const lines = previewLines(
      preview({
        matches: 4,
        total: 20,
        changed: 3,
        changed_months: 2,
        keep_manual_edit: 1,
        overlap: { also_matched_older_rows: 2, also_matched_older_rules: 2, newer_rules_win: 1, newer_rules_win_rows: 3 },
      }),
    );
    expect(lines).toEqual([
      "Matches 4 of 20 bank transactions",
      "3 transactions change over 2 months",
      "1 keeps your manual edit",
      "Also matched by 2 older rules; this one wins",
      "1 newer rule wins on 3 of these",
    ]);
  });

  it("uses card words and singular forms", () => {
    const lines = previewLines(
      preview({
        account_type: "CREDIT",
        matches: 1,
        total: 9,
        changed: 1,
        changed_months: 1,
        overlap: { also_matched_older_rows: 1, also_matched_older_rules: 1, newer_rules_win: 0, newer_rules_win_rows: 0 },
      }),
    );
    expect(lines[0]).toBe("Matches 1 of 9 card transactions");
    expect(lines[1]).toBe("1 transaction changes over 1 month");
    expect(lines[2]).toBe("Also matched by 1 older rule; this one wins");
    expect(previewLines(preview({ keep_manual_edit: 1 }))[2]).toBe("1 keeps your manual edit");
    expect(lines).toHaveLength(3);
  });

  it("says when nothing changes and omits overlap without an overlap", () => {
    expect(previewLines(preview())).toEqual(["Matches 4 of 20 bank transactions", "No transactions change"]);
  });
});

describe("ruleDraftHint", () => {
  it.each([
    { name: "short match", changes: { match: "ab" }, hint: "Type at least 3 characters to match." },
    { name: "no result", changes: {}, hint: "Choose what matching transactions become." },
    { name: "no category", changes: { result: RULE_RESULT.SPENDING }, hint: "Choose a category." },
    { name: "empty new category name", changes: { result: RULE_RESULT.SPENDING, newCategory: newCategoryDraft() }, hint: "Type a name of 1 to 30 characters." },
    { name: "new category name in range", changes: { result: RULE_RESULT.SPENDING, newCategory: { name: "fake-new", taken: false } }, hint: null },
    { name: "complete", changes: { result: RULE_RESULT.INVESTMENT }, hint: null },
  ])("$name", ({ changes, hint }) => {
    expect(ruleDraftHint(draft(changes), CATEGORIES)).toBe(hint);
  });
});

describe("isRuleChanged", () => {
  it.each([
    { name: "stale revision", error: new CashflowFetchError(409, "rule changed"), changed: true },
    { name: "taken category", error: new CashflowFetchError(409, "category already exists"), changed: false },
    { name: "bad request", error: new CashflowFetchError(400, "invalid rule"), changed: false },
    { name: "plain error", error: new Error("rule changed"), changed: false },
  ])("$name", ({ error, changed }) => {
    expect(isRuleChanged(error)).toBe(changed);
  });
});

describe("isRuleGone", () => {
  it.each([
    { name: "rule not found", error: new CashflowFetchError(404, "rule not found"), gone: true },
    { name: "transaction not found", error: new CashflowFetchError(404, "transaction not found"), gone: false },
    { name: "stale revision", error: new CashflowFetchError(409, "rule changed"), gone: false },
  ])("$name", ({ error, gone }) => {
    expect(isRuleGone(error)).toBe(gone);
  });
});
