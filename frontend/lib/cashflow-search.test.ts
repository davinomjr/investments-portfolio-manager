import { describe, expect, it } from "vitest";
import { searchUrl } from "./cashflow-client";
import { SEARCH_LABEL, howItCounts, searchQuery, searchRowView, titleWords } from "./cashflow-search";
import { BUCKET, type CashflowTransaction } from "./cashflow-types";

function transaction(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "tx-1",
    account_id: "acc-1",
    account: "Nubank",
    account_type: "CREDIT",
    date: "2026-03-04",
    description: "Mercado",
    cents: -12345,
    bucket: BUCKET.SPENDING,
    natural_kind: "spending",
    sub: "",
    category: "Groceries",
    review_reason: "",
    effective_month: "2026-03",
    effective_date: "",
    status: "POSTED",
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    ...overrides,
  };
}

describe("searchQuery", () => {
  it.each([
    ["", null],
    ["   ", null],
    ["mercado", "mercado"],
    ["  mercado  ", "mercado"],
  ])("maps %j to %j", (input, expected) => {
    expect(searchQuery(input)).toBe(expected);
  });
});

describe("searchUrl amount queries", () => {
  it.each(["4350", "4.350", "4350,00"])("passes %s to q unchanged", (q) => {
    const url = new URL(searchUrl(q), "http://localhost");
    expect(url.searchParams.get("q")).toBe(q);
    expect(url.pathname.endsWith("/cashflow/search")).toBe(true);
  });

  it("encodes the query in the URL", () => {
    expect(searchUrl("4350,00 & co")).toContain("q=4350%2C00+%26+co");
  });

  it("sends the page and page size when given", () => {
    const url = new URL(searchUrl("mercado", 2, 100), "http://localhost");
    expect(url.searchParams.get("page")).toBe("2");
    expect(url.searchParams.get("page_size")).toBe("100");
  });
});

describe("titleWords", () => {
  it.each([
    ["own_transfer", "Own Transfer"],
    ["investment_income", "Investment Income"],
    ["Groceries", "Groceries"],
    ["", ""],
  ])("maps %j to %j", (input, expected) => {
    expect(titleWords(input)).toBe(expected);
  });
});

describe("howItCounts", () => {
  it("names a committed row apart from a not-counted-yet row", () => {
    const committed = howItCounts(transaction({ bucket: BUCKET.COMMITTED, category: "Rent" }));
    const pending = howItCounts(transaction({ bucket: BUCKET.NOT_COUNTED_YET, category: "" }));
    expect(committed).toBe(`${SEARCH_LABEL.COMMITTED} · Rent`);
    expect(pending).toBe(SEARCH_LABEL.NOT_COUNTED_YET);
    expect(committed).not.toBe(pending);
  });

  it.each([
    [transaction({ bucket: BUCKET.SPENDING, category: "Groceries" }), "Spending · Groceries"],
    [transaction({ bucket: BUCKET.MOVE, category: "", sub: "own_transfer" }), "Move · Own Transfer"],
    [transaction({ bucket: BUCKET.INVESTMENT_INCOME, category: "Dividends", sub: "investment_tax" }), "Investment Income · Dividends · Investment Tax"],
  ])("builds the label for %#", (item, expected) => {
    expect(howItCounts(item)).toBe(expected);
  });
});

describe("searchRowView", () => {
  it("shows the cash effect as signed, with the effective date when set", () => {
    const row = searchRowView(transaction({ cents: -12345, effective_date: "2026-03-10" }));
    expect(row.date).toBe("2026-03-10");
    expect(row.amountText).toBe(searchRowView(transaction({ cents: -12345 })).amountText);
    expect(row.amountText).toContain("-");
  });

  it("falls back to the transaction date", () => {
    expect(searchRowView(transaction()).date).toBe("2026-03-04");
  });

  it("tags an override and a refund", () => {
    const row = searchRowView(transaction({ cents: 500, override: { category: "", month_offset: null, kind: null, reviewed: null } }));
    expect(row.tags).toEqual(["overridden", "refund"]);
  });

  it("has no tags for a plain row", () => {
    expect(searchRowView(transaction()).tags).toEqual([]);
  });
});
