import { describe, expect, it } from "vitest";
import { CATEGORY_DELETE_FAILED_MESSAGE, CashflowFetchError } from "./cashflow-messages";
import {
  RULES_MANAGE_LABEL,
  canCloseRuleDelete,
  categoryDeleteBody,
  categoryDeleteNote,
  deleteSummaryFrom,
  deleteSummaryLines,
  initialRuleDelete,
  isUnconfirmedFailure,
  isUnconfirmedStatus,
  ownerCategoryAction,
  reduceRuleDelete,
  ruleCardElementId,
  ruleDeleteBody,
  ruleDeleteProbeBody,
  ruleIdFromSearch,
  rulesPageHref,
  type RuleDeleteState,
} from "./cashflow-rules-manage";
import { ruleCardView } from "./cashflow-rules-page";
import type { CashflowRulePreview, CashflowRuleView, RuleDeleteSummary } from "./cashflow-types";

const FAKE_ID = "r-fake1";
const ORIGINAL = "1 row goes back to its original classification.";
const OLDER = "1 row goes back to an older rule that also matches.";

function fakeRule(overrides: Partial<CashflowRuleView> = {}): CashflowRuleView {
  return {
    id: FAKE_ID,
    match: "FAKE MERCHANT",
    account_type: "BANK",
    direction: "debit",
    class: "",
    category: "Fake Groceries",
    move_type: "",
    count: 3,
    last_match_date: null,
    revision: 4,
    editable: true,
    invalid_reason: null,
    ...overrides,
  };
}

const SUMMARY: RuleDeleteSummary = { to_original: 2, to_older_rule: 1 };

function ready(state: RuleDeleteState, summary: RuleDeleteSummary = SUMMARY): RuleDeleteState {
  return reduceRuleDelete(state, { type: "checked", generation: state.generation, summary });
}

// A dialog that has been reloaded after a 409: its rule is the one the list now holds.
function changedAndReloaded(fresh: CashflowRuleView): RuleDeleteState {
  const changed = reduceRuleDelete(ready(initialRuleDelete(fakeRule())), { type: "changed" });
  return reduceRuleDelete(changed, { type: "reloaded", rule: fresh });
}

describe("request bodies", () => {
  it("send the revision for a delete and the rule id alone for its preview", () => {
    expect(ruleDeleteBody(3)).toEqual({ revision: 3 });
    expect(ruleDeleteProbeBody(FAKE_ID)).toEqual({ rule_id: FAKE_ID });
  });

  it("send the category name in the body", () => {
    expect(categoryDeleteBody("Fake Category")).toEqual({ name: "Fake Category" });
  });
});

describe("deleteSummaryLines", () => {
  it("says separately where rows go back, and that manual edits stay and earlier edits do not return", () => {
    expect(deleteSummaryLines({ to_original: 1, to_older_rule: 1 })).toEqual([
      ORIGINAL,
      OLDER,
      RULES_MANAGE_LABEL.KEEPS_MANUAL,
      RULES_MANAGE_LABEL.NOT_RESTORED,
    ]);
  });

  it.each([
    [{ to_original: 0, to_older_rule: 2 }, "2 rows go back to an older rule that also matches."],
    [{ to_original: 4, to_older_rule: 0 }, "4 rows go back to their original classification."],
    [{ to_original: 1, to_older_rule: 0 }, "1 row goes back to its original classification."],
  ])("counts only the rows that move, %j", (summary, line) => {
    const lines = deleteSummaryLines(summary);
    expect(lines[0]).toBe(line);
    expect(lines).toHaveLength(3);
  });

  it("agrees the singular and plural of each line when both moves happen", () => {
    expect(deleteSummaryLines({ to_original: 3, to_older_rule: 1 }).slice(0, 2)).toEqual([
      "3 rows go back to their original classification.",
      "1 row goes back to an older rule that also matches.",
    ]);
  });

  it("says no rows change when nothing goes back", () => {
    expect(deleteSummaryLines({ to_original: 0, to_older_rule: 0 })).toEqual([
      RULES_MANAGE_LABEL.NO_ROWS_CHANGE,
      RULES_MANAGE_LABEL.KEEPS_MANUAL,
      RULES_MANAGE_LABEL.NOT_RESTORED,
    ]);
  });
});

describe("deleteSummaryFrom", () => {
  it("reads the delete summary of a delete preview and null when there is none", () => {
    const base = { account_type: "BANK", matches: 0, total: 0, changed: 0, changed_months: 0, keep_manual_edit: 0, months: [], rows: {} } as unknown as CashflowRulePreview;
    expect(deleteSummaryFrom({ ...base, delete: { to_original: 1, to_older_rule: 0 } })).toEqual({ to_original: 1, to_older_rule: 0 });
    expect(deleteSummaryFrom({ ...base, delete: null })).toBeNull();
    expect(deleteSummaryFrom(base)).toBeNull();
  });
});

describe("unconfirmed and refused deletes", () => {
  it.each([
    [0, true],
    [500, true],
    [503, true],
    [400, false],
    [404, false],
    [409, false],
  ])("status %i unconfirmed: %s", (status, unconfirmed) => {
    expect(isUnconfirmedStatus(status)).toBe(unconfirmed);
  });

  it("treats a failure that is not an API answer as unconfirmed", () => {
    expect(isUnconfirmedFailure(new TypeError("network"))).toBe(true);
    expect(isUnconfirmedFailure(new CashflowFetchError(0, "x"))).toBe(true);
    expect(isUnconfirmedFailure(new CashflowFetchError(502, "x"))).toBe(true);
    expect(isUnconfirmedFailure(new CashflowFetchError(400, "invalid rule"))).toBe(false);
  });
});

describe("owner categories", () => {
  it("offers Delete only for a category nothing names", () => {
    expect(ownerCategoryAction({ in_use: false })).toBe("delete");
    expect(ownerCategoryAction({ in_use: true })).toBe("in_use");
  });

  it.each([
    [409, RULES_MANAGE_LABEL.CATEGORY_IN_USE],
    [404, RULES_MANAGE_LABEL.CATEGORY_GONE],
    [0, RULES_MANAGE_LABEL.CATEGORY_UNCONFIRMED],
    [500, RULES_MANAGE_LABEL.CATEGORY_UNCONFIRMED],
    [400, CATEGORY_DELETE_FAILED_MESSAGE],
  ])("a refused or lost delete with status %i says the right thing", (status, note) => {
    expect(categoryDeleteNote(status)).toBe(note);
  });

  it("says nothing was deleted only for a definite refusal", () => {
    expect(CATEGORY_DELETE_FAILED_MESSAGE).toContain("Nothing was deleted");
    expect(RULES_MANAGE_LABEL.CATEGORY_UNCONFIRMED).not.toContain("Nothing was deleted");
  });
});

describe("Rules page links", () => {
  it("opens one rule's card by id, with the id encoded", () => {
    expect(rulesPageHref(FAKE_ID)).toBe("/cashflow/rules?rule=r-fake1");
    expect(rulesPageHref("a b&c")).toBe("/cashflow/rules?rule=a%20b%26c");
  });

  it.each([
    ["?rule=r-fake1", "r-fake1"],
    ["?rule=a%20b%26c", "a b&c"],
    ["?rule=", null],
    ["?other=1", null],
    ["", null],
  ])("reads the rule id from %j as %j", (search, id) => {
    expect(ruleIdFromSearch(search)).toBe(id);
  });

  it("names a card element from its rule id", () => {
    expect(ruleCardElementId(FAKE_ID)).toBe("rule-card-r-fake1");
  });
});

describe("delete dialog state", () => {
  it("starts by checking the rows, holding the rule it was opened for", () => {
    const state = initialRuleDelete(fakeRule());
    expect(state).toMatchObject({ status: "checking", summary: null });
    expect(state.rule.revision).toBe(4);
  });

  it("is ready with the summary once the check answers for this generation", () => {
    const state = ready(initialRuleDelete(fakeRule()));
    expect(state.status).toBe("ready");
    expect(state.summary).toEqual(SUMMARY);
  });

  it("ignores a check answer from an earlier generation", () => {
    const retried = reduceRuleDelete(
      reduceRuleDelete(initialRuleDelete(fakeRule()), { type: "checkFailed", generation: 0, message: "fail" }),
      { type: "retry" },
    );
    const stale = reduceRuleDelete(retried, { type: "checked", generation: 0, summary: { to_original: 9, to_older_rule: 9 } });
    expect(stale.status).toBe("checking");
    expect(stale.summary).toBeNull();
  });

  it("starts a delete only from ready", () => {
    expect(reduceRuleDelete(initialRuleDelete(fakeRule()), { type: "deleteStart" }).status).toBe("checking");
    expect(reduceRuleDelete(ready(initialRuleDelete(fakeRule())), { type: "deleteStart" }).status).toBe("deleting");
  });

  it("can be closed except while a delete is in flight", () => {
    const readyState = ready(initialRuleDelete(fakeRule()));
    expect(canCloseRuleDelete(readyState)).toBe(true);
    expect(canCloseRuleDelete(reduceRuleDelete(readyState, { type: "deleteStart" }))).toBe(false);
  });

  it("returns to ready with the summary when a delete is refused", () => {
    const deleting = reduceRuleDelete(ready(initialRuleDelete(fakeRule())), { type: "deleteStart" });
    const failed = reduceRuleDelete(deleting, { type: "deleteFailed", message: "Could not delete the rule. Nothing was deleted." });
    expect(failed).toMatchObject({ status: "ready", summary: SUMMARY });
    expect(failed.error).toBe("Could not delete the rule. Nothing was deleted.");
  });

  it("an unconfirmed delete says so, drops the summary, and offers a check again", () => {
    const deleting = reduceRuleDelete(ready(initialRuleDelete(fakeRule())), { type: "deleteStart" });
    const unconfirmed = reduceRuleDelete(deleting, { type: "deleteUnconfirmed" });
    expect(unconfirmed).toMatchObject({ status: "failed", summary: null, error: "Could not confirm the delete." });
    expect(unconfirmed.error).not.toContain("Nothing was deleted");
    expect(reduceRuleDelete(unconfirmed, { type: "retry" })).toMatchObject({ status: "checking", error: null });
  });

  it("on a rule changed: drops the summary and keeps the words until the reload", () => {
    const changed = reduceRuleDelete(ready(initialRuleDelete(fakeRule())), { type: "changed" });
    expect(changed).toMatchObject({ status: "changed", summary: null, error: RULES_MANAGE_LABEL.CHANGED });
  });

  it("after a reload shows the reloaded match and result, and checks against the reloaded revision", () => {
    const fresh = fakeRule({ match: "FAKE NEW MERCHANT", category: "Fake Dining", revision: 7 });
    const reloaded = changedAndReloaded(fresh);
    expect(reloaded.status).toBe("checking");
    expect(reloaded.rule.revision).toBe(7);
    expect(ruleCardView(reloaded.rule).matchLine).toBe("FAKE NEW MERCHANT → Fake Dining");
    expect(ready(reloaded).rule.match).toBe("FAKE NEW MERCHANT");
  });

  it("does not let a reload apply unless the rule changed", () => {
    const readyState = ready(initialRuleDelete(fakeRule()));
    expect(reduceRuleDelete(readyState, { type: "reloaded", rule: fakeRule({ match: "FAKE OTHER" }) })).toBe(readyState);
  });

  it("reports a failed reload and retries the check on Retry", () => {
    const changed = reduceRuleDelete(ready(initialRuleDelete(fakeRule())), { type: "changed" });
    const failed = reduceRuleDelete(changed, { type: "reloadFailed" });
    expect(failed).toMatchObject({ status: "failed", error: RULES_MANAGE_LABEL.RELOAD_FAILED });
    expect(reduceRuleDelete(failed, { type: "retry" })).toMatchObject({ status: "checking", error: null });
  });

  it("ends for good when the rule is gone, with nothing to delete", () => {
    const gone = reduceRuleDelete(ready(initialRuleDelete(fakeRule())), { type: "gone" });
    expect(gone).toMatchObject({ status: "gone", summary: null, error: RULES_MANAGE_LABEL.GONE });
    expect(reduceRuleDelete(gone, { type: "deleteStart" }).status).toBe("gone");
  });

  it("keeps the words for both moves in the summary lines", () => {
    const lines = deleteSummaryLines({ to_original: 1, to_older_rule: 1 });
    expect(lines).toContain(ORIGINAL);
    expect(lines).toContain(OLDER);
  });
});
