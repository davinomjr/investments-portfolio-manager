import { describe, expect, it } from "vitest";
import type { CashflowTransaction, CashflowTransactionOverride, NaturalKind, OverrideCategories } from "./cashflow-types";
import { OVERRIDE_KIND } from "./cashflow-types";
import {
  NATURAL_KIND,
  REVIEW_ACTION,
  buildOverridePatch,
  canSaveOverride,
  categoryHint,
  categoryOptions,
  categoryRequired,
  defaultCategoryOffered,
  formFromRow,
  formWithKind,
  moveTypeOptions,
  monthOffsetOptions,
  reviewActionFor,
  type KindChoice,
  type OverrideForm,
  type ReviewAction,
} from "./cashflow-override";
import { ruleNoticeText } from "./cashflow-rule-notice";

const CATEGORIES: OverrideCategories = {
  spending: ["fake-spend-a", "fake-spend-b"],
  income: ["fake-income-a"],
};

const reviewActionOf = (r: CashflowTransaction) => reviewActionFor(r, CATEGORIES);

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
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    ...overrides,
  };
}

function formFor(r: CashflowTransaction, changes: Partial<OverrideForm> = {}): OverrideForm {
  return { ...formFromRow(r), ...changes };
}

describe("formFromRow", () => {
  it.each([
    ["no override", row(), { kind: NATURAL_KIND, category: "fake-spend-a", monthOffset: 0, moveType: "" }],
    [
      "stored override",
      row({ override: { category: "fake-income-a", month_offset: -1, kind: OVERRIDE_KIND.INCOME, reviewed: true } }),
      { kind: OVERRIDE_KIND.INCOME, category: "fake-spend-a", monthOffset: -1, moveType: "" },
    ],
  ])("starts from the row (%s)", (_name, r, want) => {
    expect(formFromRow(r)).toEqual(want);
  });
});

describe("moveTypeOptions", () => {
  it("offers the untyped move on a card purchase", () => {
    expect(moveTypeOptions(row({ card_purchase: true }))).toEqual([{ value: "", label: "Other moves (manual)" }]);
  });

  it("maps the server's move types to labels", () => {
    expect(moveTypeOptions(row({ move_types: ["investment", "own_transfer"] }))).toEqual([
      { value: "investment", label: "Investment" },
      { value: "own_transfer", label: "Own transfer" },
    ]);
  });

  it("treats a missing move_types list from an older backend as empty", () => {
    const older = { ...row(), move_types: undefined } as unknown as CashflowTransaction;
    expect(moveTypeOptions(older)).toEqual([]);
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
    expect(reviewActionOf(row())).toBe(REVIEW_ACTION.MARK_REVIEWED);
    expect(reviewActionOf(row({ override: { category: "", month_offset: null, kind: null, reviewed: false } }))).toBe(
      REVIEW_ACTION.MARK_REVIEWED,
    );
    expect(reviewActionOf(row({ override: { category: "", month_offset: null, kind: null, reviewed: true } }))).toBe(
      REVIEW_ACTION.MARK_UNREVIEWED,
    );
  });
});

describe("reviewActionFor on a reviewed row whose stored category is unfit", () => {
  const reviewed = (override: Partial<CashflowTransactionOverride>, extra: Partial<CashflowTransaction> = {}) =>
    row({ override: { category: "", month_offset: null, kind: null, reviewed: true, ...override }, ...extra });

  it("offers Mark Reviewed for a known category the natural kind does not take", () => {
    expect(reviewActionOf(reviewed({ category: "fake-income-a" }))).toBe(REVIEW_ACTION.MARK_REVIEWED);
  });

  it("offers Mark Reviewed for a known category the owner's kind does not take", () => {
    expect(reviewActionOf(reviewed({ category: "fake-spend-a", kind: OVERRIDE_KIND.INCOME }))).toBe(
      REVIEW_ACTION.MARK_REVIEWED,
    );
  });

  it("offers Mark Reviewed for a move kind, which takes no category", () => {
    expect(reviewActionOf(reviewed({ category: "fake-spend-a", kind: OVERRIDE_KIND.MOVE }))).toBe(
      REVIEW_ACTION.MARK_REVIEWED,
    );
  });

  it("keeps Mark Unreviewed for a category that fits the effective kind", () => {
    expect(reviewActionOf(reviewed({ category: "fake-spend-a" }))).toBe(REVIEW_ACTION.MARK_UNREVIEWED);
  });

  it("keeps Mark Unreviewed for a category removed from the seed", () => {
    expect(reviewActionOf(reviewed({ category: "fake-removed" }))).toBe(REVIEW_ACTION.MARK_UNREVIEWED);
  });

  it("keeps Mark Unreviewed for a reviewed row a rule turned into exchange, with no effective kind", () => {
    expect(reviewActionOf(reviewed({ category: "fake-income-a" }, { natural_kind: "" }))).toBe(
      REVIEW_ACTION.MARK_UNREVIEWED,
    );
  });
});

describe("reviewActionFor on a dollar row with no rate", () => {
  const dollarNoRate = (extra: Partial<CashflowTransaction> = {}) =>
    row({ cents: null, dollar_cents: -10000, rate: null, rate_provisional: null, review_reason: "exchange_rate_missing", ...extra });

  it("offers no review action on an unreviewed dollar row, since the server refuses Mark Reviewed", () => {
    expect(reviewActionOf(dollarNoRate())).toBeNull();
  });

  it("offers no review action when the stored category is unfit and no rate exists", () => {
    const unfit = dollarNoRate({ override: { category: "fake-income-a", month_offset: null, kind: null, reviewed: true } });
    expect(reviewActionOf(unfit)).toBeNull();
  });

  it("still offers Mark Unreviewed on a reviewed dollar row with no rate", () => {
    const reviewed = dollarNoRate({ override: { category: "", month_offset: null, kind: null, reviewed: true } });
    expect(reviewActionOf(reviewed)).toBe(REVIEW_ACTION.MARK_UNREVIEWED);
  });

  it("offers Mark Reviewed on a dollar row once it has a rate", () => {
    const priced = dollarNoRate({ cents: 54321, rate: "5.4321", rate_provisional: false, review_reason: "" });
    expect(reviewActionOf(priced)).toBe(REVIEW_ACTION.MARK_REVIEWED);
  });

  it("offers Mark Reviewed on a euro row with no amount, which the server accepts", () => {
    const euro = row({ cents: null, review_reason: "no_reais_amount" });
    expect(reviewActionOf(euro)).toBe(REVIEW_ACTION.MARK_REVIEWED);
  });
});

describe("reviewActionFor on a reviewed row with a stored category", () => {
  it("offers Mark Reviewed when the stored category is not the one the row shows", () => {
    const stale = row({
      category: "fake-spend-a",
      override: { category: "fake-income-a", month_offset: null, kind: null, reviewed: true },
    });
    expect(reviewActionOf(stale)).toBe(REVIEW_ACTION.MARK_REVIEWED);
  });

  it("offers Mark Unreviewed when the stored category is the one the row shows", () => {
    const shown = row({
      category: "fake-spend-a",
      override: { category: "fake-spend-a", month_offset: null, kind: null, reviewed: true },
    });
    expect(reviewActionOf(shown)).toBe(REVIEW_ACTION.MARK_UNREVIEWED);
  });

  it("sends only reviewed:true for the Mark Reviewed action on a row with a stale category", () => {
    const stale = row({
      category: "fake-spend-a",
      override: { category: "fake-income-a", month_offset: null, kind: null, reviewed: true },
    });
    expect(reviewActionOf(stale)).toBe(REVIEW_ACTION.MARK_REVIEWED);
    expect(buildOverridePatch(stale, formFromRow(stale), REVIEW_ACTION.MARK_REVIEWED, CATEGORIES)).toEqual({ reviewed: true });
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

  it("a kind change to move clears the category and sends the chosen type", () => {
    const r = row();
    expect(patch(r, formFor(r, { kind: OVERRIDE_KIND.MOVE, moveType: "investment" }))).toEqual({
      kind: OVERRIDE_KIND.MOVE,
      category: null,
      move_type: "investment",
    });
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
  it("requires a category only for explicit spending and income", () => {
    expect(categoryRequired(OVERRIDE_KIND.SPENDING)).toBe(true);
    expect(categoryRequired(OVERRIDE_KIND.INCOME)).toBe(true);
    expect(categoryRequired(OVERRIDE_KIND.MOVE)).toBe(false);
    expect(categoryRequired(OVERRIDE_KIND.INVESTMENT_INCOME)).toBe(false);
    expect(categoryRequired(NATURAL_KIND)).toBe(false);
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

  it("allows save for kinds without categories once a move has its type", () => {
    const r = row();
    expect(canSaveOverride(r, formFor(r, { kind: OVERRIDE_KIND.MOVE, category: "", moveType: "investment" }), CATEGORIES)).toBe(true);
  });

  it("allows Natural with no category, so the seed mapping applies", () => {
    const r = row({ override: { category: "", month_offset: null, kind: OVERRIDE_KIND.INCOME, reviewed: true } });
    expect(canSaveOverride(r, formFor(r, { kind: NATURAL_KIND, category: "" }), CATEGORIES)).toBe(true);
  });

  it("keeps Uncategorized rows savable for all three review and month actions", () => {
    const r = row({ category: "Uncategorized", natural_kind: OVERRIDE_KIND.SPENDING });
    const form = formFor(r, {});
    expect(canSaveOverride(r, form, CATEGORIES)).toBe(true);
    expect(buildOverridePatch(r, form, REVIEW_ACTION.MARK_REVIEWED, CATEGORIES)).toEqual({ reviewed: true });
    expect(canSaveOverride(r, formFor(r, { monthOffset: 1 }), CATEGORIES)).toBe(true);
    const reviewed = row({ category: "Uncategorized", override: { category: "", month_offset: null, kind: null, reviewed: true } });
    expect(canSaveOverride(reviewed, formFor(reviewed, {}), CATEGORIES)).toBe(true);
    expect(buildOverridePatch(reviewed, formFor(reviewed, {}), REVIEW_ACTION.MARK_UNREVIEWED, CATEGORIES)).toEqual({ reviewed: false });
  });

  it("keeps Mark Reviewed enabled on a not-counted row", () => {
    const r = row({ natural_kind: "", category: "Uncategorized" });
    expect(canSaveOverride(r, formFor(r, {}), CATEGORIES)).toBe(true);
  });
});

describe("formWithKind", () => {
  it("restores the stored category when the kind returns to the initial one", () => {
    const r = row({ category: "fake-spend-a" });
    const next = formWithKind(r, formFor(r, { kind: OVERRIDE_KIND.MOVE, category: "" }), NATURAL_KIND, CATEGORIES);
    expect(next).toEqual({ kind: NATURAL_KIND, category: "fake-spend-a", monthOffset: 0, moveType: "" });
  });

  it("leaves the category empty when the current one does not fit the new kind", () => {
    const r = row({ category: "fake-spend-a" });
    expect(formWithKind(r, formFor(r), OVERRIDE_KIND.INCOME, CATEGORIES).category).toBe("");
    expect(formWithKind(r, formFor(r), OVERRIDE_KIND.SPENDING, CATEGORIES).category).toBe("fake-spend-a");
  });

  it("clears the category on Natural", () => {
    const r = row({ override: { category: "fake-spend-a", month_offset: null, kind: OVERRIDE_KIND.SPENDING, reviewed: null } });
    expect(formWithKind(r, formFor(r, { kind: OVERRIDE_KIND.INCOME }), NATURAL_KIND, CATEGORIES).category).toBe("");
  });

  it("gives an empty patch for every kind sequence that ends at the initial kind", () => {
    const kinds: KindChoice[] = [NATURAL_KIND, OVERRIDE_KIND.SPENDING, OVERRIDE_KIND.INCOME, OVERRIDE_KIND.MOVE, OVERRIDE_KIND.INVESTMENT_INCOME];
    const rows = [
      row(),
      row({ category: "Uncategorized", natural_kind: "" }),
      row({ category: "fake-spend-b", override: { category: "fake-spend-b", month_offset: null, kind: OVERRIDE_KIND.SPENDING, reviewed: null } }),
      row({ category: "fake-income-a", natural_kind: OVERRIDE_KIND.INCOME, override: { category: "", month_offset: null, kind: OVERRIDE_KIND.INCOME, reviewed: true } }),
    ];
    let checked = 0;
    for (const r of rows) {
      const initial = formFromRow(r);
      // Every sequence of up to four kind picks: 5 + 25 + 125 + 625 cases per row.
      for (let length = 0; length <= 4; length++) {
        const total = kinds.length ** length;
        for (let code = 0; code < total; code++) {
          let form = initial;
          let remaining = code;
          for (let step = 0; step < length; step++) {
            form = formWithKind(r, form, kinds[remaining % kinds.length], CATEGORIES);
            remaining = Math.floor(remaining / kinds.length);
          }
          form = formWithKind(r, form, initial.kind, CATEGORIES);
          expect(buildOverridePatch(r, form, REVIEW_ACTION.SAVE, CATEGORIES)).toEqual({});
          checked++;
        }
      }
    }
    expect(checked).toBe(4 * 781);
  });
});

describe("a category under Natural", () => {
  it("waits for the kind when the category does not fit the natural kind", () => {
    const r = row({ bucket: "move", natural_kind: OVERRIDE_KIND.MOVE, category: "", rule_id: "card-bill", rule_match: "FAKE CARD BILL" });
    const form = formFor(r, { kind: NATURAL_KIND, category: "fake-spend-a" });
    expect(canSaveOverride(r, form, CATEGORIES)).toBe(false);
    expect(categoryHint(r, form, CATEGORIES)).toBe("Choose the kind for this category to save.");
  });

  it("saves the same category once the kind it fits is chosen", () => {
    const r = row({ bucket: "move", natural_kind: OVERRIDE_KIND.MOVE, category: "", rule_id: "card-bill", rule_match: "FAKE CARD BILL" });
    const form = formFor(r, { kind: OVERRIDE_KIND.SPENDING, category: "fake-spend-a" });
    expect(canSaveOverride(r, form, CATEGORIES)).toBe(true);
    expect(categoryHint(r, form, CATEGORIES)).toBeNull();
  });

  it("saves a month change on a rule row with no category sent", () => {
    const r = row({ rule_id: "subscriptions", rule_match: "FAKE SUBSCRIPTION" });
    expect(canSaveOverride(r, formFor(r, { monthOffset: 1 }), CATEGORIES)).toBe(true);
  });
});

describe("clearing a category-only override on a rule row", () => {
  it("reveals, saves a category, clears it, and the row is back on its rule", () => {
    const ruled = row({ category: "fake-spend-a", rule_id: "subscriptions", rule_match: "FAKE SUBSCRIPTION" });
    expect(ruleNoticeText(ruled)).toBe("Set by rule: FAKE SUBSCRIPTION → fake-spend-a");
    expect(defaultCategoryOffered(ruled, formFromRow(ruled))).toBe(false);

    // Reveal, then a category-only save: the body carries only the category.
    const chosen = formFor(ruled, { category: "fake-spend-b" });
    expect(buildOverridePatch(ruled, chosen, REVIEW_ACTION.SAVE, CATEGORIES)).toEqual({ category: "fake-spend-b" });
    expect(canSaveOverride(ruled, chosen, CATEGORIES)).toBe(true);

    // The stored category-only override: the default choice is offered and sends category null.
    const stored = row({
      category: "fake-spend-b",
      rule_id: null,
      rule_match: null,
      override: { category: "fake-spend-b", month_offset: null, kind: null, reviewed: null },
    });
    const form = formFromRow(stored);
    expect(defaultCategoryOffered(stored, form)).toBe(true);
    expect(ruleNoticeText(stored)).toBeNull();
    const cleared = formFor(stored, { category: "" });
    expect(buildOverridePatch(stored, cleared, REVIEW_ACTION.SAVE, CATEGORIES)).toEqual({ category: null });
    expect(canSaveOverride(stored, cleared, CATEGORIES)).toBe(true);

    // After the clear, the server returns the rule: the notice is back and no default is offered.
    expect(ruleNoticeText(ruled)).not.toBeNull();
  });

  it.each([
    { name: "a kind is stored and the form is Natural", override: { category: "fake-spend-b", month_offset: null, kind: OVERRIDE_KIND.SPENDING, reviewed: null }, kind: NATURAL_KIND, offered: true },
    { name: "the form is on a kind", override: { category: "fake-spend-b", month_offset: null, kind: null, reviewed: null }, kind: OVERRIDE_KIND.SPENDING, offered: false },
    { name: "no category is stored", override: null, kind: NATURAL_KIND, offered: false },
  ])("offers the default only on Natural with a stored category: $name", ({ override, kind, offered }) => {
    const r = row({ override });
    expect(defaultCategoryOffered(r, formFor(r, { kind }))).toBe(offered);
  });
});
