import { describe, expect, it } from "vitest";
import { CATEGORY_DELETE_FAILED_MESSAGE } from "./cashflow-messages";
import {
  RULES_MANAGE_LABEL,
  canCloseRuleDelete,
  categoryDeleteBody,
  categoryDeleteNote,
  deleteSummaryFrom,
  deleteSummaryLines,
  initialRuleDelete,
  ownerCategoryAction,
  reduceRuleDelete,
  ruleCardElementId,
  ruleDeleteBody,
  ruleDeleteProbeBody,
  ruleIdFromSearch,
  rulesPageHref,
  type RuleDeleteState,
} from "./cashflow-rules-manage";
import type { CashflowRulePreview } from "./cashflow-types";

const FAKE_ID = "r-fake1";
const ORIGINAL = "1 row goes back to its original classification.";
const OLDER = "1 row goes back to an older rule that also matches.";

function checked(state: RuleDeleteState, summary = { to_original: 2, to_older_rule: 1 }): RuleDeleteState {
  return reduceRuleDelete(state, { type: "checked", generation: state.generation, summary });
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

describe("owner categories", () => {
  it("offers Delete only for a category nothing names", () => {
    expect(ownerCategoryAction({ in_use: false })).toBe("delete");
    expect(ownerCategoryAction({ in_use: true })).toBe("in_use");
  });

  it.each([
    [409, RULES_MANAGE_LABEL.CATEGORY_IN_USE],
    [404, RULES_MANAGE_LABEL.CATEGORY_GONE],
    [500, CATEGORY_DELETE_FAILED_MESSAGE],
    [0, CATEGORY_DELETE_FAILED_MESSAGE],
  ])("a refused delete with status %i says the right thing", (status, note) => {
    expect(categoryDeleteNote(status)).toBe(note);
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
  it("starts by checking the rows, with Delete not yet possible", () => {
    const state = initialRuleDelete(4);
    expect(state).toMatchObject({ status: "checking", revision: 4, summary: null });
  });

  it("is ready with the summary once the check answers for this generation", () => {
    const state = checked(initialRuleDelete(4));
    expect(state.status).toBe("ready");
    expect(state.summary).toEqual({ to_original: 2, to_older_rule: 1 });
  });

  it("ignores a check answer from an earlier generation", () => {
    const start = initialRuleDelete(4);
    const retried = reduceRuleDelete(
      reduceRuleDelete(start, { type: "checkFailed", generation: 0, message: "fail" }),
      { type: "retry" },
    );
    const stale = reduceRuleDelete(retried, { type: "checked", generation: 0, summary: { to_original: 9, to_older_rule: 9 } });
    expect(stale.status).toBe("checking");
    expect(stale.summary).toBeNull();
  });

  it("starts a delete only from ready", () => {
    expect(reduceRuleDelete(initialRuleDelete(4), { type: "deleteStart" }).status).toBe("checking");
    expect(reduceRuleDelete(checked(initialRuleDelete(4)), { type: "deleteStart" }).status).toBe("deleting");
  });

  it("can be closed except while a delete is in flight", () => {
    const ready = checked(initialRuleDelete(4));
    expect(canCloseRuleDelete(ready)).toBe(true);
    expect(canCloseRuleDelete(reduceRuleDelete(ready, { type: "deleteStart" }))).toBe(false);
  });

  it("returns to ready with the summary when a delete fails without a refusal", () => {
    const deleting = reduceRuleDelete(checked(initialRuleDelete(4)), { type: "deleteStart" });
    const failed = reduceRuleDelete(deleting, { type: "deleteFailed", message: "Could not delete the rule. Nothing was deleted." });
    expect(failed).toMatchObject({ status: "ready", summary: { to_original: 2, to_older_rule: 1 } });
    expect(failed.error).toBe("Could not delete the rule. Nothing was deleted.");
  });

  it("on a rule changed: drops the summary, keeps the words, and reloads the revision before checking again", () => {
    const ready = checked(initialRuleDelete(4));
    const changed = reduceRuleDelete(ready, { type: "changed" });
    expect(changed).toMatchObject({ status: "changed", summary: null, error: RULES_MANAGE_LABEL.CHANGED });
    const reloaded = reduceRuleDelete(changed, { type: "reloaded", revision: 5 });
    expect(reloaded).toMatchObject({ status: "checking", revision: 5, generation: ready.generation + 1 });
    expect(checked(reloaded).status).toBe("ready");
  });

  it("does not let a reload apply unless the rule changed", () => {
    const ready = checked(initialRuleDelete(4));
    expect(reduceRuleDelete(ready, { type: "reloaded", revision: 5 })).toBe(ready);
  });

  it("reports a failed reload and retries the check on Retry", () => {
    const changed = reduceRuleDelete(checked(initialRuleDelete(4)), { type: "changed" });
    const failed = reduceRuleDelete(changed, { type: "reloadFailed" });
    expect(failed).toMatchObject({ status: "failed", error: RULES_MANAGE_LABEL.RELOAD_FAILED });
    const retried = reduceRuleDelete(failed, { type: "retry" });
    expect(retried).toMatchObject({ status: "checking", error: null });
  });

  it("ends for good when the rule is gone, with nothing to delete", () => {
    const gone = reduceRuleDelete(checked(initialRuleDelete(4)), { type: "gone" });
    expect(gone).toMatchObject({ status: "gone", summary: null, error: RULES_MANAGE_LABEL.GONE });
    expect(reduceRuleDelete(gone, { type: "deleteStart" }).status).toBe("gone");
  });

  it("keeps the words for both moves in the summary lines", () => {
    const lines = deleteSummaryLines({ to_original: 1, to_older_rule: 1 });
    expect(lines).toContain(ORIGINAL);
    expect(lines).toContain(OLDER);
  });
});
