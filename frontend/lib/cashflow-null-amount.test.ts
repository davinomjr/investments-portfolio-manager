import { describe, expect, it } from "vitest";
import { drilldownRow, rowTags } from "./cashflow-drilldown";
import { NO_VALUE } from "./cashflow-format";
import { investedAmountCents } from "./cashflow-invested";
import { countedOnOtherSide } from "./cashflow-override";
import { reviewTabs } from "./cashflow-review";
import { searchRowView } from "./cashflow-search";
import { BUCKET, MOVE_TYPE, REVIEW_REASON, type CashflowTransaction } from "./cashflow-types";

function noAmountRow(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "fake-tx-null",
    account_id: "fake-acc-1",
    account: "Fake Account",
    account_type: "BANK",
    date: "2026-12-03",
    description: "fake foreign row",
    cents: null,
    bucket: BUCKET.NOT_COUNTED_YET,
    natural_kind: "",
    sub: "",
    category: "",
    review_reason: REVIEW_REASON.NO_REAIS_AMOUNT,
    effective_month: "2026-12",
    effective_date: "2026-12-03",
    status: "POSTED",
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    ...overrides,
  } as CashflowTransaction;
}

describe("rows with no amount in reais", () => {
  it("show no figure in the drill-down, search and invested lists", () => {
    const row = noAmountRow();
    expect(drilldownRow(row).amountText).toBe(NO_VALUE);
    expect(searchRowView(row).amountText).toBe(NO_VALUE);
    expect(investedAmountCents(row, "putIn")).toBeNull();
    expect(investedAmountCents(row, "takenOut")).toBeNull();
  });

  it("are never tagged as a refund", () => {
    expect(rowTags(noAmountRow())).toEqual([]);
  });

  it("offer no own-transfer choice that compares a missing amount", () => {
    expect(countedOnOtherSide(noAmountRow(), MOVE_TYPE.OWN_TRANSFER)).toBe(false);
  });

  it("are listed under the no-amount review reason", () => {
    const tabs = reviewTabs({
      total: 1,
      by_reason: { [REVIEW_REASON.NO_REAIS_AMOUNT]: 1 },
    });
    const tab = tabs.find((t) => t.tab === REVIEW_REASON.NO_REAIS_AMOUNT);
    expect(tab?.label).toBe("No Amount in Reais");
    expect(tab?.count).toBe(1);
  });

  it("has no tab for it while the counts omit it", () => {
    const tabs = reviewTabs({ total: 0, by_reason: {} });
    expect(tabs.find((t) => t.tab === REVIEW_REASON.NO_REAIS_AMOUNT)).toBeUndefined();
  });
});

describe("override form on a row with no amount in reais", () => {
  it("refuses a kind and says why, and allows a review", async () => {
    const { canSaveOverride, categoryHint, NO_AMOUNT_KIND_HINT, formFromRow, formWithKind } = await import("./cashflow-override");
    const row = noAmountRow({ override: null });
    const categories = { spending: ["Groceries"], income: ["Salary"] };
    const form = formWithKind(row, formFromRow(row), "income", categories);
    expect(canSaveOverride(row, form, categories)).toBe(false);
    expect(categoryHint(row, form, categories)).toBe(NO_AMOUNT_KIND_HINT);
  });

  it("does not point to Mark Reviewed on a dollar row with no rate", async () => {
    const { canSaveOverride, categoryHint, NO_AMOUNT_KIND_HINT, formFromRow, formWithKind } = await import("./cashflow-override");
    const row = noAmountRow({ override: null, dollar_cents: 10000, rate: undefined } as Partial<CashflowTransaction>);
    const categories = { spending: ["Groceries"], income: ["Salary"] };
    const form = formWithKind(row, formFromRow(row), "income", categories);
    expect(canSaveOverride(row, form, categories)).toBe(false);
    const hint = categoryHint(row, form, categories);
    expect(hint).not.toBeNull();
    expect(hint).not.toBe(NO_AMOUNT_KIND_HINT);
    expect(hint).not.toContain("Mark it reviewed");
    expect(hint).toContain("stays until a rate exists");
  });
});
