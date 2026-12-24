import { describe, expect, it } from "vitest";
import {
  REVIEW_LABEL,
  REVIEW_REASON_LABEL,
  REVIEW_TAB_ALL,
  reviewPillText,
  reviewReasonFor,
  reviewRowView,
  focusPendingOnStart,
  mergeReviewItems,
  isStillCurrent,
  reloadPages,
  shouldRestoreTabFocus,
  reviewTabs,
} from "./cashflow-review";
import { moreText } from "./cashflow-drilldown";
import {
  ACCOUNT_TYPE,
  BUCKET,
  OVERRIDE_KIND,
  REVIEW_REASON,
  TRANSACTION_STATUS,
  TRANSACTION_SUB,
  type CashflowReviewItem,
  type Review,
} from "./cashflow-types";

function item(overrides: Partial<CashflowReviewItem> = {}): CashflowReviewItem {
  return {
    id: "tx-1",
    account_id: "acc-1",
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    account: "Checking",
    account_type: ACCOUNT_TYPE.BANK,
    date: "2026-03-02",
    description: "PIX to a friend",
    cents: -12_345,
    bucket: BUCKET.SPENDING,
    natural_kind: OVERRIDE_KIND.SPENDING,
    sub: TRANSACTION_SUB.NONE,
    category: "",
    review_reason: REVIEW_REASON.BANK_TRANSFERS,
    effective_month: "2026-03",
    effective_date: "2026-03-02",
    status: TRANSACTION_STATUS.POSTED,
    override: null,
    reason: REVIEW_REASON.BANK_TRANSFERS,
    ...overrides,
  };
}

const REVIEW: Review = {
  total: 7,
  by_reason: {
    bank_transfers: 3,
    uncategorized: 2,
    exchange: 1,
    own_account_elsewhere: 1,
  },
};

describe("reviewTabs", () => {
  it("lists All with the total first, then each reason with its count", () => {
    expect(reviewTabs(REVIEW)).toEqual([
      { tab: REVIEW_TAB_ALL, label: REVIEW_LABEL.ALL, count: 7 },
      { tab: "bank_transfers", label: "Bank Transfers", count: 3 },
      { tab: "uncategorized", label: "Uncategorized", count: 2 },
      { tab: "exchange", label: "Exchange", count: 1 },
      { tab: "own_account_elsewhere", label: "Own Account Elsewhere", count: 1 },
    ]);
  });

  it("reads a reason missing from the counts as zero", () => {
    const tabs = reviewTabs({ total: 0, by_reason: {} as Review["by_reason"] });
    expect(tabs.map((t) => t.count)).toEqual([0, 0, 0, 0, 0]);
  });
});

describe("reviewTabs for a dollar row without a rate", () => {
  it("lists the exchange rate tab only while the counts carry it", () => {
    const withRow = reviewTabs({ total: 1, by_reason: { [REVIEW_REASON.EXCHANGE_RATE_MISSING]: 1 } });
    const tab = withRow.find((t) => t.tab === REVIEW_REASON.EXCHANGE_RATE_MISSING);
    expect(tab?.label).toBe("Exchange Rate Missing");
    expect(tab?.count).toBe(1);
    expect(reviewTabs({ total: 0, by_reason: {} }).find((t) => t.tab === REVIEW_REASON.EXCHANGE_RATE_MISSING)).toBeUndefined();
  });
});

describe("reviewReasonFor", () => {
  it("omits the reason for the All tab and passes a reason through", () => {
    expect(reviewReasonFor(REVIEW_TAB_ALL)).toBeUndefined();
    expect(reviewReasonFor("exchange")).toBe("exchange");
  });
});

describe("reviewPillText", () => {
  it("shows the count with the suffix, and nothing when the queue is empty", () => {
    expect(reviewPillText(7)).toBe("7 to review");
    expect(reviewPillText(1)).toBe("1 to review");
    expect(reviewPillText(0)).toBeNull();
  });
});

describe("reviewRowView", () => {
  it("keeps the signed cash effect: money out is negative, money in is positive", () => {
    expect(reviewRowView(item({ cents: -12_345 })).amountText).toBe("-R$ 123");
    expect(reviewRowView(item({ cents: 50_000 })).amountText).toBe("R$ 500");
  });

  it("uses the effective date and the reason label", () => {
    const view = reviewRowView(item({ effective_date: "", date: "2026-02-28", reason: REVIEW_REASON.EXCHANGE }));
    expect(view.date).toBe("2026-02-28");
    expect(view.reasonLabel).toBe(REVIEW_REASON_LABEL.exchange);
  });
});

describe("reviewRowView with differing dates", () => {
  it("shows the effective date, not the posted date, when they differ", () => {
    const view = reviewRowView(item({ date: "2026-03-02", effective_date: "2026-03-05" }));
    expect(view.date).toBe("2026-03-05");
  });
});

describe("mergeReviewItems", () => {
  it("appends new ids and keeps the first copy of a repeated id", () => {
    const existing = [{ id: "a", text: "first" }, { id: "b", text: "first" }];
    const incoming = [{ id: "b", text: "second" }, { id: "c", text: "second" }];
    expect(mergeReviewItems(existing, incoming)).toEqual([
      { id: "a", text: "first" },
      { id: "b", text: "first" },
      { id: "c", text: "second" },
    ]);
  });

  it("does not change the existing list", () => {
    const existing = [{ id: "a" }];
    mergeReviewItems(existing, [{ id: "a" }, { id: "b" }]);
    expect(existing).toEqual([{ id: "a" }]);
  });

  it("returns the incoming items when nothing is loaded yet", () => {
    expect(mergeReviewItems([], [{ id: "x" }])).toEqual([{ id: "x" }]);
  });
});

describe("isStillCurrent", () => {
  it.each([
    { name: "same generation, reply merges", started: 3, current: 3, want: true },
    { name: "a reload bumped it, reply is dropped", started: 3, current: 4, want: false },
    { name: "a filter change bumped it twice, reply is dropped", started: 3, current: 5, want: false },
  ])("$name", ({ started, current, want }) => {
    expect(isStillCurrent(started, current)).toBe(want);
  });
});

describe("reloadPages", () => {
  it("reloads page 1 before anything is loaded, and every loaded page after", () => {
    expect(reloadPages(0)).toEqual([1]);
    expect(reloadPages(1)).toEqual([1]);
    expect(reloadPages(3)).toEqual([1, 2, 3]);
  });
});

describe("tab focus decision", () => {
  it("marks focus pending when a reload starts inside the queue, and never clears it on a later start", () => {
    expect(focusPendingOnStart(false, true)).toBe(true);
    expect(focusPendingOnStart(false, false)).toBe(false);
    expect(focusPendingOnStart(true, false)).toBe(true);
    expect(focusPendingOnStart(true, true)).toBe(true);
  });

  it("restores focus to the tab only when a settled reload was pending and focus is lost", () => {
    expect(shouldRestoreTabFocus(true, true)).toBe(true);
    expect(shouldRestoreTabFocus(true, false)).toBe(false);
    expect(shouldRestoreTabFocus(false, true)).toBe(false);
    expect(shouldRestoreTabFocus(false, false)).toBe(false);
  });
});

describe("review queue text", () => {
  it("keeps the empty and loading copy and pages with the drill-down helper", () => {
    expect(REVIEW_LABEL.EMPTY).toBe("Nothing to review");
    expect(moreText(250, 100)).toBe("+ 150 more");
    expect(moreText(100, 100)).toBeNull();
  });
});

describe("reviewRowView tags", () => {
  it("shows the overridden and rule tags, not refund", () => {
    const view = reviewRowView(item({ cents: 500, rule_id: "bill_debit", rule_match: "FAKE BILL TEXT", override: { category: "", month_offset: null, kind: null, reviewed: null } }));
    expect(view.tags).toEqual(["overridden", "rule FAKE BILL TEXT"]);
  });

  it("has no tags for a plain row", () => {
    expect(reviewRowView(item({ rule_id: null })).tags).toEqual([]);
  });
});
