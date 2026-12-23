import { describe, expect, it } from "vitest";
import type { CashflowTransaction, NaturalKind, OverrideCategories } from "./cashflow-types";
import { OVERRIDE_KIND } from "./cashflow-types";
import {
  NATURAL_KIND,
  REVIEW_ACTION,
  buildOverridePatch,
  canSaveOverride,
  categoryHint,
  categoryOptions,
  categoryRequired,
  formFromRow,
  monthOffsetOptions,
  preselectedCategory,
  reviewActionFor,
  type OverrideForm,
  type ReviewAction,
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
    natural_kind: OVERRIDE_KIND.SPENDING,
    sub: "",
    category: "fake-spend-a",
    review_reason: "",
    effective_month: "2026-03",
    effective_date: "2026-03-14",
    status: "POSTED",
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
  it.each<[string, NaturalKind, string[]]>([
    [OVERRIDE_KIND.SPENDING, "income", CATEGORIES.spending],
    [OVERRIDE_KIND.INCOME, "spending", CATEGORIES.income],
    [OVERRIDE_KIND.MOVE, "spending", []],
    [OVERRIDE_KIND.INVESTMENT_INCOME, "income", []],
    [NATURAL_KIND, "spending", CATEGORIES.spending],
    [NATURAL_KIND, "income", CATEGORIES.income],
    [NATURAL_KIND, "move", []],
    [NATURAL_KIND, "", []],
  ])("kind %s with natural kind %s", (kind, naturalKind, want) => {
    expect(categoryOptions(kind as OverrideForm["kind"], naturalKind, CATEGORIES)).toEqual(want);
  });

  // A committed row is counted as its natural kind once it is posted, so its natural choice
  // offers that kind's categories, not none.
  it("a committed row's natural choice follows its natural kind", () => {
    const committed = row({ bucket: "committed", natural_kind: OVERRIDE_KIND.SPENDING });
    expect(categoryOptions(NATURAL_KIND, committed.natural_kind, CATEGORIES)).toEqual(CATEGORIES.spending);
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
  const patch = (r: CashflowTransaction, form: OverrideForm, action: ReviewAction = REVIEW_ACTION.SAVE) =>
    buildOverridePatch(r, form, action, CATEGORIES);

  it("sends an empty body when nothing changed on save", () => {
    const r = row();
    expect(patch(r, formFor(r))).toEqual({});
  });

  it("sends only the changed category, which marks reviewed on the server", () => {
    const r = row();
    expect(patch(r, formFor(r, { category: "fake-spend-b" }))).toEqual({ category: "fake-spend-b" });
  });

  it("an empty category clears the override category", () => {
    const r = row();
    expect(patch(r, formFor(r, { category: "" }))).toEqual({ category: null });
  });

  it("a kind change to a stored state the backend accepts sends the kind and nulls the category", () => {
    // A move row stores no category: a kind with a category would be rejected.
    const r = row({ category: "Uncategorized", override: { category: "", month_offset: null, kind: OVERRIDE_KIND.MOVE, reviewed: true } });
    expect(patch(r, formFor(r, { kind: NATURAL_KIND }))).toEqual({ kind: null, category: null });
  });

  it("a kind change to natural keeps a category that fits the natural kind", () => {
    const r = row({ override: { category: "", month_offset: null, kind: OVERRIDE_KIND.MOVE, reviewed: true } });
    expect(patch(r, formFor(r, { kind: NATURAL_KIND }))).toEqual({ kind: null, category: "fake-spend-a" });
  });

  it("an explicit income kind sends the chosen valid category even when it is unchanged", () => {
    const r = row({ category: "fake-income-a" });
    expect(patch(r, formFor(r, { kind: OVERRIDE_KIND.INCOME }))).toEqual({
      kind: OVERRIDE_KIND.INCOME,
      category: "fake-income-a",
    });
  });

  it("a kind change to move clears the category", () => {
    const r = row();
    expect(patch(r, formFor(r, { kind: OVERRIDE_KIND.MOVE }))).toEqual({ kind: OVERRIDE_KIND.MOVE, category: null });
  });

  it("sends a non-zero month offset and nulls it when moved back to 0", () => {
    const r = row();
    expect(patch(r, formFor(r, { monthOffset: 1 }))).toEqual({ month_offset: 1 });
    const moved = row({ override: { category: "", month_offset: -1, kind: null, reviewed: null } });
    expect(patch(moved, formFor(moved, { monthOffset: 0 }))).toEqual({ month_offset: null });
  });

  it("Mark Reviewed sends reviewed:true with the changed fields", () => {
    const r = row();
    expect(patch(r, formFor(r), REVIEW_ACTION.MARK_REVIEWED)).toEqual({ reviewed: true });
    expect(patch(r, formFor(r, { monthOffset: -1 }), REVIEW_ACTION.MARK_REVIEWED)).toEqual({
      month_offset: -1,
      reviewed: true,
    });
  });

  it("Mark Unreviewed sends reviewed:false", () => {
    const r = row({ override: { category: "", month_offset: null, kind: OVERRIDE_KIND.SPENDING, reviewed: true } });
    expect(patch(r, formFor(r), REVIEW_ACTION.MARK_UNREVIEWED)).toEqual({ reviewed: false });
  });
});

describe("save gate", () => {
  it("requires a category only for spending and income", () => {
    expect(categoryRequired(OVERRIDE_KIND.SPENDING, "")).toBe(true);
    expect(categoryRequired(OVERRIDE_KIND.INCOME, "")).toBe(true);
    expect(categoryRequired(OVERRIDE_KIND.MOVE, "")).toBe(false);
    expect(categoryRequired(OVERRIDE_KIND.INVESTMENT_INCOME, "")).toBe(false);
    expect(categoryRequired(NATURAL_KIND, OVERRIDE_KIND.INCOME)).toBe(true);
    expect(categoryRequired(NATURAL_KIND, "")).toBe(false);
  });

  it("preselects the first valid category when the current one does not fit", () => {
    const r = row();
    expect(preselectedCategory(formFor(r, { kind: OVERRIDE_KIND.INCOME, category: "fake-spend-b" }), "", CATEGORIES)).toBe("fake-income-a");
    expect(preselectedCategory(formFor(r, { kind: OVERRIDE_KIND.SPENDING, category: "fake-spend-b" }), "", CATEGORIES)).toBe("fake-spend-b");
    expect(preselectedCategory(formFor(r, { kind: OVERRIDE_KIND.MOVE, category: "x" }), "", CATEGORIES)).toBe("");
  });

  it("blocks save and shows a hint when a required category is missing", () => {
    const r = row();
    const blocked = formFor(r, { kind: OVERRIDE_KIND.SPENDING, category: "" });
    expect(canSaveOverride(r, blocked, CATEGORIES)).toBe(false);
    expect(categoryHint(r, blocked, CATEGORIES)).not.toBeNull();
    const valid = formFor(r, { kind: OVERRIDE_KIND.SPENDING, category: "fake-spend-a" });
    expect(canSaveOverride(r, valid, CATEGORIES)).toBe(true);
    expect(categoryHint(r, valid, CATEGORIES)).toBeNull();
  });

  it("allows save for kinds without categories", () => {
    const r = row();
    expect(canSaveOverride(r, formFor(r, { kind: OVERRIDE_KIND.MOVE, category: "" }), CATEGORIES)).toBe(true);
  });
});
