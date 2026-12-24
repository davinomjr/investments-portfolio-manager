import { describe, expect, it } from "vitest";
import { DRILLDOWN_LABEL } from "./cashflow-drilldown";
import { NO_VALUE, formatBrl } from "./cashflow-format";
import {
  INCOME_CATEGORY,
  INCOME_LABEL,
  OTHER_GROUP_KEY,
  collectAllPages,
  incomeListFilter,
  incomePanelGroups,
  incomePanelTitle,
  incomeRow,
  incomeSourceGroups,
  incomeTotalsOf,
  reviewIncomeTotals,
  isOtherCategory,
  otherCategoriesShown,
} from "./cashflow-income";
import { BUCKET, DELTA_FLAG, TRANSACTION_STATUS, type Card, type CashflowTransaction, type ThisMonth } from "./cashflow-types";

const MONTH = "2026-12";

function card(currentCents: number): Card {
  return { current_cents: currentCents, usual_cents: null, delta: { flag: DELTA_FLAG.NONE, is_new: false, pct: null } };
}

function thisMonth(overrides: Partial<ThisMonth> = {}): ThisMonth {
  return {
    day: 21,
    month: MONTH,
    months_used: 3,
    income: card(1183500),
    spending: card(300000),
    surplus: card(883500),
    invested_net: card(0),
    categories: [],
    salary_cents: 900000,
    rsu_cents: 270000,
    other_income_cents: 7000,
    ...overrides,
  };
}

function txn(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "tx-1",
    account_id: "acc-1",
    account: "Bank",
    account_type: "BANK",
    date: "2026-12-05",
    description: "salary deposit",
    cents: 500000,
    bucket: BUCKET.INCOME,
    natural_kind: "income",
    sub: "",
    category: INCOME_CATEGORY.SALARY,
    review_reason: "",
    effective_month: MONTH,
    effective_date: "2026-12-05",
    status: TRANSACTION_STATUS.POSTED,
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    ...overrides,
  } as CashflowTransaction;
}

describe("incomeListFilter", () => {
  it("sets the income bucket, the stored category and the day cut", () => {
    expect(incomeListFilter({ month: MONTH, throughDay: 21 }, INCOME_CATEGORY.OTHER_INCOME)).toStrictEqual({
      month: MONTH,
      bucket: BUCKET.INCOME,
      category: "Other income",
      throughDay: 21,
    });
  });

  it("leaves the day cut out of a full month", () => {
    expect(incomeListFilter({ month: "2026-11" }, INCOME_CATEGORY.RSU)).toStrictEqual({
      month: "2026-11",
      bucket: BUCKET.INCOME,
      category: "RSU",
    });
  });

  it("has no category for the list of every income row", () => {
    expect(incomeListFilter({ month: MONTH, throughDay: 21 })).toStrictEqual({
      month: MONTH,
      bucket: BUCKET.INCOME,
      throughDay: 21,
    });
  });
});

describe("incomeTotalsOf", () => {
  it("takes the figure and the three sources from the summary, and the rest is other categories", () => {
    expect(incomeTotalsOf(thisMonth())).toStrictEqual({
      figureCents: 1183500,
      salaryCents: 900000,
      rsuCents: 270000,
      otherIncomeCents: 7000,
      otherCategoriesCents: 6500,
    });
  });

  it("is null when the API omits the source totals", () => {
    expect(incomeTotalsOf(thisMonth({ salary_cents: undefined }))).toBeNull();
  });

  it("gives a negative other-categories total when the groups exceed the figure", () => {
    expect(incomeTotalsOf(thisMonth({ income: card(100) }))?.otherCategoriesCents).toBe(100 - 900000 - 270000 - 7000);
  });
});

describe("incomeSourceGroups", () => {
  it("lists Salary, RSU and Other Income in order with their stored categories", () => {
    const totals = incomeTotalsOf(thisMonth());
    if (totals === null) throw new Error("totals missing");
    expect(incomeSourceGroups(totals)).toStrictEqual([
      { label: INCOME_LABEL.SALARY, category: "Salary", cents: 900000 },
      { label: INCOME_LABEL.RSU, category: "RSU", cents: 270000 },
      { label: INCOME_LABEL.OTHER_INCOME, category: "Other income", cents: 7000 },
    ]);
  });
});

describe("isOtherCategory", () => {
  it.each([
    ["Salary", false],
    ["RSU", false],
    ["Other income", false],
    ["Old category", true],
    ["Leisure", true],
    ["", true],
  ])("category %j is other: %s", (category, want) => {
    expect(isOtherCategory(txn({ category }))).toBe(want);
  });
});

describe("otherCategoriesShown", () => {
  it.each([
    ["a non-zero total with no rows", 500, { items: [], status: "ready" }, true],
    ["rows that net to zero", 0, { items: [txn()], status: "ready" }, true],
    ["an empty ready group with zero total", 0, { items: [], status: "ready" }, false],
    ["a loading group with zero total", 0, { items: [], status: "loading" }, false],
    ["an error with zero total, so Retry is reachable", 0, { items: [], status: "error" }, true],
  ])("shows for %s: %s", (_name, cents, rows, want) => {
    expect(otherCategoriesShown(cents, rows)).toBe(want);
  });
});

describe("incomeRow", () => {
  it("keeps the income sign, so a reducing row is negative", () => {
    expect(incomeRow(txn({ cents: -2500 })).amountText).toBe(formatBrl(-2500));
    expect(incomeRow(txn({ cents: 500000 })).amountText).toBe(formatBrl(500000));
  });

  it("is never tagged as a refund", () => {
    expect(incomeRow(txn({ cents: 500000 })).tags).not.toContain(DRILLDOWN_LABEL.REFUND);
  });

  it("keeps the override and rule tags", () => {
    const row = incomeRow(txn({ override: { category: "Other income" } as CashflowTransaction["override"], rule_match: "fake fund" }));
    expect(row.tags).toEqual([DRILLDOWN_LABEL.OVERRIDDEN, `${DRILLDOWN_LABEL.RULE_PREFIX}fake fund`]);
  });

  it("shows plain text when the amount is missing", () => {
    expect(incomeRow(txn({ cents: null })).amountText).toBe(NO_VALUE);
  });

  it("uses the effective date", () => {
    expect(incomeRow(txn({ date: "2026-11-30", effective_date: "2026-12-01" })).date).toBe("2026-12-01");
  });
});

describe("incomePanelGroups", () => {
  const EMPTY = { items: [], status: "ready" };
  const ROWS = { items: [{ id: "x" }], status: "ready" };
  const totals = () => incomeTotalsOf(thisMonth())!;
  const labels = (groups: { label: string }[]) => groups.map((group) => group.label);
  const sum = (groups: { cents: number }[]) => groups.reduce((total, group) => total + group.cents, 0);

  it("lists the three sources in order, then Other Categories when it has a total", () => {
    const groups = incomePanelGroups(totals(), EMPTY);
    expect(labels(groups)).toStrictEqual([INCOME_LABEL.SALARY, INCOME_LABEL.RSU, INCOME_LABEL.OTHER_INCOME, INCOME_LABEL.OTHER_CATEGORIES]);
    expect(groups[3]).toStrictEqual({ key: OTHER_GROUP_KEY, label: INCOME_LABEL.OTHER_CATEGORIES, cents: 6500 });
  });

  it("keys the source groups by their stored category names", () => {
    expect(incomePanelGroups(totals(), EMPTY).slice(0, 3).map((group) => group.key)).toStrictEqual([
      INCOME_CATEGORY.SALARY,
      INCOME_CATEGORY.RSU,
      INCOME_CATEGORY.OTHER_INCOME,
    ]);
  });

  it("shows Other Categories with rows even when its total is zero", () => {
    const zero = { ...totals(), otherCategoriesCents: 0 };
    expect(labels(incomePanelGroups(zero, ROWS))).toContain(INCOME_LABEL.OTHER_CATEGORIES);
    expect(labels(incomePanelGroups(zero, EMPTY))).not.toContain(INCOME_LABEL.OTHER_CATEGORIES);
  });

  it("shows Other Categories on a load error so Retry stays reachable", () => {
    const zero = { ...totals(), otherCategoriesCents: 0 };
    expect(labels(incomePanelGroups(zero, { items: [], status: "error" }))).toContain(INCOME_LABEL.OTHER_CATEGORIES);
  });

  it("has groups that add up to the figure, with and without the fourth group", () => {
    const withFourth = totals();
    expect(sum(incomePanelGroups(withFourth, EMPTY))).toBe(withFourth.figureCents);
    const withoutFourth = { ...totals(), figureCents: 1177000, otherCategoriesCents: 0 };
    expect(sum(incomePanelGroups(withoutFourth, EMPTY))).toBe(withoutFourth.figureCents);
  });
});

describe("reviewIncomeTotals", () => {
  const LINES = { salary_cents: 500000, rsu_cents: 100000, other_income_cents: 20000, total_cents: 620000 };

  it("takes the total and the three lines of a full month, the rest is other categories", () => {
    expect(reviewIncomeTotals({ ...LINES, total_cents: 620500 })).toStrictEqual({
      figureCents: 620500,
      salaryCents: 500000,
      rsuCents: 100000,
      otherIncomeCents: 20000,
      otherCategoriesCents: 500,
    });
  });

  it("gives a negative other-categories total when the lines exceed the total", () => {
    expect(reviewIncomeTotals({ ...LINES, total_cents: 100 })?.otherCategoriesCents).toBe(100 - 500000 - 100000 - 20000);
  });

  it("is null when any line is missing, so the Total stays plain text", () => {
    for (const key of ["salary_cents", "rsu_cents", "other_income_cents", "total_cents"] as const) {
      expect(reviewIncomeTotals({ ...LINES, [key]: undefined } as unknown as typeof LINES), key).toBeNull();
    }
  });
});

describe("incomePanelTitle", () => {
  it("says so far for the current month and plain for a full month", () => {
    expect(incomePanelTitle({ month: MONTH, throughDay: 21 })).toBe(INCOME_LABEL.TITLE_SO_FAR);
    expect(incomePanelTitle({ month: "2026-11" })).toBe(INCOME_LABEL.TITLE);
  });
});

describe("past month scope", () => {
  it("has no day cut, so the filter holds the whole month and the title is plain", () => {
    expect(incomeListFilter({ month: "2026-11" }, INCOME_CATEGORY.RSU)).toStrictEqual({
      month: "2026-11",
      bucket: BUCKET.INCOME,
      category: INCOME_CATEGORY.RSU,
    });
    expect(incomePanelTitle({ month: "2026-11" })).toBe(INCOME_LABEL.TITLE);
  });
});

describe("collectAllPages", () => {
  it("reads every page in order, so a row on page 2 is found", async () => {
    const pages = [
      { items: [txn({ id: "a" }), txn({ id: "b" })], total: 3 },
      { items: [txn({ id: "c", category: "Old category" })], total: 3 },
    ];
    const seen: number[] = [];
    const all = await collectAllPages(async (page) => {
      seen.push(page);
      return pages[page - 1];
    });
    expect(seen).toEqual([1, 2]);
    expect(all.map((item) => item.id)).toEqual(["a", "b", "c"]);
    expect(all.filter(isOtherCategory).map((item) => item.id)).toEqual(["c"]);
  });

  it("stops on an empty page even when the total says more", async () => {
    const all = await collectAllPages(async () => ({ items: [], total: 5 }));
    expect(all).toEqual([]);
  });

  it("rejects when a page fails, so the list shows an error", async () => {
    await expect(
      collectAllPages(async (page) => {
        if (page === 2) throw new Error("boom");
        return { items: [txn()], total: 2 };
      }),
    ).rejects.toThrow("boom");
  });
});
