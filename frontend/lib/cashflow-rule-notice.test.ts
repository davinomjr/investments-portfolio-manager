import { describe, expect, it } from "vitest";
import { decidedByRule, hasManualEdit, ruleNoticeText, ruleResultText } from "./cashflow-rule-notice";
import type { CashflowTransaction, CashflowTransactionOverride } from "./cashflow-types";
import { BUCKET, OVERRIDE_KIND, REVIEW_REASON, TRANSACTION_SUB } from "./cashflow-types";

function row(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "fake-tx-1",
    account_id: "fake-acc",
    account: "fake account",
    account_type: "CREDIT",
    date: "2026-03-14",
    description: "FAKE SUBSCRIPTION MARKER",
    cents: -2990,
    bucket: BUCKET.SPENDING,
    natural_kind: OVERRIDE_KIND.SPENDING,
    sub: "",
    category: "fake-subscriptions",
    review_reason: "",
    effective_month: "2026-03",
    effective_date: "2026-03-14",
    status: "POSTED",
    override: null,
    rule_id: "fake-rule",
    rule_match: "FAKE SUBSCRIPTION",
    move_types: [],
    card_purchase: false,
    ...overrides,
  };
}

function override(changes: Partial<CashflowTransactionOverride> = {}): CashflowTransactionOverride {
  return { category: "", month_offset: null, kind: null, reviewed: null, ...changes };
}

describe("hasManualEdit", () => {
  it.each([
    { name: "no override", override: null, edited: false },
    { name: "month offset only", override: override({ month_offset: 1 }), edited: false },
    { name: "reviewed only", override: override({ reviewed: true }), edited: false },
    { name: "kind", override: override({ kind: OVERRIDE_KIND.INCOME }), edited: true },
    { name: "category", override: override({ category: "fake-spend-b" }), edited: true },
  ])("$name", ({ override: stored, edited }) => {
    expect(hasManualEdit(row({ override: stored }))).toBe(edited);
  });
});

describe("decidedByRule", () => {
  it.each([
    { name: "rule with no edit", patch: {}, decided: true },
    { name: "rule with a month offset", patch: { override: override({ month_offset: -1 }) }, decided: true },
    { name: "rule with a manual kind", patch: { override: override({ kind: OVERRIDE_KIND.SPENDING }), rule_id: null }, decided: false },
    { name: "rule with a manual category", patch: { override: override({ category: "fake-spend-b" }), rule_id: null }, decided: false },
    { name: "stored category that no longer exists", patch: { override: override({ category: "fake-vanished" }) }, decided: true },
    { name: "no rule", patch: { rule_id: null, rule_match: null }, decided: false },
    { name: "empty rule id", patch: { rule_id: "" }, decided: false },
  ])("$name", ({ patch, decided }) => {
    expect(decidedByRule(row(patch))).toBe(decided);
  });
});

describe("ruleResultText", () => {
  it.each([
    { name: "category on spending", changes: { bucket: BUCKET.SPENDING, category: "fake-subscriptions" }, result: "fake-subscriptions" },
    { name: "category on income", changes: { bucket: BUCKET.INCOME, category: "fake-income" }, result: "fake-income" },
    { name: "spending with no category", changes: { bucket: BUCKET.SPENDING, category: "" }, result: null },
    { name: "card payment", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.CARD_PAYMENT }, result: "Card payment" },
    { name: "own transfer", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.OWN_TRANSFER }, result: "Own transfer" },
    { name: "investment in", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.INVESTMENT_IN }, result: "Investment" },
    { name: "investment out", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.INVESTMENT_OUT }, result: "Investment" },
    { name: "into liquidity", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.LIQUIDITY_IN }, result: "Into liquidity" },
    { name: "out of liquidity", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.LIQUIDITY_OUT }, result: "Out of liquidity" },
    { name: "automatic sweep", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.AUTOMATIC_SWEEP }, result: "Automatic sweep" },
    { name: "investment tax", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.INVESTMENT_TAX }, result: "Investment tax" },
    { name: "move with an unknown sub", changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.OTHER_MANUAL }, result: null },
    { name: "investment income", changes: { bucket: BUCKET.INVESTMENT_INCOME, category: "" }, result: "Investment income" },
    { name: "exchange", changes: { bucket: BUCKET.NOT_COUNTED_YET, category: "Uncategorized", review_reason: REVIEW_REASON.EXCHANGE }, result: "Exchange" },
    { name: "not counted yet without exchange", changes: { bucket: BUCKET.NOT_COUNTED_YET, category: "Uncategorized", review_reason: "" as const }, result: null },
  ])("$name", ({ changes, result }) => {
    expect(ruleResultText(row(changes))).toBe(result);
  });
});

describe("ruleNoticeText", () => {
  it.each([
    {
      name: "category rule",
      changes: {},
      text: "Set by rule: FAKE SUBSCRIPTION → fake-subscriptions",
    },
    {
      name: "card payment rule",
      changes: { account_type: "BANK" as const, bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.CARD_PAYMENT, category: "" },
      text: "Set by rule: FAKE SUBSCRIPTION → Card payment",
    },
    {
      name: "rule with a month offset keeps the notice",
      changes: { override: override({ month_offset: 1 }) },
      text: "Set by rule: FAKE SUBSCRIPTION → fake-subscriptions",
    },
    {
      name: "manual kind never shows the notice",
      changes: { override: override({ kind: OVERRIDE_KIND.SPENDING, category: "fake-spend-b" }), rule_id: null },
      text: null,
    },
    {
      name: "stored category that no longer exists still shows the rule",
      changes: { override: override({ category: "fake-vanished" }) },
      text: "Set by rule: FAKE SUBSCRIPTION → fake-subscriptions",
    },
    {
      name: "manual category never shows the notice",
      changes: { override: override({ category: "fake-spend-b" }), rule_id: null },
      text: null,
    },
    {
      name: "no rule shows no notice",
      changes: { rule_id: null, rule_match: null },
      text: null,
    },
    {
      name: "a result with no words shows the match text alone",
      changes: { category: "" },
      text: "Set by rule: FAKE SUBSCRIPTION",
    },
    {
      name: "liquidity move shows its result",
      changes: { bucket: BUCKET.MOVE, sub: TRANSACTION_SUB.LIQUIDITY_OUT, category: "" },
      text: "Set by rule: FAKE SUBSCRIPTION → Out of liquidity",
    },
    {
      name: "exchange shows its result",
      changes: { bucket: BUCKET.NOT_COUNTED_YET, category: "Uncategorized", review_reason: REVIEW_REASON.EXCHANGE },
      text: "Set by rule: FAKE SUBSCRIPTION → Exchange",
    },
    {
      name: "empty match text drops the match",
      changes: { rule_match: "" },
      text: "Set by rule → fake-subscriptions",
    },
  ])("$name", ({ changes, text }) => {
    expect(ruleNoticeText(row(changes))).toBe(text);
  });
});
