import { useEffect, useReducer, useState } from "react";
import { createCashflowRule, previewCashflowRule } from "./cashflow-client";
import { CashflowFetchError, RULE_SAVE_FAILED_MESSAGE } from "./cashflow-messages";
import { isCategoryTaken, type NewCategoryDraft } from "./cashflow-new-category";
import type { OverrideForm } from "./cashflow-override";
import { RULE_PREVIEW_DEBOUNCE_MS, previewBody, previewErrorText, previewMatchesDraft, ruleBody, type RuleBody } from "./cashflow-rule-form";
import { initialCreateForm, previewKeyFor, reduceRuleForm, type RuleFormAction, type RuleFormState } from "./cashflow-rule-state";
import { similarBoxReason, similarCanSave, similarDraft, similarProbeBody } from "./cashflow-apply-similar";
import { previewAnswerId } from "./cashflow-preview-rows";
import type { CashflowRulePreview, CashflowTransaction, OverrideCategories } from "./cashflow-types";

export type ApplySimilarOptions = {
  row: CashflowTransaction;
  form: OverrideForm;
  newCategory: NewCategoryDraft | null;
  categories: OverrideCategories;
  // False for a row a stored rule decides: the box is not offered there.
  enabled: boolean;
  refreshCategories: () => Promise<void> | void;
  // The typed new category is taken: the form marks it so the existing one is offered.
  onCategoryTaken: () => void;
};

type ProbeState = { rowId: string; suggested: string | null; reason: string | null };

function saveErrorText(failure: unknown): string {
  return failure instanceof CashflowFetchError ? failure.message : RULE_SAVE_FAILED_MESSAGE;
}

// The state of "Apply to similar transactions" for one open row. The override form's values decide the result;
// the reducer and the client are the rule form's, so a preview counts only when it was run for this exact draft.
export function useApplySimilar({ row, form, newCategory, categories, enabled, refreshCategories, onCategoryTaken }: ApplySimilarOptions) {
  const [checked, setChecked] = useState(false);
  const [text, setText] = useState({ match: "", matchEdited: false });
  const [probe, setProbe] = useState<ProbeState | null>(null);
  const on = enabled && checked;
  const draft = similarDraft(row, form, categories, newCategory, text);
  const [state, dispatch] = useReducer(
    (current: RuleFormState, action: RuleFormAction) => reduceRuleForm(current, action, categories),
    draft,
    initialCreateForm,
  );
  const view: RuleFormState = { ...state, draft };
  const key = previewKeyFor(view, categories);
  const body = ruleBody(draft, categories);
  const preview = view.preview;
  const readyPreview: CashflowRulePreview | null = previewMatchesDraft(preview, key) ? preview.preview : null;
  const failedMessage = preview !== null && preview.status === "failed" && preview.key === key ? preview.message : null;
  const probeReason = probe !== null && probe.rowId === row.id ? probe.reason : null;
  const reason = similarBoxReason({ checked: on, row, draft, probeReason, preview: readyPreview });

  // The row's own reason and suggested text, read once per row. A failed probe leaves the box usable.
  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    previewCashflowRule(similarProbeBody(row))
      .then((data) => {
        if (!cancelled) setProbe({ rowId: row.id, suggested: data.suggested_match ?? null, reason: data.transaction_reason ?? null });
      })
      .catch(() => {
        if (!cancelled) setProbe(null);
      });
    return () => {
      cancelled = true;
    };
  }, [enabled, row]);

  // The suggested text fills an empty, unedited field once the box is on.
  useEffect(() => {
    const suggested = probe !== null && probe.rowId === row.id ? probe.suggested : null;
    if (!on || text.matchEdited || text.match !== "" || suggested === null) return;
    setText({ match: suggested, matchEdited: false });
  }, [on, probe, row.id, text]);

  // The reducer's draft follows the props, so a preview answer is judged against the draft on screen.
  useEffect(() => {
    if (JSON.stringify(state.draft) !== JSON.stringify(draft)) dispatch({ type: "edit", draft });
  });

  // The preview runs once the owner pauses. The key names the exact draft, so a later change drops this answer.
  useEffect(() => {
    if (!on || body === null) return;
    const requestKey = key;
    let cancelled = false;
    const timer = setTimeout(() => {
      previewCashflowRule(previewBody(null, body))
        .then((data) => {
          if (!cancelled) dispatch({ type: "previewReady", key: requestKey, preview: data });
        })
        .catch((failure: unknown) => {
          if (cancelled) return;
          if (isCategoryTaken(failure)) {
            void refreshCategories();
            onCategoryTaken();
            dispatch({ type: "previewTaken", key: requestKey });
            return;
          }
          dispatch({ type: "previewFailed", key: requestKey, message: previewErrorText(failure) });
        });
    }, RULE_PREVIEW_DEBOUNCE_MS);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
    // The key holds the whole body, so the body this render built is the one the effect sends.
  }, [on, key]);

  const canSave = similarCanSave(view, categories, reason);

  // Save creates the rule the caller's plan names and applies it to the row; a 409 for the typed category marks it, and any failure keeps the values.
  async function save(sent: RuleBody, onSaved: () => void) {
    if (!canSave) return;
    dispatch({ type: "saveStart" });
    try {
      await createCashflowRule(sent);
      onSaved();
    } catch (failure) {
      if (draft.newCategory !== null && isCategoryTaken(failure)) {
        dispatch({ type: "saveTaken" });
        void refreshCategories();
        onCategoryTaken();
        return;
      }
      dispatch({ type: "saveFailed", message: saveErrorText(failure) });
    }
  }

  return {
    checked: on,
    draft,
    setChecked: (next: boolean) => setChecked(next),
    match: text.match,
    setMatch: (match: string) => setText({ match, matchEdited: true }),
    reason,
    readyPreview,
    failedMessage,
    hasBody: body !== null,
    saving: state.saving,
    error: state.error,
    canSave,
    body,
    key,
    // The accepted answer shown, "" when none; a new answer, even for the same draft, changes it.
    answerId: previewMatchesDraft(preview, key) ? previewAnswerId(key, preview.seq) : "",
    // The body that re-requests this draft's rows pages; null while the draft is incomplete.
    request: body === null ? null : previewBody(null, body),
    previewedKey: preview?.key ?? null,
    retry: () => dispatch({ type: "retry" }),
    save,
  };
}
