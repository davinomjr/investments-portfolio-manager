import { describe, expect, it } from "vitest";
import type { CashflowTransaction, OverrideCategories } from "./cashflow-types";
import { OVERRIDE_KIND } from "./cashflow-types";
import {
  NATURAL_KIND,
  REVIEW_ACTION,
  buildOverridePatch,
  categoryOptions,
  formFromRow,
  monthOffsetOptions,
  reviewActionFor,
  type OverrideForm,
} from "./cashflow-override";

const CATEGORIES: OverrideCategories = {
  spending: ["fake-spend-a", "fake-spend-b"],
  income: ["fake-income-a"],
};

function row(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "fake-tx-1",
    account_id: "fake-acc",
    account: "fake account",
    account_type: "BANK",
    date: "2026-03-14",
    description: "fake description",
    cents: -1000,
    bucket: "spending",
    sub: "",
    category: "fake-spend-a",
    review_reason: "",
    effective_month: "2026-03",
    effective_date: "2026-03-14",
    status: "posted",
    override: null,
    ...overrides,
  };
}

function formFor(r: CashflowTransaction, changes: Partial<OverrideForm> = {}): OverrideForm {
  return { ...formFromRow(r), ...changes };
}

describe("formFromRow", () => {
  it.each([
    ["no override", row(), { kind: NATURAL_KIND, category: "fake-spend-a", monthOffset: 0 }],
    [
      "stored override",
      row({ override: { category: "fake-income-a", month_offset: -1, kind: OVERRIDE_KIND.INCOME, reviewed: true } }),
      { kind: OVERRIDE_KIND.INCOME, category: "fake-spend-a", monthOffset: -1 },
    ],
  ])("starts from the row (%s)", (_name, r, want) => {
    expect(formFromRow(r)).toEqual(want);
  });
});

describe("categoryOptions", () => {
  it.each([
    [OVERRIDE_KIND.SPENDING, "income", CATEGORIES.spending],
    [OVERRIDE_KIND.INCOME, "spending", CATEGORIES.income],
    [OVERRIDE_KIND.MOVE, "spending", []],
    [OVERRIDE_KIND.INVESTMENT_INCOME, "income", []],
    [NATURAL_KIND, "spending", CATEGORIES.spending],
    [NATURAL_KIND, "income", CATEGORIES.income],
    [NATURAL_KIND, "committed", []],
  ])("kind %s on bucket %s", (kind, bucket, want) => {
    expect(categoryOptions(kind, bucket, CATEGORIES)).toEqual(want);
  });
});

describe("monthOffsetOptions", () => {
  it("labels -1, 0 and 1 with real month names from the row's month", () => {
    expect(monthOffsetOptions("2026-03-14")).toEqual([
      { offset: -1, label: "February 2026" },
      { offset: 0, label: "March 2026" },
      { offset: 1, label: "April 2026" },
    ]);
  });

  it("wraps across a year boundary", () => {
    expect(monthOffsetOptions("2026-01-05").map((o) => o.label)).toEqual([
      "December 2025",
      "January 2026",
      "February 2026",
    ]);
  });
});

describe("reviewActionFor", () => {
  it("offers Mark Reviewed on an unreviewed row and Mark Unreviewed on a reviewed one", () => {
    expect(reviewActionFor(row())).toBe(REVIEW_ACTION.MARK_REVIEWED);
    expect(reviewActionFor(row({ override: { category: "", month_offset: null, kind: null, reviewed: false } }))).toBe(
      REVIEW_ACTION.MARK_REVIEWED,
    );
    expect(reviewActionFor(row({ override: { category: "", month_offset: null, kind: null, reviewed: true } }))).toBe(
      REVIEW_ACTION.MARK_UNREVIEWED,
    );
  });
});

describe("buildOverridePatch", () => {
  it("sends an empty body when nothing changed on save", () => {
    const r = row();
    expect(buildOverridePatch(r, formFor(r), REVIEW_ACTION.SAVE)).toEqual({});
  });

  it("sends only the changed category, which marks reviewed on the server", () => {
    const r = row();
    expect(buildOverridePatch(r, formFor(r, { category: "fake-spend-b" }), REVIEW_ACTION.SAVE)).toEqual({
      category: "fake-spend-b",
    });
  });

  it("sends a kind change and nulls it back to natural", () => {
    const r = row({ override: { category: "fake-spend-a", month_offset: null, kind: OVERRIDE_KIND.MOVE, reviewed: true } });
    expect(buildOverridePatch(r, formFor(r, { kind: NATURAL_KIND }), REVIEW_ACTION.SAVE)).toEqual({ kind: null });
    expect(buildOverridePatch(row(), formFor(row(), { kind: OVERRIDE_KIND.INCOME }), REVIEW_ACTION.SAVE)).toEqual({
      kind: OVERRIDE_KIND.INCOME,
    });
  });

  it("sends a non-zero month offset and nulls it when moved back to 0", () => {
    const r = row();
    expect(buildOverridePatch(r, formFor(r, { monthOffset: 1 }), REVIEW_ACTION.SAVE)).toEqual({ month_offset: 1 });
    const moved = row({ override: { category: "", month_offset: -1, kind: null, reviewed: null } });
    expect(buildOverridePatch(moved, formFor(moved, { monthOffset: 0 }), REVIEW_ACTION.SAVE)).toEqual({
      month_offset: null,
    });
  });

  it("nulls the category when the owner clears it to the seed mapping", () => {
    const r = row();
    expect(buildOverridePatch(r, formFor(r, { category: "" }), REVIEW_ACTION.SAVE)).toEqual({ category: null });
  });

  it("Mark Reviewed sends reviewed:true with the changed fields", () => {
    const r = row();
    expect(buildOverridePatch(r, formFor(r), REVIEW_ACTION.MARK_REVIEWED)).toEqual({ reviewed: true });
    expect(buildOverridePatch(r, formFor(r, { monthOffset: -1 }), REVIEW_ACTION.MARK_REVIEWED)).toEqual({
      month_offset: -1,
      reviewed: true,
    });
  });

  it("Mark Unreviewed sends reviewed:false", () => {
    const r = row({ override: { category: "", month_offset: null, kind: OVERRIDE_KIND.SPENDING, reviewed: true } });
    expect(buildOverridePatch(r, formFor(r), REVIEW_ACTION.MARK_UNREVIEWED)).toEqual({ reviewed: false });
  });
});
