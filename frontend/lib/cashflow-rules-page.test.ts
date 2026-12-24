import { describe, expect, it } from "vitest";
import {
  RULES_PAGE_LABEL,
  rowsEmptyText,
  ruleCardView,
  ruleCountText,
  ruleMatchLine,
  ruleResultText,
  ruleScopeText,
  rulesLoadError,
} from "./cashflow-rules-page";
import type { CashflowRuleView } from "./cashflow-types";

function rule(overrides: Partial<CashflowRuleView> = {}): CashflowRuleView {
  return {
    id: "rule-1",
    match: "FAKE MERCHANT",
    account_type: "BANK",
    direction: "debit",
    class: "",
    category: "Groceries",
    move_type: "",
    count: 3,
    last_match_date: "2026-11-03",
    revision: 1,
    editable: true,
    invalid_reason: null,
    ...overrides,
  };
}

describe("ruleScopeText", () => {
  it.each([
    ["BANK", "debit", "Bank accounts · money out"],
    ["BANK", "credit", "Bank accounts · money in"],
    ["BANK", "", "Bank accounts · all"],
    ["CREDIT", "debit", "Cards · purchases"],
    ["CREDIT", "credit", "Cards · money in"],
    ["CREDIT", "", "Cards · all"],
  ])("%s with direction %j reads %j", (account, direction, expected) => {
    expect(ruleScopeText(account, direction)).toBe(expected);
  });
});

describe("ruleResultText", () => {
  it.each([
    [{ move_type: "card_payment", class: "card_payment", category: "" }, "Card payment"],
    [{ move_type: "own_transfer", class: "same_person_transfer", category: "" }, "Own transfer"],
    [{ move_type: "investment", class: "investment_move", category: "" }, "Investment"],
    [{ move_type: "", class: "investment_income", category: "" }, "Investment income"],
    [{ move_type: "", class: "", category: "Groceries" }, "Groceries"],
    [{ move_type: "", class: "spending", category: "" }, "Spending"],
    [{ move_type: "", class: "income", category: "" }, "Income"],
    [{ move_type: "", class: "spending", category: "Groceries" }, "Groceries"],
    [{ move_type: "", class: "salary", category: "" }, "Other result"],
  ])("%j reads %j", (fields, expected) => {
    expect(ruleResultText(fields)).toBe(expected);
  });
});

describe("ruleMatchLine", () => {
  it("joins the match text and the result with an arrow", () => {
    expect(ruleMatchLine(rule())).toBe("FAKE MERCHANT → Groceries");
  });
});

describe("ruleCountText", () => {
  it.each([
    [0, "0 transactions"],
    [1, "1 transaction"],
    [2, "2 transactions"],
  ])("%i reads %j", (count, expected) => {
    expect(ruleCountText(count)).toBe(expected);
  });
});

describe("ruleCardView", () => {
  it("shows the count and last match for a working rule", () => {
    const view = ruleCardView(rule());
    expect(view).toMatchObject({
      id: "rule-1",
      scope: "Bank accounts · money out",
      countText: "3 transactions",
      lastMatchText: "Last match 2026-11-03",
      warning: null,
      skipped: false,
      reason: null,
    });
  });

  it("warns when a working rule matches nothing", () => {
    const view = ruleCardView(rule({ count: 0, last_match_date: null }));
    expect(view.warning).toBe(RULES_PAGE_LABEL.NO_MATCH_WARNING);
    expect(view.lastMatchText).toBeNull();
  });

  it("marks a skipped rule without a no-match warning, even at zero", () => {
    const view = ruleCardView(rule({ count: 0, last_match_date: null, invalid_reason: "unknown category", editable: false }));
    expect(view.skipped).toBe(true);
    expect(view.reason).toBe("unknown category");
    expect(view.warning).toBeNull();
  });

  it("keeps the skipped reason and the count of a skipped rule that still has rows", () => {
    const view = ruleCardView(rule({ count: 2, invalid_reason: "unknown category" }));
    expect(view.skipped).toBe(true);
    expect(view.countText).toBe("2 transactions");
    expect(view.warning).toBeNull();
  });

  it("takes the scope from the account and direction", () => {
    expect(ruleCardView(rule({ account_type: "CREDIT", direction: "debit" })).scope).toBe("Cards · purchases");
  });
});

describe("rules page labels", () => {
  it("keeps the import note in the words the owner reads", () => {
    expect(RULES_PAGE_LABEL.IMPORTED).toBe("Imported. Keep CASHFLOW_RULES unchanged until rollback is no longer needed.");
  });
});

describe("rulesLoadError", () => {
  it("names the save when the read follows one", () => {
    expect(rulesLoadError(true, "Could not load cash flow.")).toBe("Saved, but the rules could not be refreshed.");
  });

  it("keeps the read's own message when nothing was saved", () => {
    expect(rulesLoadError(false, "Could not load cash flow.")).toBe("Could not load cash flow.");
  });
});

describe("rowsEmptyText", () => {
  it.each([
    [true, "This rule is not working, so it applies to no transactions."],
    [false, "No transactions match this rule."],
  ])("skipped %s reads %j", (skipped, expected) => {
    expect(rowsEmptyText(skipped)).toBe(expected);
  });
});
