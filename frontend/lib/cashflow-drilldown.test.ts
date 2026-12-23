import { describe, expect, it } from "vitest";
import { DRILLDOWN_LABEL, drilldownHeader, drilldownRow, hasMore, moreText, rowTags } from "./cashflow-drilldown";
import { ACCOUNT_TYPE, BUCKET, OVERRIDE_KIND, TRANSACTION_STATUS, TRANSACTION_SUB, type CashflowTransaction } from "./cashflow-types";

function transaction(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "tx-1",
    account_id: "acc-1",
    account: "Card",
    account_type: ACCOUNT_TYPE.CREDIT,
    date: "2026-11-03",
    description: "Market",
    cents: 1234,
    bucket: BUCKET.SPENDING,
    natural_kind: OVERRIDE_KIND.SPENDING,
    sub: TRANSACTION_SUB.NONE,
    category: "Food",
    review_reason: "",
    effective_month: "2026-11",
    effective_date: "2026-11-03",
    status: TRANSACTION_STATUS.POSTED,
    override: null,
    ...overrides,
  };
}

describe("drilldownHeader", () => {
  it.each([
    { name: "with average", averageCents: 50000, averageText: "R$ 500" },
    { name: "without average", averageCents: null, averageText: "—" },
  ])("formats figures $name", ({ averageCents, averageText }) => {
    const header = drilldownHeader({ category: "Food", month: "2026-11", monthTotalCents: 123456, averageCents });
    expect(header).toEqual({
      category: "Food",
      monthLabel: "November 2026",
      monthTotalLabel: DRILLDOWN_LABEL.MONTH_TOTAL,
      monthTotalText: "R$ 1.235",
      averageLabel: DRILLDOWN_LABEL.SIX_MONTH_AVERAGE,
      averageText,
    });
  });
});

describe("rowTags", () => {
  it.each([
    { name: "plain spending", item: transaction(), tags: [] },
    { name: "overridden", item: transaction({ override: { category: "Food", month_offset: null, kind: null, reviewed: true } }), tags: ["overridden"] },
    { name: "refund", item: transaction({ cents: -500 }), tags: ["refund"] },
    {
      name: "overridden refund",
      item: transaction({ cents: -500, override: { category: "", month_offset: 1, kind: OVERRIDE_KIND.SPENDING, reviewed: null } }),
      tags: ["overridden", "refund"],
    },
  ])("tags $name", ({ item, tags }) => {
    expect(rowTags(item)).toEqual(tags);
  });
});

describe("drilldownRow", () => {
  it("uses the effective date and formats the amount", () => {
    const row = drilldownRow(transaction({ date: "2026-10-30", effective_date: "2026-11-01", cents: -1234 }));
    expect(row).toMatchObject({ id: "tx-1", date: "2026-11-01", account: "Card", description: "Market", amountText: "-R$ 12", tags: ["refund"] });
  });

  it("falls back to the posted date when no effective date is set", () => {
    expect(drilldownRow(transaction({ effective_date: "" })).date).toBe("2026-11-03");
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
