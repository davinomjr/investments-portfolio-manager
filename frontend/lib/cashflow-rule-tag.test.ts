import { describe, expect, it } from "vitest";
import { rowTags, ruleTag } from "./cashflow-drilldown";
import { searchRowView } from "./cashflow-search";
import { BUCKET, type CashflowTransaction } from "./cashflow-types";

function transaction(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "tx-1",
    date: "2026-11-03",
    account: "Checking",
    description: "FAKE SUBSCRIPTION MARKER",
    cents: -2990,
    bucket: BUCKET.SPENDING,
    natural_kind: "spending",
    sub: "",
    category: "Subscriptions",
    review_reason: "",
    effective_month: "2026-11",
    effective_date: "2026-11-03",
    status: "COUNTED",
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    ...overrides,
  } as CashflowTransaction;
}

describe("rule tag", () => {
  it.each([
    { name: "no rule", match: null, text: null },
    { name: "empty match", match: "", text: null },
    { name: "rule match text", match: "FAKE SUBSCRIPTION", text: "rule FAKE SUBSCRIPTION" },
  ])("$name", ({ match, text }) => {
    expect(ruleTag(match)).toBe(text);
  });

  it("puts the rule tag after overridden and before refund", () => {
    const item = transaction({ rule_id: "card-bill", rule_match: "FAKE CARD BILL", cents: 500, override: { category: "", month_offset: null, kind: null, reviewed: null } });
    expect(rowTags(item)).toEqual(["overridden", "rule FAKE CARD BILL", "refund"]);
  });

  it("shows the rule tag in search results", () => {
    expect(searchRowView(transaction({ rule_id: "subscriptions", rule_match: "FAKE SUBSCRIPTION" })).tags).toEqual(["rule FAKE SUBSCRIPTION"]);
  });
});
