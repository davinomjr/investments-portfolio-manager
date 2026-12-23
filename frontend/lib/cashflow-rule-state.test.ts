import { describe, expect, it } from "vitest";
import { newCategoryDraft } from "./cashflow-new-category";
import {
  RULE_CHANGED_NOTE,
  RULE_GONE_NOTE,
  RULE_NOT_EDITABLE_NOTE,
  RULE_RELOAD_FAILED_NOTE,
  changeRuleDraft,
  draftFromRule,
  emptyRuleDraft,
  type RuleDraft,
} from "./cashflow-rule-form";
import { initialRuleForm, previewKeyFor, reduceRuleForm, ruleFormCanSave, type RuleFormAction, type RuleFormState } from "./cashflow-rule-state";
import type { CashflowRulePreview, CashflowRuleView, OverrideCategories } from "./cashflow-types";

const CATEGORIES: OverrideCategories = { spending: ["fake-spend-a"], income: ["fake-income-a"] };
const FAKE_MATCH = "FAKE NEEDLE";

function storedRule(changes: Partial<CashflowRuleView> = {}): CashflowRuleView {
  return {
    id: "r-fake1",
    match: FAKE_MATCH,
    account_type: "BANK",
    direction: "debit",
    class: "",
    category: "fake-spend-a",
    move_type: "",
    count: 2,
    last_match_date: null,
    revision: 3,
    editable: true,
    invalid_reason: null,
    ...changes,
  };
}

function preview(changes: Partial<CashflowRulePreview> = {}): CashflowRulePreview {
  return { account_type: "BANK", matches: 1, total: 5, changed: 0, changed_months: 0, keep_manual_edit: 0, months: [], rows: { page: 1, page_size: 100, total: 0, items: [] }, ...changes };
}

// A form open on a stored rule with a draft that is ready to preview.
function openForm(changes: Partial<RuleDraft> = {}): RuleFormState {
  const draft = draftFromRule(storedRule(), CATEGORIES) as RuleDraft;
  return initialRuleForm(storedRule(), { ...draft, ...changes });
}

function run(state: RuleFormState, ...actions: RuleFormAction[]): RuleFormState {
  return actions.reduce((current, action) => reduceRuleForm(current, action, CATEGORIES), state);
}

// Runs the preview that the component would start for the current draft, then makes it ready.
function readyForm(state: RuleFormState): RuleFormState {
  const key = previewKeyFor(state, CATEGORIES);
  return run(state, { type: "previewReady", key, preview: preview() });
}

describe("preview responses", () => {
  it("accepts a response for the current draft", () => {
    const state = readyForm(openForm());
    expect(state.preview?.status).toBe("ready");
    expect(ruleFormCanSave(state, CATEGORIES)).toBe(true);
  });

  it("drops a response for a draft that has since changed", () => {
    const state = openForm();
    const staleKey = previewKeyFor(state, CATEGORIES);
    const edited = run(state, { type: "edit", draft: changeRuleDraft(state.draft, { match: "FAKE OTHER" }) });
    const after = run(edited, { type: "previewReady", key: staleKey, preview: preview() });
    expect(after.preview).toBeNull();
    expect(ruleFormCanSave(after, CATEGORIES)).toBe(false);
  });

  it("keeps Save off until a preview of the current text comes back", () => {
    const state = openForm();
    expect(ruleFormCanSave(state, CATEGORIES)).toBe(false);
    expect(ruleFormCanSave(readyForm(state), CATEGORIES)).toBe(true);
  });

  it("a failed preview keeps the server's text and Save off", () => {
    const state = openForm();
    const failed = run(state, { type: "previewFailed", key: previewKeyFor(state, CATEGORIES), message: "invalid rule" });
    expect(failed.preview).toEqual({ key: previewKeyFor(state, CATEGORIES), status: "failed", message: "invalid rule" });
    expect(ruleFormCanSave(failed, CATEGORIES)).toBe(false);
  });

  it("Retry runs the same draft again and drops the failed preview", () => {
    const state = openForm();
    const failed = run(state, { type: "previewFailed", key: previewKeyFor(state, CATEGORIES), message: "invalid rule" });
    const retried = run(failed, { type: "retry" });
    expect(retried.preview).toBeNull();
    expect(retried.generation).toBe(failed.generation + 1);
    expect(previewKeyFor(retried, CATEGORIES)).not.toBe(previewKeyFor(failed, CATEGORIES));
  });

  it("a response for the old generation is dropped after Retry", () => {
    const state = openForm();
    const oldKey = previewKeyFor(state, CATEGORIES);
    const retried = run(state, { type: "retry" });
    expect(run(retried, { type: "previewReady", key: oldKey, preview: preview() }).preview).toBeNull();
  });

  it("a taken new name clears the preview, marks the name taken and keeps the typed text", () => {
    const withNew = openForm({ result: "spending", category: "", newCategory: { name: "fake-new", taken: false } });
    const key = previewKeyFor(withNew, CATEGORIES);
    expect(key).not.toBe("");
    const taken = run(withNew, { type: "previewTaken", key });
    expect(taken.draft.newCategory).toEqual({ name: "fake-new", taken: true });
    expect(taken.preview).toBeNull();
    expect(previewKeyFor(taken, CATEGORIES)).toBe("");
    expect(ruleFormCanSave(taken, CATEGORIES)).toBe(false);
  });

  it("a taken-name answer for an old draft is dropped", () => {
    const withNew = openForm({ result: "spending", category: "", newCategory: { name: "fake-new", taken: false } });
    const oldKey = previewKeyFor(withNew, CATEGORIES);
    const renamed = run(withNew, { type: "edit", draft: { ...withNew.draft, newCategory: { name: "fake-other", taken: false } } });
    expect(run(renamed, { type: "previewTaken", key: oldKey }).draft.newCategory).toEqual({ name: "fake-other", taken: false });
  });
});

describe("save", () => {
  it("a failed save keeps every typed value", () => {
    const state = readyForm(openForm({ match: "FAKE TYPED" }));
    const failed = run(state, { type: "saveStart" }, { type: "saveFailed", message: "invalid rule" });
    expect(failed.draft).toEqual(state.draft);
    expect(failed.error).toBe("invalid rule");
    expect(failed.saving).toBe(false);
  });

  it("a save in flight turns Save off", () => {
    const state = readyForm(openForm());
    expect(ruleFormCanSave(run(state, { type: "saveStart" }), CATEGORIES)).toBe(false);
  });

  it("a taken new category on save keeps the name and marks it taken", () => {
    const state = readyForm(openForm({ result: "spending", category: "", newCategory: newCategoryDraft() }));
    const typed = run(state, { type: "edit", draft: { ...state.draft, newCategory: { name: "fake-taken", taken: false } } });
    const taken = run(typed, { type: "saveStart" }, { type: "saveTaken" });
    expect(taken.draft.newCategory).toEqual({ name: "fake-taken", taken: true });
    expect(taken.error).toBeNull();
  });
});

describe("stale revision", () => {
  it("turns Save off until the rule is read again", () => {
    const state = readyForm(openForm());
    const changed = run(state, { type: "saveStart" }, { type: "saveChanged" });
    expect(changed.error).toBe(RULE_CHANGED_NOTE);
    expect(changed.stale).toBe(true);
    expect(ruleFormCanSave(changed, CATEGORIES)).toBe(false);
  });

  it("a reload keeps the typed values, takes the new revision and runs the preview again", () => {
    const state = readyForm(openForm({ match: "FAKE TYPED" }));
    const reloaded = run(
      state,
      { type: "saveStart" },
      { type: "saveChanged" },
      { type: "reloaded", rule: storedRule({ revision: 7 }) },
    );
    expect(reloaded.revision).toBe(7);
    expect(reloaded.stale).toBe(false);
    expect(reloaded.draft).toEqual(state.draft);
    expect(reloaded.preview).toBeNull();
    expect(reloaded.generation).toBe(state.generation + 1);
    expect(ruleFormCanSave(reloaded, CATEGORIES)).toBe(false);
    expect(ruleFormCanSave(readyForm(reloaded), CATEGORIES)).toBe(true);
  });

  it("a rule that is gone ends the form with Save off and says so", () => {
    const state = readyForm(openForm());
    const gone = run(state, { type: "saveChanged" }, { type: "gone" });
    expect(gone.terminal).toBe(true);
    expect(gone.error).toBe(RULE_GONE_NOTE);
    expect(ruleFormCanSave(readyForm(gone), CATEGORIES)).toBe(false);
  });

  it("a rule that is no longer editable ends the form with Save off and says so", () => {
    const state = readyForm(openForm());
    const closed = run(state, { type: "saveChanged" }, { type: "reloaded", rule: storedRule({ editable: false, revision: 8 }) });
    expect(closed.terminal).toBe(true);
    expect(closed.error).toBe(RULE_NOT_EDITABLE_NOTE);
    expect(ruleFormCanSave(readyForm(closed), CATEGORIES)).toBe(false);
  });

  it("a failed reload keeps the stale note on screen and Save off", () => {
    const state = readyForm(openForm());
    const failed = run(state, { type: "saveChanged" }, { type: "reloadStart" }, { type: "reloadFailed" });
    expect(failed.error).toBe(RULE_RELOAD_FAILED_NOTE);
    expect(failed.stale).toBe(true);
    expect(failed.saving).toBe(false);
    expect(ruleFormCanSave(readyForm(failed), CATEGORIES)).toBe(false);
  });

  it("Retry after a failed reload reads the rule and then lets the preview run again", () => {
    const state = readyForm(openForm({ match: "FAKE TYPED" }));
    const failed = run(state, { type: "saveChanged" }, { type: "reloadStart" }, { type: "reloadFailed" });
    const retried = run(failed, { type: "reloadStart" }, { type: "reloaded", rule: storedRule({ revision: 9 }) });
    expect(retried.stale).toBe(false);
    expect(retried.error).toBe(RULE_CHANGED_NOTE);
    expect(retried.revision).toBe(9);
    expect(retried.draft).toEqual(state.draft);
  });

  it("a reload start locks Save while the rule is read", () => {
    const state = readyForm(openForm());
    expect(ruleFormCanSave(run(state, { type: "saveChanged" }, { type: "reloadStart" }), CATEGORIES)).toBe(false);
  });

  it("a gone answer from a preview or save ends the form, whatever it had typed", () => {
    const state = readyForm(openForm({ match: "FAKE TYPED" }));
    const gone = run(state, { type: "gone" });
    expect(gone.terminal).toBe(true);
    expect(gone.preview).toBeNull();
    expect(gone.draft.match).toBe("FAKE TYPED");
    expect(gone.error).toBe(RULE_GONE_NOTE);
  });
});

describe("edits", () => {
  it("an edit keeps the typed values and clears a plain error", () => {
    const state = run(openForm(), { type: "saveFailed", message: "invalid rule" });
    const edited = run(state, { type: "edit", draft: changeRuleDraft(state.draft, { match: "FAKE OTHER" }) });
    expect(edited.draft.match).toBe("FAKE OTHER");
    expect(edited.error).toBeNull();
  });

  it("an edit does not clear the reason a rule is terminal", () => {
    const gone = run(readyForm(openForm()), { type: "saveChanged" }, { type: "gone" });
    const edited = run(gone, { type: "edit", draft: changeRuleDraft(gone.draft, { match: "FAKE OTHER" }) });
    expect(edited.error).toBe(RULE_GONE_NOTE);
    expect(edited.terminal).toBe(true);
  });

  it("a draft that is not ready has no preview key", () => {
    const state = openForm({ result: "" });
    expect(previewKeyFor(state, CATEGORIES)).toBe("");
    expect(ruleFormCanSave(state, CATEGORIES)).toBe(false);
  });

  it("emptyRuleDraft has no preview key until it is complete", () => {
    const state = initialRuleForm(storedRule(), emptyRuleDraft());
    expect(previewKeyFor(state, CATEGORIES)).toBe("");
  });
});

describe("accepted preview answers", () => {
  it("gives two answers for the same draft different seq values", () => {
    const first = readyForm(openForm());
    const key = previewKeyFor(first, CATEGORIES);
    const again = run(first, { type: "previewReady", key, preview: preview({ changed: 2 }) });
    expect(first.preview?.status).toBe("ready");
    expect(again.preview?.status).toBe("ready");
    expect(again.preview?.key).toBe(first.preview?.key);
    expect(again.preview?.status === "ready" && first.preview?.status === "ready" ? again.preview.seq !== first.preview.seq : false).toBe(true);
  });

  it("ignores an answer for a key that is no longer current, so it takes no seq", () => {
    const state = openForm();
    const stale = run(state, { type: "retry" });
    const after = run(stale, { type: "previewReady", key: previewKeyFor(state, CATEGORIES), preview: preview() });
    expect(after.answers).toBe(stale.answers);
  });
});

describe("retry while a save is in flight or the form ended", () => {
  it("is ignored while saving", () => {
    const saving = run(openForm(), { type: "saveStart" });
    expect(run(saving, { type: "retry" })).toBe(saving);
  });

  it("is ignored once the form is terminal", () => {
    const gone = run(openForm(), { type: "gone" });
    expect(run(gone, { type: "retry" })).toBe(gone);
  });
});
