import { markNewCategoryTaken } from "./cashflow-new-category";
import {
  RULE_CHANGED_NOTE,
  RULE_GONE_NOTE,
  RULE_NOT_EDITABLE_NOTE,
  RULE_RELOAD_FAILED_NOTE,
  draftKey,
  ruleBody,
  saveEnabled,
  type PreviewState,
  type RuleDraft,
} from "./cashflow-rule-form";
import type { CashflowRulePreview, CashflowRuleView, OverrideCategories } from "./cashflow-types";

// The state of one open rule form. Responses are accepted only for the draft that asked for them.
export type RuleFormState = {
  // Null for a create, which has no stored rule yet.
  ruleId: string | null;
  draft: RuleDraft;
  revision: number;
  // Counts reloads and preview retries. It is part of the preview key, so each one runs the preview again.
  generation: number;
  // Counts accepted preview answers; each one gets its own seq, even for the same key.
  answers: number;
  preview: PreviewState | null;
  saving: boolean;
  // Set after a stale revision until the rule is read again: Save stays off.
  stale: boolean;
  // Set when the rule is gone or no longer editable: nothing more can be saved from this form.
  terminal: boolean;
  error: string | null;
};

export type RuleFormAction =
  | { type: "edit"; draft: RuleDraft }
  | { type: "previewReady"; key: string; preview: CashflowRulePreview }
  | { type: "previewFailed"; key: string; message: string }
  | { type: "previewTaken"; key: string }
  | { type: "retry" }
  | { type: "saveStart" }
  | { type: "saveFailed"; message: string }
  | { type: "saveTaken" }
  | { type: "saveChanged" }
  | { type: "gone" }
  | { type: "reloadStart" }
  | { type: "reloaded"; rule: CashflowRuleView }
  | { type: "reloadFailed" };

export function initialRuleForm(rule: CashflowRuleView, draft: RuleDraft): RuleFormState {
  return {
    ruleId: rule.id,
    draft,
    revision: rule.revision,
    generation: 0,
    answers: 0,
    preview: null,
    saving: false,
    stale: false,
    terminal: false,
    error: null,
  };
}

// The state of a create that applies to one transaction. Its draft carries the row, so its preview key names the row.
export function initialCreateForm(draft: RuleDraft): RuleFormState {
  return { ruleId: null, draft, revision: 0, generation: 0, answers: 0, preview: null, saving: false, stale: false, terminal: false, error: null };
}

// The key of the draft as it stands, or "" when the draft is not ready to preview.
export function previewKeyFor(state: RuleFormState, categories: OverrideCategories): string {
  const body = ruleBody(state.draft, categories);
  return body === null ? "" : `${state.generation}|${draftKey(state.ruleId, body)}`;
}

// Save is on only for a ready draft with a preview of that draft, and no save, stale revision or terminal state.
export function ruleFormCanSave(state: RuleFormState, categories: OverrideCategories): boolean {
  if (state.terminal || state.stale) return false;
  return saveEnabled(state.draft, categories, state.preview, previewKeyFor(state, categories), state.saving);
}

// Whether the preview for this key is still the one the form is waiting on.
function isCurrent(state: RuleFormState, key: string, categories: OverrideCategories): boolean {
  return key !== "" && key === previewKeyFor(state, categories);
}

export function reduceRuleForm(state: RuleFormState, action: RuleFormAction, categories: OverrideCategories): RuleFormState {
  switch (action.type) {
    case "edit":
      return { ...state, draft: action.draft, error: state.terminal ? state.error : null };
    case "previewReady":
      if (!isCurrent(state, action.key, categories)) return state;
      const seq = state.answers + 1;
      return { ...state, answers: seq, preview: { key: action.key, seq, status: "ready", preview: action.preview } };
    case "previewFailed":
      if (!isCurrent(state, action.key, categories)) return state;
      return { ...state, preview: { key: action.key, status: "failed", message: action.message } };
    case "previewTaken": {
      if (!isCurrent(state, action.key, categories) || state.draft.newCategory === null) return state;
      return { ...state, preview: null, draft: { ...state.draft, newCategory: markNewCategoryTaken(state.draft.newCategory) } };
    }
    case "retry":
      // A retry while a save is in flight or the form has ended would start a preview that no screen can use.
      if (state.saving || state.terminal) return state;
      return { ...state, generation: state.generation + 1, preview: null, error: null };
    case "saveStart":
      return { ...state, saving: true, error: null };
    case "saveFailed":
      return { ...state, saving: false, error: action.message };
    case "saveTaken":
      return {
        ...state,
        saving: false,
        error: null,
        draft: state.draft.newCategory === null ? state.draft : { ...state.draft, newCategory: markNewCategoryTaken(state.draft.newCategory) },
      };
    case "saveChanged":
      return { ...state, saving: false, stale: true, error: RULE_CHANGED_NOTE };
    case "gone":
      return { ...state, saving: false, terminal: true, stale: true, preview: null, error: RULE_GONE_NOTE };
    case "reloadStart":
      return { ...state, saving: true };
    case "reloaded": {
      if (!action.rule.editable) {
        return { ...state, saving: false, terminal: true, stale: true, preview: null, error: RULE_NOT_EDITABLE_NOTE };
      }
      return {
        ...state,
        saving: false,
        stale: false,
        revision: action.rule.revision,
        generation: state.generation + 1,
        preview: null,
        error: RULE_CHANGED_NOTE,
      };
    }
    case "reloadFailed":
      return { ...state, saving: false, error: RULE_RELOAD_FAILED_NOTE };
  }
}
