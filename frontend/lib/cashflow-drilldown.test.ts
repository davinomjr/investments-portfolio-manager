import { describe, expect, it } from "vitest";
import {
  DRILLDOWN_LABEL,
  averageLabel,
  drilldownHeader,
  drilldownRow,
  hasMore,
  moreText,
  rowSpendingCents,
  rowTags,
  type DrilldownTarget,
  type DrilldownTotals,
} from "./cashflow-drilldown";
import { ACCOUNT_TYPE, BUCKET, OVERRIDE_KIND, TRANSACTION_STATUS, TRANSACTION_SUB, type CashflowTransaction } from "./cashflow-types";

// Fixtures use the API sign: a purchase is negative, a refund positive.
function transaction(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "tx-1",
    account_id: "acc-1",
    account: "Card",
    account_type: ACCOUNT_TYPE.CREDIT,
    date: "2026-11-03",
    description: "Market",
    cents: -1234,
    bucket: BUCKET.SPENDING,
    natural_kind: OVERRIDE_KIND.SPENDING,
    sub: TRANSACTION_SUB.NONE,
    category: "Food",
    review_reason: "",
    effective_month: "2026-11",
    effective_date: "2026-11-03",
    status: TRANSACTION_STATUS.POSTED,
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    ...overrides,
  };
}

function target(overrides: Partial<DrilldownTarget> = {}): DrilldownTarget {
  return { category: "Food", month: "2026-11", ...overrides };
}

function totals(overrides: Partial<DrilldownTotals> = {}): DrilldownTotals {
  return { monthTotalCents: 123456, averageCents: 50000, monthsUsed: 6, ...overrides };
}

describe("drilldownHeader", () => {
  it.each([
    { name: "with average", averageCents: 50000, averageText: "R$ 500" },
    { name: "without average", averageCents: null, averageText: "—" },
  ])("formats figures $name", ({ averageCents, averageText }) => {
    const header = drilldownHeader(target(), totals({ averageCents }));
    expect(header).toEqual({
      category: "Food",
      monthLabel: "November 2026",
      monthTotalLabel: DRILLDOWN_LABEL.MONTH_TOTAL,
      monthTotalText: "R$ 1.235",
      averageLabel: averageLabel(6),
      averageText,
    });
  });
});

describe("drilldownHeader total label", () => {
  it.each([
    { name: "whole month", throughDay: undefined, label: DRILLDOWN_LABEL.MONTH_TOTAL },
    { name: "cut at day 21", throughDay: 21, label: "So far, through day 21" },
  ])("labels a $name total", ({ throughDay, label }) => {
    expect(drilldownHeader(target({ throughDay }), totals()).monthTotalLabel).toBe(label);
  });
});

describe("averageLabel", () => {
  it.each([
    { monthsUsed: 0, label: DRILLDOWN_LABEL.NO_AVERAGE },
    { monthsUsed: 1, label: DRILLDOWN_LABEL.ONE_MONTH_AVERAGE },
    { monthsUsed: 3, label: "Average of the last 3 full months" },
    { monthsUsed: 6, label: "Average of the last 6 full months" },
  ])("says $monthsUsed months used", ({ monthsUsed, label }) => {
    expect(averageLabel(monthsUsed)).toBe(label);
  });
});

describe("rowTags", () => {
  it.each([
    { name: "plain purchase", item: transaction(), tags: [] },
    {
      name: "overridden",
      item: transaction({ override: { category: "Food", month_offset: null, kind: null, reviewed: true } }),
      tags: ["overridden"],
    },
    { name: "refund", item: transaction({ cents: 500 }), tags: ["refund"] },
    {
      name: "overridden refund",
      item: transaction({ cents: 500, override: { category: "", month_offset: 1, kind: OVERRIDE_KIND.SPENDING, reviewed: null } }),
      tags: ["overridden", "refund"],
    },
  ])("tags $name", ({ item, tags }) => {
    expect(rowTags(item)).toEqual(tags);
  });
});

describe("drilldownRow", () => {
  it("uses the effective date and shows a purchase as a positive spending amount", () => {
    const row = drilldownRow(transaction({ date: "2026-10-30", effective_date: "2026-11-01", cents: -1234 }));
    expect(row).toMatchObject({ id: "tx-1", date: "2026-11-01", account: "Card", description: "Market", amountText: "R$ 12", tags: [] });
  });

  it("shows a refund as a negative spending amount with its tag", () => {
    const row = drilldownRow(transaction({ cents: 1234 }));
    expect(row).toMatchObject({ amountText: "-R$ 12", tags: ["refund"] });
  });

  it("falls back to the posted date when no effective date is set", () => {
    expect(drilldownRow(transaction({ effective_date: "" })).date).toBe("2026-11-03");
  });
});

// The rows of one list, with each row's spending amount, must add up to the header total.
describe("drilldown rows against the header total", () => {
  it.each([
    { name: "purchases only", cents: [-3000, -1500, -200], total: 4700 },
    { name: "purchases and a refund", cents: [-3000, 500, -200], total: 2700 },
    { name: "refund larger than spending", cents: [-100, 900], total: -800 },
    { name: "empty list", cents: [], total: 0 },
  ])("sums to the total for $name", ({ cents, total }) => {
    const items = cents.map((value, index) => transaction({ id: `tx-${index}`, cents: value }));
    const sum = items.reduce((acc, item) => acc + rowSpendingCents(item), 0);
    expect(sum).toBe(total);
  });
});

describe("moreText", () => {
  it.each([
    { total: 250, loaded: 100, text: "+ 150 more" },
    { total: 101, loaded: 100, text: "+ 1 more" },
    { total: 100, loaded: 100, text: null },
    { total: 0, loaded: 0, text: null },
    { total: 50, loaded: 100, text: null },
  ])("total $total loaded $loaded", ({ total, loaded, text }) => {
    expect(moreText(total, loaded)).toBe(text);
    expect(hasMore(total, loaded)).toBe(text !== null);
  });
});
