import { describe, expect, it } from "vitest";
import { transactionsUrl } from "./cashflow-client";
import { DRILLDOWN_BUCKET, DRILLDOWN_LABEL } from "./cashflow-drilldown";
import { formatBrl } from "./cashflow-format";
import {
  INVESTED_LABEL,
  investedAmountCents,
  investedFilter,
  investedListFilters,
  investedPanelTitle,
  investedRow,
  investedScopeOfThisMonth,
  investedTotals,
  pageMatchesSub,
} from "./cashflow-invested";
import { BUCKET, TRANSACTION_SUB, type CashflowTransaction } from "./cashflow-types";

const MONTH = "2026-12";

function txn(overrides: Partial<CashflowTransaction>): CashflowTransaction {
  return {
    id: "fake-tx-1",
    account_id: "fake-acc-1",
    account: "Fake Bank",
    account_type: "BANK",
    date: "2026-12-03",
    description: "fake transfer",
    cents: -10000,
    bucket: BUCKET.MOVE,
    natural_kind: "investment_in",
    sub: TRANSACTION_SUB.INVESTMENT_IN,
    category: "",
    review_reason: "",
    effective_month: MONTH,
    effective_date: "2026-12-03",
    status: "POSTED",
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: [],
    ...overrides,
  } as CashflowTransaction;
}

describe("investedListFilters", () => {
  it("pairs Put In with investment_in and Taken Out with investment_out, this month cut at the day", () => {
    expect(investedListFilters({ month: MONTH, throughDay: 20 })).toStrictEqual({
      putIn: { month: MONTH, sub: "investment_in", throughDay: 20 },
      takenOut: { month: MONTH, sub: "investment_out", throughDay: 20 },
    });
  });

  it("past month: sub only on both lists", () => {
    expect(investedListFilters({ month: "2026-11" })).toStrictEqual({
      putIn: { month: "2026-11", sub: "investment_in" },
      takenOut: { month: "2026-11", sub: "investment_out" },
    });
  });
});

describe("investedPanelTitle", () => {
  it("names the figure to today when the scope is cut at a day", () => {
    expect(investedPanelTitle({ month: MONTH, throughDay: 20 })).toBe("Net Invested So Far");
  });

  it("is plain Invested for a full past month", () => {
    expect(investedPanelTitle({ month: "2026-11" })).toBe("Invested");
  });
});

describe("investedScopeOfThisMonth", () => {
  it("takes the month and cuts at the day the figure stops", () => {
    expect(investedScopeOfThisMonth({ month: MONTH, day: 20 })).toStrictEqual({ month: MONTH, throughDay: 20 });
  });
});

describe("investedFilter", () => {
  it.each([
    { name: "put in this month", scope: { month: MONTH, throughDay: 20 }, sub: TRANSACTION_SUB.INVESTMENT_IN, want: { month: MONTH, sub: "investment_in", throughDay: 20 } },
    { name: "taken out this month", scope: { month: MONTH, throughDay: 20 }, sub: TRANSACTION_SUB.INVESTMENT_OUT, want: { month: MONTH, sub: "investment_out", throughDay: 20 } },
    { name: "past month has no day cut", scope: { month: "2026-11" }, sub: TRANSACTION_SUB.INVESTMENT_IN, want: { month: "2026-11", sub: "investment_in" } },
  ])("$name", ({ scope, sub, want }) => {
    expect(investedFilter(scope, sub)).toStrictEqual(want);
  });

  it("never sets a bucket, so the list cannot become spending", () => {
    for (const sub of [TRANSACTION_SUB.INVESTMENT_IN, TRANSACTION_SUB.INVESTMENT_OUT]) {
      expect(investedFilter({ month: MONTH, throughDay: 5 }, sub)).not.toHaveProperty("bucket");
    }
  });

  it("keeps the category drill-down URL unchanged: spending bucket, no sub", () => {
    const params = new URL(
      transactionsUrl({ month: MONTH, category: "Groceries", bucket: DRILLDOWN_BUCKET, throughDay: 20 }),
      "http://localhost",
    ).searchParams;
    expect(params.get("bucket")).toBe(BUCKET.SPENDING);
    expect(params.has("sub")).toBe(false);
    expect(params.get("through_day")).toBe("20");
  });

  it("puts sub into the invested URL and keeps through_day", () => {
    const params = new URL(transactionsUrl(investedFilter({ month: MONTH, throughDay: 9 }, TRANSACTION_SUB.INVESTMENT_OUT)), "http://localhost").searchParams;
    expect(params.get("sub")).toBe("investment_out");
    expect(params.get("through_day")).toBe("9");
    expect(params.has("bucket")).toBe(false);
  });
});

describe("investedTotals", () => {
  it("takes Put In as applied and Taken Out as negative redeemed, net is their sum", () => {
    expect(investedTotals(300000, 120000)).toStrictEqual({ putInCents: 300000, takenOutCents: -120000, netCents: 180000 });
  });

  it("keeps zero as a positive zero", () => {
    expect(investedTotals(0, 0)).toStrictEqual({ putInCents: 0, takenOutCents: 0, netCents: 0 });
  });

  it.each([
    { name: "applied missing", applied: undefined, redeemed: 100 },
    { name: "redeemed missing", applied: 100, redeemed: undefined },
    { name: "both missing", applied: undefined, redeemed: undefined },
  ])("returns null when $name, so the figure stays plain text", ({ applied, redeemed }) => {
    expect(investedTotals(applied, redeemed)).toBeNull();
  });

  it("net equals put in minus taken out for every value on a centavo grid", () => {
    for (let applied = 0; applied <= 2000; applied += 137) {
      for (let redeemed = 0; redeemed <= 2000; redeemed += 211) {
        const t = investedTotals(applied, redeemed);
        expect(t?.netCents).toBe(applied - redeemed);
        expect(t?.putInCents).toBeGreaterThanOrEqual(0);
        expect(t?.takenOutCents).toBeLessThanOrEqual(0);
      }
    }
  });
});

describe("investedRow", () => {
  it("shows Put In rows positive, whatever the stored sign", () => {
    expect(investedAmountCents(txn({ cents: -10000 }), "putIn")).toBe(10000);
    expect(investedAmountCents(txn({ cents: 10000 }), "putIn")).toBe(10000);
    expect(investedRow(txn({ cents: -10000 }), "putIn").amountText).toBe(formatBrl(10000));
  });

  it("shows Taken Out rows negative, and never tags them refund", () => {
    const credit = txn({ cents: 45000, sub: TRANSACTION_SUB.INVESTMENT_OUT, natural_kind: "" });
    expect(investedAmountCents(credit, "takenOut")).toBe(-45000);
    const row = investedRow(credit, "takenOut");
    expect(row.amountText).toBe(formatBrl(-45000));
    expect(row.tags).not.toContain(DRILLDOWN_LABEL.REFUND);
  });

  it("keeps the other tags", () => {
    const override = { move_type: null } as unknown as CashflowTransaction["override"];
    const row = investedRow(txn({ cents: 45000, rule_match: "fake fund", override }), "takenOut");
    expect(row.tags).toEqual([DRILLDOWN_LABEL.OVERRIDDEN, `${DRILLDOWN_LABEL.RULE_PREFIX}fake fund`]);
  });

  it("gives signs that agree with the totals for every amount", () => {
    for (let cents = -5000; cents <= 5000; cents += 250) {
      expect(investedAmountCents(txn({ cents }), "putIn")).toBeGreaterThanOrEqual(0);
      expect(investedAmountCents(txn({ cents }), "takenOut")).toBeLessThanOrEqual(0);
    }
  });
});

describe("empty and wrong-sub handling", () => {
  it("uses the empty texts for each list", () => {
    expect(INVESTED_LABEL.PUT_IN_EMPTY).toBe("Nothing put in");
    expect(INVESTED_LABEL.TAKEN_OUT_EMPTY).toBe("Nothing taken out");
  });

  it("accepts pages whose rows all have the requested sub, and an empty page", () => {
    expect(pageMatchesSub([txn({}), txn({ id: "b" })], TRANSACTION_SUB.INVESTMENT_IN)).toBe(true);
    expect(pageMatchesSub([], TRANSACTION_SUB.INVESTMENT_OUT)).toBe(true);
  });

  it("rejects a page with a row of the other direction", () => {
    expect(pageMatchesSub([txn({}), txn({ sub: TRANSACTION_SUB.INVESTMENT_OUT })], TRANSACTION_SUB.INVESTMENT_IN)).toBe(false);
  });

  it("does not check rows when no sub was requested", () => {
    expect(pageMatchesSub([txn({ sub: TRANSACTION_SUB.OWN_TRANSFER })], undefined)).toBe(true);
  });
});
