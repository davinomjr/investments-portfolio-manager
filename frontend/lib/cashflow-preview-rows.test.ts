import { describe, expect, it } from "vitest";
import { rulesPreviewUrl } from "./cashflow-client";
import {
  PREVIEW_MORE_FAILED,
  hasMoreRows,
  initialPreviewRows,
  monthFigures,
  nextPreviewPage,
  outcomeText,
  reducePreviewRows,
  type PreviewRowsState,
} from "./cashflow-preview-rows";
import type { CashflowRulePreviewMonth, CashflowRulePreviewOutcome, CashflowRulePreviewRow, CashflowRulePreviewRows } from "./cashflow-types";

function row(id: string, date = "2026-11-03"): CashflowRulePreviewRow {
  const outcome: CashflowRulePreviewOutcome = { bucket: "spending", category: "Fake Groceries", month: "2026-11" };
  return {
    id,
    date,
    description: `FAKE MERCHANT ${id}`,
    manual_edit: false,
    changed: true,
    before: { bucket: "move", category: "", month: "2026-11" },
    after: outcome,
  };
}

function rows(items: CashflowRulePreviewRow[], total: number, page = 1, pageSize = 2): CashflowRulePreviewRows {
  return { page, page_size: pageSize, total, items };
}

function month(overrides: Partial<CashflowRulePreviewMonth> = {}): CashflowRulePreviewMonth {
  return {
    month: "2026-11",
    spending_before_cents: 10000,
    spending_after_cents: 12500,
    invested_before_cents: 0,
    invested_after_cents: 0,
    into_liquidity_before_cents: 0,
    into_liquidity_after_cents: 0,
    ...overrides,
  };
}

describe("outcomeText", () => {
  it.each([
    [{ bucket: "spending", category: "Fake Groceries", month: "2026-11" }, "Spending · Fake Groceries · November 2026"],
    [{ bucket: "move", category: "", month: "2026-01" }, "Move · January 2026"],
    [{ bucket: "investment_income", category: "", month: "2026-02" }, "Investment Income · February 2026"],
    [{ bucket: "not_counted_yet", category: "", month: "2026-03" }, "Not Counted Yet · March 2026"],
    [{ bucket: "future_bucket", category: "", month: "2026-03" }, "future_bucket · March 2026"],
  ])("reads %j as %s", (outcome, expected) => {
    expect(outcomeText(outcome as CashflowRulePreviewOutcome)).toBe(expected);
  });
});

describe("monthFigures", () => {
  it("shows only spending when Invested and Into Liquidity do not move", () => {
    expect(monthFigures(month())).toEqual([{ label: "Spending", before: 10000, after: 12500 }]);
  });

  it("adds Invested and Into Liquidity only where they change", () => {
    const figures = monthFigures(month({ invested_after_cents: 5000, into_liquidity_before_cents: 900, into_liquidity_after_cents: 0 }));
    expect(figures.map((figure) => figure.label)).toEqual(["Spending", "Invested", "Into Liquidity"]);
    expect(figures[1]).toEqual({ label: "Invested", before: 0, after: 5000 });
    expect(figures[2]).toEqual({ label: "Into Liquidity", before: 900, after: 0 });
  });
});

describe("preview rows state", () => {
  const summary = rows([row("fake-1"), row("fake-2")], 5);

  it("starts from the summary's first page", () => {
    const state = initialPreviewRows("k1", summary);
    expect(state.items.map((item) => item.id)).toEqual(["fake-1", "fake-2"]);
    expect(state.page).toBe(1);
    expect(state.pageSize).toBe(2);
    expect(hasMoreRows(state)).toBe(true);
    expect(nextPreviewPage(state)).toBe(2);
  });

  it("appends the next page for the same key", () => {
    let state = initialPreviewRows("k1", summary);
    state = reducePreviewRows(state, { type: "start", key: "k1" });
    expect(state.loading).toBe(true);
    state = reducePreviewRows(state, { type: "page", key: "k1", page: 2, items: [row("fake-3"), row("fake-4")], total: 5 });
    expect(state.items.map((item) => item.id)).toEqual(["fake-1", "fake-2", "fake-3", "fake-4"]);
    expect(state.page).toBe(2);
    expect(state.loading).toBe(false);
  });

  it("drops a page answered for an older key", () => {
    const state = initialPreviewRows("k2", summary);
    const next = reducePreviewRows(state, { type: "page", key: "k1", page: 2, items: [row("stale-1")], total: 5 });
    expect(next).toBe(state);
  });

  it("drops a failure answered for an older key", () => {
    const state = initialPreviewRows("k2", summary);
    expect(reducePreviewRows(state, { type: "failed", key: "k1" })).toBe(state);
  });

  it("ignores a page that is not the next one", () => {
    const state = reducePreviewRows(initialPreviewRows("k1", summary), { type: "start", key: "k1" });
    const next = reducePreviewRows(state, { type: "page", key: "k1", page: 3, items: [row("fake-9")], total: 5 });
    expect(next.items).toHaveLength(2);
    expect(next.loading).toBe(false);
  });

  it("shows a fixed failure text and keeps the rows already listed", () => {
    const state = reducePreviewRows(initialPreviewRows("k1", summary), { type: "start", key: "k1" });
    const next = reducePreviewRows(state, { type: "failed", key: "k1" }) as PreviewRowsState;
    expect(next.error).toBe(PREVIEW_MORE_FAILED);
    expect(next.items).toHaveLength(2);
    expect(hasMoreRows(next)).toBe(true);
  });

  it("stops offering Show More once every row is listed", () => {
    const state = reducePreviewRows(initialPreviewRows("k1", rows([row("fake-1")], 1)), { type: "start", key: "k1" });
    expect(hasMoreRows(state)).toBe(false);
  });
});

describe("preview page URL", () => {
  it("carries the page and page size in the query and never the match text", () => {
    expect(rulesPreviewUrl(2, 20)).toMatch(/\/cashflow\/rules\/preview\?page=2&page_size=20$/);
    expect(rulesPreviewUrl()).toMatch(/\/cashflow\/rules\/preview$/);
  });
});
