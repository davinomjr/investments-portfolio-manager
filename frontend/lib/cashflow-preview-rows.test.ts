import { describe, expect, it } from "vitest";
import { rulesPreviewUrl } from "./cashflow-client";
import {
  PREVIEW_MORE_FAILED,
  hasMoreRows,
  initialPreviewRows,
  monthFigures,
  nextPreviewPage,
  outcomeText,
  pageOutcome,
  previewAnswerId,
  reducePreviewRows,
  shouldApplyMoreAnswer,
  type PreviewRowsState,
} from "./cashflow-preview-rows";
import { BUCKET, type CashflowRulePreviewMonth, type CashflowRulePreviewOutcome, type CashflowRulePreviewRow, type CashflowRulePreviewRows } from "./cashflow-types";

function row(id: string): CashflowRulePreviewRow {
  const outcome: CashflowRulePreviewOutcome = { bucket: BUCKET.SPENDING, sub: "", category: "Fake Groceries", month: "2026-11" };
  return {
    id,
    date: "2026-11-03",
    description: `FAKE MERCHANT ${id}`,
    manual_edit: false,
    changed: true,
    before: { bucket: BUCKET.MOVE, sub: "own_transfer", category: "", month: "2026-11" },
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
    [{ bucket: BUCKET.SPENDING, sub: "", category: "Fake Groceries", month: "2026-11" }, "Spending · Fake Groceries · November 2026"],
    [{ bucket: BUCKET.MOVE, sub: "own_transfer", category: "", month: "2026-01" }, "Move · Own Transfer · January 2026"],
    [{ bucket: BUCKET.MOVE, sub: "investment_in", category: "", month: "2026-01" }, "Move · Investment In · January 2026"],
    [{ bucket: BUCKET.INVESTMENT_INCOME, sub: "", category: "", month: "2026-02" }, "Investment Income · February 2026"],
    [{ bucket: BUCKET.NOT_COUNTED_YET, sub: "", category: "", month: "2026-03" }, "Not counted yet · March 2026"],
    [{ bucket: BUCKET.COMMITTED, sub: "", category: "", month: "2026-03" }, "Committed · March 2026"],
  ])("reads %j as %s", (outcome, expected) => {
    expect(outcomeText(outcome as CashflowRulePreviewOutcome)).toBe(expected);
  });

  it("tells two moves in the same bucket apart by their sub", () => {
    const own: CashflowRulePreviewOutcome = { bucket: BUCKET.MOVE, sub: "own_transfer", category: "", month: "2026-05" };
    const invest: CashflowRulePreviewOutcome = { bucket: BUCKET.MOVE, sub: "investment_in", category: "", month: "2026-05" };
    expect(outcomeText(own)).not.toBe(outcomeText(invest));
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

describe("previewAnswerId", () => {
  it("differs for two accepted answers of the same draft", () => {
    expect(previewAnswerId("k1", 1)).not.toBe(previewAnswerId("k1", 2));
    expect(previewAnswerId("k1", 2)).not.toBe(previewAnswerId("k2", 2));
  });
});

describe("preview rows state", () => {
  const summary = rows([row("fake-1"), row("fake-2")], 5);

  it("starts from the summary's first page", () => {
    const state = initialPreviewRows("a1", summary);
    expect(state.items.map((item) => item.id)).toEqual(["fake-1", "fake-2"]);
    expect(state.page).toBe(1);
    expect(state.pageSize).toBe(2);
    expect(hasMoreRows(state)).toBe(true);
    expect(nextPreviewPage(state)).toBe(2);
  });

  it("appends the next page for the same answer", () => {
    let state = initialPreviewRows("a1", summary);
    state = reducePreviewRows(state, { type: "start", answerId: "a1" });
    expect(state.loading).toBe(true);
    state = reducePreviewRows(state, { type: "page", answerId: "a1", page: 2, items: [row("fake-3"), row("fake-4")] });
    expect(state.items.map((item) => item.id)).toEqual(["fake-1", "fake-2", "fake-3", "fake-4"]);
    expect(state.page).toBe(2);
    expect(state.loading).toBe(false);
  });

  it("drops duplicate ids when appending", () => {
    const state = initialPreviewRows("a1", summary);
    const next = reducePreviewRows(state, { type: "page", answerId: "a1", page: 2, items: [row("fake-2"), row("fake-3")] });
    expect(next.items.map((item) => item.id)).toEqual(["fake-1", "fake-2", "fake-3"]);
  });

  it("drops a page answered for another answer, even of the same draft", () => {
    const state = initialPreviewRows("a2", summary);
    expect(reducePreviewRows(state, { type: "page", answerId: "a1", page: 2, items: [row("stale-1")] })).toBe(state);
    expect(reducePreviewRows(state, { type: "failed", answerId: "a1" })).toBe(state);
  });

  it("ignores a page that is not the next one", () => {
    const state = reducePreviewRows(initialPreviewRows("a1", summary), { type: "start", answerId: "a1" });
    const next = reducePreviewRows(state, { type: "page", answerId: "a1", page: 3, items: [row("fake-9")] });
    expect(next.items).toHaveLength(2);
    expect(next.loading).toBe(false);
  });

  it("shows a fixed failure text and keeps the rows already listed", () => {
    const state = reducePreviewRows(initialPreviewRows("a1", summary), { type: "start", answerId: "a1" });
    const next = reducePreviewRows(state, { type: "failed", answerId: "a1" }) as PreviewRowsState;
    expect(next.error).toBe(PREVIEW_MORE_FAILED);
    expect(next.items).toHaveLength(2);
    expect(hasMoreRows(next)).toBe(true);
  });

  it("stops offering Show More once every row is listed", () => {
    const state = reducePreviewRows(initialPreviewRows("a1", rows([row("fake-1")], 1)), { type: "start", answerId: "a1" });
    expect(hasMoreRows(state)).toBe(false);
  });

  it("reruns the preview when a page's total differs from the list's", () => {
    const state = initialPreviewRows("a1", summary);
    expect(pageOutcome(state, 5)).toBe("append");
    expect(pageOutcome(state, 6)).toBe("rerun");
  });
});

describe("preview page URL", () => {
  it("carries the page and page size in the query and never the match text", () => {
    expect(rulesPreviewUrl(2, 20)).toMatch(/\/cashflow\/rules\/preview\?page=2&page_size=20$/);
    expect(rulesPreviewUrl()).toMatch(/\/cashflow\/rules\/preview$/);
  });
});

describe("shouldApplyMoreAnswer", () => {
  it.each([
    [true, "a#1", "a#1", true],
    [false, "a#1", "a#1", false],
    [true, "a#2", "a#1", false],
    [false, "a#2", "a#1", false],
  ])("mounted %s, current %j, request %j applies %s", (mounted, current, request, expected) => {
    expect(shouldApplyMoreAnswer(mounted, current, request)).toBe(expected);
  });
});
