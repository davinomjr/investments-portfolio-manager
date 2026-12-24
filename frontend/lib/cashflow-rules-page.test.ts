import { describe, expect, it } from "vitest";
import {
  RULES_PAGE_LABEL,
  rowsEmptyText,
  ruleCardView,
  ruleCountText,
  ruleMatchLine,
  ruleNoticeText,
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
      notice: null,
      skipped: false,
      reason: null,
    });
  });

  it("shows no notice for a working rule with no facts that matches rows", () => {
    expect(ruleCardView(rule()).notice).toBeNull();
  });

  it("marks a skipped rule without a notice, even at zero", () => {
    const view = ruleCardView(rule({ count: 0, last_match_date: null, invalid_reason: "unknown category", editable: false }));
    expect(view.skipped).toBe(true);
    expect(view.reason).toBe("unknown category");
    expect(view.notice).toBeNull();
  });

  it("keeps the skipped reason and the count of a skipped rule that still has rows", () => {
    const view = ruleCardView(rule({ count: 2, invalid_reason: "unknown category" }));
    expect(view.skipped).toBe(true);
    expect(view.countText).toBe("2 transactions");
    expect(view.notice).toBeNull();
  });

  it("takes the notice from the facts", () => {
    const facts = { fits: 2, decided: 0, edited: 2, protected: 0, future: 0, newer: 0, not_needed: false };
    expect(ruleCardView(rule({ count: 0, facts })).notice).toBe("Fits 2 transactions but decides none: 2 edited by hand");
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

describe("ruleNoticeText", () => {
  type Facts = NonNullable<CashflowRuleView["facts"]>;
  const none: Facts = { fits: 0, decided: 0, edited: 0, protected: 0, future: 0, newer: 0, not_needed: false };
  const decidesSome: Facts = { ...none, fits: 3, decided: 3 };
  const cases: [string, Partial<CashflowRuleView>, string | null][] = [
    ["no facts, zero rows", { count: 0, facts: undefined }, "No transactions match"],
    ["no facts, some rows", { count: 4, facts: undefined }, null],
    ["null facts, zero rows", { count: 0, facts: null }, "No transactions match"],
    ["invalid rule, zero facts", { count: 0, invalid_reason: "unknown category", facts: null }, null],
    ["invalid rule with facts", { count: 2, invalid_reason: "unknown category", facts: { ...decidesSome, not_needed: true } }, null],
    ["fits none", { count: 0, facts: none }, "No transactions match"],
    ["decides some, nothing to say", { count: 3, facts: decidesSome }, null],
    ["not needed, one", { count: 1, facts: { ...decidesSome, fits: 1, decided: 1, not_needed: true } }, "Not needed right now: its transaction gets the same result without it"],
    ["not needed, many", { count: 3, facts: { ...decidesSome, not_needed: true } }, "Not needed right now: its transactions get the same result without it"],
    ["not needed, one decided of three fits", { count: 1, facts: { ...decidesSome, fits: 3, decided: 1, newer: 2, not_needed: true } }, "Not needed right now: its transaction gets the same result without it"],
    ["decides none, one edited", { count: 0, facts: { ...none, fits: 1, edited: 1 } }, "Fits 1 transaction but decides none: 1 edited by hand"],
    ["decides none, many edited", { count: 0, facts: { ...none, fits: 2, edited: 2 } }, "Fits 2 transactions but decides none: 2 edited by hand"],
    ["decides none, one protected", { count: 0, facts: { ...none, fits: 1, protected: 1 } }, "Fits 1 transaction but decides none: 1 that rules never change"],
    ["decides none, one future", { count: 0, facts: { ...none, fits: 1, future: 1 } }, "Fits 1 transaction but decides none: 1 dated in the future"],
    ["decides none, one newer", { count: 0, facts: { ...none, fits: 1, newer: 1 } }, "Fits 1 transaction but decides none: 1 covered by a newer rule"],
    [
      "decides none, mix in order",
      { count: 0, facts: { ...none, fits: 6, edited: 1, protected: 2, future: 0, newer: 3 } },
      "Fits 6 transactions but decides none: 1 edited by hand, 2 that rules never change, 3 covered by a newer rule",
    ],
    [
      "decides none, every part",
      { count: 0, facts: { ...none, fits: 4, edited: 1, protected: 1, future: 1, newer: 1 } },
      "Fits 4 transactions but decides none: 1 edited by hand, 1 that rules never change, 1 dated in the future, 1 covered by a newer rule",
    ],
  ];

  it.each(cases)("%s", (_name, fields, expected) => {
    expect(ruleNoticeText(rule(fields))).toBe(expected);
  });
});

describe("rowsEmptyText", () => {
  it.each([
    [true, "This rule is not working, so it applies to no transactions."],
    [false, "This rule decides no transactions."],
  ])("skipped %s reads %j", (skipped, expected) => {
    expect(rowsEmptyText(skipped)).toBe(expected);
  });
});
