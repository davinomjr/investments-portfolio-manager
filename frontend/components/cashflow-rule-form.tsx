"use client";

import { useEffect, useId, useMemo, useReducer, useRef, type ReactNode } from "react";
import { CashflowNewCategory } from "@/components/cashflow-new-category";
import { CashflowPreviewDetails } from "@/components/cashflow-preview-details";
import { previewAnswerId } from "@/lib/cashflow-preview-rows";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { createCashflowRule, fetchCashflowRules, previewCashflowRule, updateCashflowRule } from "@/lib/cashflow-client";
import { CashflowFetchError, RULE_SAVE_FAILED_MESSAGE } from "@/lib/cashflow-messages";
import {
  NEW_CATEGORY_LABEL,
  NEW_CATEGORY_VALUE,
  editNewCategoryName,
  existingSpendingCategory,
  isCategoryTaken,
  newCategoryDraft,
  newCategoryHint,
  type NewCategoryDraft,
} from "@/lib/cashflow-new-category";
import {
  RULE_ACCOUNT,
  RULE_ACCOUNT_LABEL,
  RULE_DIRECTION,
  RULE_DIRECTION_LABEL,
  RULE_PREVIEW_DEBOUNCE_MS,
  RULE_PREVIEW_INCOMPLETE_TEXT,
  RULE_PREVIEW_PENDING_TEXT,
  RULE_RESULT,
  RULE_RESULT_LABEL,
  categoryOptionsFor,
  changeRuleDraft,
  draftFromRule,
  emptyRuleDraft,
  isRuleChanged,
  isRuleGone,
  offeredResults,
  otherSideNote,
  previewBody,
  previewErrorText,
  previewLines,
  previewMatchesDraft,
  ruleBody,
  ruleDraftHint,
  type RuleAccount,
  type RuleDirection,
  type RuleResult,
} from "@/lib/cashflow-rule-form";
import {
  initialCreateForm,
  initialRuleForm,
  previewKeyFor,
  reduceRuleForm,
  ruleFormCanSave,
  type RuleFormAction,
  type RuleFormState,
} from "@/lib/cashflow-rule-state";
import { CONTROL_CLASS, FIELD_LABEL_CLASS, HOVER_AMBER_BUTTON_CLASS, HOVER_BUTTON_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CashflowRulePreview, CashflowRuleView } from "@/lib/cashflow-types";

const PANEL_TITLE = "Edit Rule";
const CREATE_PANEL_TITLE = "New Rule";
const BACK_LABEL = "Back to Transaction";
const CANCEL_LABEL = "Cancel";
const SAVE_LABEL = "Save";
const RETRY_LABEL = "Retry";
const RELOAD_LABEL = "Reload Rule";
const PREVIEW_HEADING = "Preview";
const NOTE_TEXT = "A rule never changes a row you edited by hand.";
const NO_CATEGORY_TEXT = "No categories yet";
const CHOOSE_RESULT_TEXT = "Choose a result";
const CHOOSE_CATEGORY_TEXT = "Choose a category";

const BUTTON_BASE_CLASS =
  "rounded-2xl border px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:cursor-not-allowed disabled:opacity-50";
const BUTTON_SECONDARY_CLASS = `${BUTTON_BASE_CLASS} border-white/20 ${HOVER_BUTTON_CLASS}`;
const BUTTON_PRIMARY_CLASS = `${BUTTON_BASE_CLASS} border-amber-300/60 bg-amber-300/15 text-amber-100 ${HOVER_AMBER_BUTTON_CLASS}`;
const ERROR_TEXT_CLASS = "break-words text-sm text-rose-300";
const HINT_TEXT_CLASS = `break-words text-sm ${MUTED_TEXT_CLASS}`;
const CARD_CLASS = "min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3";

function errorText(error: unknown): string {
  if (error instanceof CashflowFetchError) return error.message;
  return RULE_SAVE_FAILED_MESSAGE;
}

// The form for one stored rule, or for a new rule when rule is null. The reducer in lib decides which responses
// count; this component only starts requests and shows the state. Save is on only for a ready draft with a preview of that draft.
export function CashflowRuleForm({
  rule,
  onBack,
  onSaved,
  onStale,
}: {
  rule: CashflowRuleView | null;
  onBack: () => void;
  onSaved: () => void;
  // Called when the rule is gone or changed elsewhere, so the list behind the form can be read again.
  onStale?: () => void;
}) {
  const { categories, refreshCategories } = useCashflowOverrides();
  const idBase = useId();
  const [state, dispatch] = useReducer(
    (current: RuleFormState, action: RuleFormAction) => reduceRuleForm(current, action, categories),
    undefined,
    () =>
      rule === null
        ? initialCreateForm(emptyRuleDraft())
        : initialRuleForm(rule, draftFromRule(rule, categories) ?? emptyRuleDraft()),
  );
  // The effect below must not re-run when the context hands over a new refresh function.
  const refreshRef = useRef(refreshCategories);
  refreshRef.current = refreshCategories;
  const staleRef = useRef(onStale);
  staleRef.current = onStale;

  const body = useMemo(() => ruleBody(state.draft, categories), [state.draft, categories]);
  const key = previewKeyFor(state, categories);
  const preview = state.preview;
  const ready = body !== null && previewMatchesDraft(preview, key) ? preview.preview : null;
  const failedMessage = body !== null && preview !== null && preview.status === "failed" && preview.key === key ? preview.message : null;
  const canSave = body !== null && ruleFormCanSave(state, categories);
  // Fields lock while a save or a reload is in flight, and for good once the rule is gone.
  const locked = state.saving || state.terminal;
  const draftHint = ruleDraftHint(state.draft, categories);
  const { draft } = state;
  const options = categoryOptionsFor(draft.result, categories);
  const offered = offeredResults(draft.account, draft.direction);
  const isNamedCategory = draft.result === RULE_RESULT.SPENDING || draft.result === RULE_RESULT.INCOME;
  const newCategoryOpen = draft.result === RULE_RESULT.SPENDING && draft.newCategory !== null;
  const existing = newCategoryOpen && draft.newCategory !== null ? existingSpendingCategory(draft.newCategory.name, categories) : null;
  const sideNote = draft.result === "" ? null : otherSideNote(draft.account, draft.direction, draft.result);
  const idHint = `${idBase}-hint`;
  const isEdit = state.ruleId !== null;

  // The preview runs once the owner pauses typing. Its answer is dropped by the reducer when the draft has moved on.
  useEffect(() => {
    if (body === null || state.terminal) return;
    const requestKey = key;
    let cancelled = false;
    const timer = setTimeout(() => {
      previewCashflowRule(previewBody(state.ruleId, body))
        .then((data) => {
          if (!cancelled) dispatch({ type: "previewReady", key: requestKey, preview: data });
        })
        .catch((failure: unknown) => {
          if (cancelled) return;
          if (isRuleGone(failure)) {
            dispatch({ type: "gone" });
            staleRef.current?.();
            return;
          }
          if (isCategoryTaken(failure)) {
            void refreshRef.current();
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
  }, [body, key, state.ruleId, state.terminal]);

  function setNewCategory(newCategory: NewCategoryDraft | null) {
    dispatch({ type: "edit", draft: { ...draft, newCategory, category: newCategory === null ? draft.category : "" } });
  }

  function chooseCategory(value: string) {
    if (value === NEW_CATEGORY_VALUE) {
      dispatch({ type: "edit", draft: { ...draft, category: "", newCategory: newCategoryDraft() } });
      return;
    }
    dispatch({ type: "edit", draft: { ...draft, category: value, newCategory: null } });
  }

  function useExisting(name: string) {
    dispatch({ type: "edit", draft: { ...draft, category: name, newCategory: null } });
  }

  // Escape, the X, Back and Cancel all leave through here, so none of them can close the form under a save in flight.
  function leave() {
    if (!state.saving) onBack();
  }

  async function save() {
    if (body === null || !ruleFormCanSave(state, categories)) return;
    dispatch({ type: "saveStart" });
    try {
      // A create names no rule and sends no revision; an edit sends the revision the owner last read.
      if (state.ruleId === null) await createCashflowRule(body);
      else await updateCashflowRule(state.ruleId, body, state.revision);
      onSaved();
    } catch (failure) {
      if (isRuleGone(failure)) {
        dispatch({ type: "gone" });
        staleRef.current?.();
        return;
      }
      if (draft.newCategory !== null && isCategoryTaken(failure)) {
        dispatch({ type: "saveTaken" });
        void refreshCategories();
        return;
      }
      if (isRuleChanged(failure)) {
        dispatch({ type: "saveChanged" });
        staleRef.current?.();
        await reloadRule();
        return;
      }
      dispatch({ type: "saveFailed", message: errorText(failure) });
    }
  }

  // A stale revision: read the rule again. A gone or no longer editable rule ends the form; otherwise the values stay and the preview runs again.
  async function reloadRule() {
    const id = state.ruleId;
    if (id === null) return;
    dispatch({ type: "reloadStart" });
    try {
      const list = await fetchCashflowRules();
      const stored = list.rules.find((candidate) => candidate.id === id);
      if (stored === undefined) dispatch({ type: "gone" });
      else dispatch({ type: "reloaded", rule: stored });
    } catch {
      dispatch({ type: "reloadFailed" });
    }
  }

  const footer: ReactNode = (
    <div className="flex flex-col gap-3">
      {state.error !== null ? (
        <p role="alert" className={ERROR_TEXT_CLASS}>
          {state.error}
        </p>
      ) : null}
      {state.stale && !state.terminal ? (
        <button type="button" onClick={reloadRule} disabled={state.saving} className={`${BUTTON_SECONDARY_CLASS} self-start`}>
          {RELOAD_LABEL}
        </button>
      ) : null}
      {draftHint !== null ? (
        <p id={idHint} className={HINT_TEXT_CLASS}>
          {draftHint}
        </p>
      ) : null}
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" onClick={leave} disabled={state.saving} className={BUTTON_SECONDARY_CLASS}>
          {CANCEL_LABEL}
        </button>
        <button type="button" onClick={save} disabled={!canSave} aria-describedby={draftHint !== null ? idHint : undefined} className={BUTTON_PRIMARY_CLASS}>
          {SAVE_LABEL}
        </button>
      </div>
    </div>
  );

  const matchId = `${idBase}-match`;
  const accountId = `${idBase}-account`;
  const directionId = `${idBase}-direction`;
  const resultId = `${idBase}-result`;
  const categoryId = `${idBase}-category`;

  return (
    <CashflowSidePanel title={isEdit ? PANEL_TITLE : CREATE_PANEL_TITLE} onClose={leave} closeDisabled={state.saving} footer={footer}>
      {isEdit ? (
        <button type="button" onClick={leave} disabled={state.saving} className={`mb-4 ${TEXT_BUTTON_CLASS} text-sm ${MUTED_TEXT_CLASS}`}>
          {BACK_LABEL}
        </button>
      ) : null}

      <div className="flex flex-col gap-4">
        <div>
          <label htmlFor={matchId} className={FIELD_LABEL_CLASS}>
            Match Text
          </label>
          <input
            id={matchId}
            type="text"
            value={draft.match}
            disabled={locked}
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            onChange={(event) => dispatch({ type: "edit", draft: changeRuleDraft(draft, { match: event.target.value }) })}
            className={CONTROL_CLASS}
          />
        </div>

        <div>
          <label htmlFor={accountId} className={FIELD_LABEL_CLASS}>
            Account
          </label>
          <select
            id={accountId}
            value={draft.account}
            disabled={locked}
            onChange={(event) => dispatch({ type: "edit", draft: changeRuleDraft(draft, { account: event.target.value as RuleAccount }) })}
            className={CONTROL_CLASS}
          >
            {Object.values(RULE_ACCOUNT).map((account) => (
              <option key={account} value={account} className="bg-[#1e2130]">
                {RULE_ACCOUNT_LABEL[account]}
              </option>
            ))}
          </select>
        </div>

        <div>
          <label htmlFor={directionId} className={FIELD_LABEL_CLASS}>
            Direction
          </label>
          <select
            id={directionId}
            value={draft.direction}
            disabled={locked}
            onChange={(event) => dispatch({ type: "edit", draft: changeRuleDraft(draft, { direction: event.target.value as RuleDirection }) })}
            className={CONTROL_CLASS}
          >
            {Object.values(RULE_DIRECTION).map((direction) => (
              <option key={direction || "any"} value={direction} className="bg-[#1e2130]">
                {RULE_DIRECTION_LABEL[direction]}
              </option>
            ))}
          </select>
        </div>

        <div>
          <label htmlFor={resultId} className={FIELD_LABEL_CLASS}>
            Result
          </label>
          <select
            id={resultId}
            value={draft.result}
            disabled={locked}
            onChange={(event) =>
              dispatch({ type: "edit", draft: changeRuleDraft(draft, { result: event.target.value as RuleResult, category: "", newCategory: null }) })
            }
            className={CONTROL_CLASS}
          >
            <option value="" disabled>
              {CHOOSE_RESULT_TEXT}
            </option>
            {offered.map((result) => (
              <option key={result} value={result} className="bg-[#1e2130]">
                {RULE_RESULT_LABEL[result]}
              </option>
            ))}
          </select>
          {sideNote !== null ? <p className={`mt-1 text-sm ${MUTED_TEXT_CLASS}`}>{sideNote}</p> : null}
        </div>

        {isNamedCategory ? (
          <div>
            <label htmlFor={categoryId} className={FIELD_LABEL_CLASS}>
              {draft.result === RULE_RESULT.SPENDING ? "Spending Category" : "Income Category"}
            </label>
            <select
              id={categoryId}
              value={newCategoryOpen ? NEW_CATEGORY_VALUE : options.includes(draft.category) ? draft.category : ""}
              disabled={locked || (options.length === 0 && draft.result === RULE_RESULT.INCOME)}
              onChange={(event) => chooseCategory(event.target.value)}
              className={CONTROL_CLASS}
            >
              <option value="" disabled>
                {options.length === 0 && draft.result === RULE_RESULT.INCOME ? NO_CATEGORY_TEXT : CHOOSE_CATEGORY_TEXT}
              </option>
              {options.map((name) => (
                <option key={name} value={name} className="bg-[#1e2130]">
                  {name}
                </option>
              ))}
              {draft.result === RULE_RESULT.SPENDING ? (
                <option value={NEW_CATEGORY_VALUE} className="bg-[#1e2130]">
                  {NEW_CATEGORY_LABEL}
                </option>
              ) : null}
            </select>
            {newCategoryOpen && draft.newCategory !== null ? (
              <CashflowNewCategory
                draft={draft.newCategory}
                existing={existing}
                hint={newCategoryHint(draft.newCategory)}
                disabled={locked}
                onName={(name) => setNewCategory(editNewCategoryName(draft.newCategory ?? newCategoryDraft(), name))}
                onUseExisting={useExisting}
                onBack={() => setNewCategory(null)}
              />
            ) : null}
          </div>
        ) : null}

        {state.terminal ? null : (
        <section aria-labelledby={`${idBase}-preview`} className={CARD_CLASS}>
          <h3 id={`${idBase}-preview`} className="text-sm font-semibold">
            {PREVIEW_HEADING}
          </h3>
          <PreviewBody
            hasBody={body !== null}
            ready={ready}
            answerId={previewMatchesDraft(preview, key) ? previewAnswerId(key, preview.seq) : ""}
            request={body === null ? null : previewBody(state.ruleId, body)}
            failedMessage={failedMessage}
            onRetry={() => dispatch({ type: "retry" })}
            disabled={locked}
          />
        </section>
        )}

        <p className={`text-sm ${MUTED_TEXT_CLASS}`}>{NOTE_TEXT}</p>
      </div>
    </CashflowSidePanel>
  );
}

// The preview's own states: incomplete draft, failed (the server's text and Retry), pending, or its summary.
// The footer never repeats these messages.
export function PreviewBody({
  hasBody,
  ready,
  answerId,
  request,
  failedMessage,
  onRetry,
  disabled,
}: {
  hasBody: boolean;
  ready: CashflowRulePreview | null;
  // Names the accepted answer ready came from ("" when none); the body re-requests its rows pages.
  answerId: string;
  request: Parameters<typeof previewCashflowRule>[0] | null;
  failedMessage: string | null;
  onRetry: () => void;
  disabled: boolean;
}) {
  if (!hasBody) return <p className={`mt-2 text-sm ${MUTED_TEXT_CLASS}`}>{RULE_PREVIEW_INCOMPLETE_TEXT}</p>;
  if (failedMessage !== null) {
    return (
      <div className="mt-2 flex flex-col items-start gap-2">
        <p role="alert" className={ERROR_TEXT_CLASS}>
          {failedMessage}
        </p>
        <button type="button" onClick={onRetry} disabled={disabled} className={BUTTON_SECONDARY_CLASS}>
          {RETRY_LABEL}
        </button>
      </div>
    );
  }
  if (ready === null) return <p className={`mt-2 text-sm ${MUTED_TEXT_CLASS}`}>{RULE_PREVIEW_PENDING_TEXT}</p>;
  return (
    <div className="mt-2 flex min-w-0 flex-col gap-3">
      <ul className="flex list-none flex-col gap-1 text-sm">
        {previewLines(ready).map((line) => (
          <li key={line} className="break-words">
            {line}
          </li>
        ))}
      </ul>
      {request === null ? null : <CashflowPreviewDetails key={answerId} answerId={answerId} preview={ready} request={request} onRerun={onRetry} />}
    </div>
  );
}
