"use client";

import { useEffect, useId, useMemo, useState, type ReactNode } from "react";
import { CashflowNewCategory } from "@/components/cashflow-new-category";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { fetchCashflowRules, previewCashflowRule, updateCashflowRule } from "@/lib/cashflow-client";
import { CASHFLOW_LOAD_FAILED_MESSAGE, CashflowFetchError, RULE_PREVIEW_FAILED_MESSAGE, RULE_SAVE_FAILED_MESSAGE } from "@/lib/cashflow-messages";
import {
  NEW_CATEGORY_LABEL,
  NEW_CATEGORY_VALUE,
  editNewCategoryName,
  existingSpendingCategory,
  isCategoryTaken,
  markNewCategoryTaken,
  newCategoryDraft,
  newCategoryHint,
  type NewCategoryDraft,
} from "@/lib/cashflow-new-category";
import {
  RULE_ACCOUNT,
  RULE_ACCOUNT_LABEL,
  RULE_CHANGED_NOTE,
  RULE_DIRECTION,
  RULE_DIRECTION_LABEL,
  RULE_GONE_NOTE,
  RULE_PREVIEW_DEBOUNCE_MS,
  RULE_PREVIEW_INCOMPLETE_TEXT,
  RULE_PREVIEW_PENDING_TEXT,
  RULE_RESULT,
  RULE_RESULT_LABEL,
  changeRuleDraft,
  categoryOptionsFor,
  countedOnOtherSide,
  draftFromRule,
  draftKey,
  emptyRuleDraft,
  isRuleChanged,
  offeredResults,
  previewBody,
  previewLines,
  previewMatchesDraft,
  ruleBody,
  ruleDraftHint,
  saveEnabled,
  type PreviewState,
  type RuleAccount,
  type RuleDirection,
  type RuleDraft,
  type RuleResult,
} from "@/lib/cashflow-rule-form";
import { CONTROL_CLASS, FIELD_LABEL_CLASS, HOVER_AMBER_BUTTON_CLASS, HOVER_BUTTON_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CashflowRulePreview, CashflowRuleView } from "@/lib/cashflow-types";

const PANEL_TITLE = "Edit Rule";
const BACK_LABEL = "Back to Transaction";
const CANCEL_LABEL = "Cancel";
const SAVE_LABEL = "Save";
const PREVIEW_HEADING = "Preview";
const NOTE_TEXT = "A rule never changes a row you edited by hand.";
const COUNTED_OTHER_SIDE_TEXT = "Counted on the other side";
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

// The form for one editable stored rule. It keeps the typed values on every failure, a 409 included.
// Save is enabled only while a preview of the exact draft has come back.
export function CashflowRuleForm({
  rule,
  onBack,
  onSaved,
}: {
  rule: CashflowRuleView;
  onBack: () => void;
  onSaved: () => void;
}) {
  const { categories, refreshCategories } = useCashflowOverrides();
  const idBase = useId();
  const [draft, setDraft] = useState<RuleDraft>(() => draftFromRule(rule, categories) ?? emptyRuleDraft());
  const [revision, setRevision] = useState(rule.revision);
  // Bumped after a 409 so the preview runs again on the reloaded rule, even though the text did not change.
  const [run, setRun] = useState(0);
  const [preview, setPreview] = useState<PreviewState | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const body = useMemo(() => ruleBody(draft, categories), [draft, categories]);
  const key = body === null ? "" : `${run}|${draftKey(rule.id, body)}`;

  // Debounced: a preview runs once the owner pauses typing. A result for an older draft is dropped.
  useEffect(() => {
    if (body === null) return;
    const requestKey = key;
    let cancelled = false;
    const timer = setTimeout(() => {
      previewCashflowRule(previewBody(rule.id, body))
        .then((data) => {
          if (!cancelled) setPreview({ key: requestKey, status: "ready", preview: data });
        })
        .catch(() => {
          if (!cancelled) setPreview({ key: requestKey, status: "failed" });
        });
    }, RULE_PREVIEW_DEBOUNCE_MS);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [body, key, rule.id]);

  const canSave = body !== null && saveEnabled(draft, categories, preview, key, saving);
  const current = body !== null && previewMatchesDraft(preview, key) ? preview : null;
  const failed = body !== null && preview !== null && preview.key === key && preview.status === "failed";
  // Says why Save is off: the draft's own gap first, then the preview that has not come back or failed.
  const hint = ruleDraftHint(draft, categories) ?? (body !== null && !canSave && !saving ? (failed ? RULE_PREVIEW_FAILED_MESSAGE : RULE_PREVIEW_PENDING_TEXT) : null);
  const options = categoryOptionsFor(draft.result, categories);
  const offered = offeredResults(draft.account, draft.direction);
  const isNamedCategory = draft.result === RULE_RESULT.SPENDING || draft.result === RULE_RESULT.INCOME;
  const newCategoryOpen = draft.result === RULE_RESULT.SPENDING && draft.newCategory !== null;
  const existing = newCategoryOpen && draft.newCategory !== null ? existingSpendingCategory(draft.newCategory.name, categories) : null;
  const hintId = `${idBase}-hint`;

  function setNewCategory(newCategory: NewCategoryDraft | null) {
    setDraft({ ...draft, newCategory, category: newCategory === null ? draft.category : "" });
  }

  function chooseCategory(value: string) {
    if (value === NEW_CATEGORY_VALUE) {
      setDraft({ ...draft, category: "", newCategory: newCategoryDraft() });
      return;
    }
    setDraft({ ...draft, category: value, newCategory: null });
  }

  function useExisting(name: string) {
    setDraft({ ...draft, category: name, newCategory: null });
  }

  async function save() {
    if (body === null || !canSave) return;
    setSaving(true);
    setError(null);
    try {
      await updateCashflowRule(rule.id, body, revision);
      onSaved();
    } catch (failure) {
      setSaving(false);
      if (draft.newCategory !== null && isCategoryTaken(failure)) {
        setDraft({ ...draft, newCategory: markNewCategoryTaken(draft.newCategory) });
        void refreshCategories();
        return;
      }
      if (isRuleChanged(failure)) {
        await reloadRule();
        return;
      }
      setError(errorText(failure));
    }
  }

  // A stale revision: read the rule again, keep the typed values, and run the preview again.
  async function reloadRule() {
    setError(RULE_CHANGED_NOTE);
    try {
      const list = await fetchCashflowRules();
      const stored = list.rules.find((candidate) => candidate.id === rule.id);
      if (stored === undefined) {
        setError(RULE_GONE_NOTE);
        return;
      }
      setRevision(stored.revision);
      setRun((value) => value + 1);
    } catch {
      setError(CASHFLOW_LOAD_FAILED_MESSAGE);
    }
  }

  const footer: ReactNode = (
    <div className="flex flex-col gap-3">
      {error !== null ? (
        <p role="alert" className={ERROR_TEXT_CLASS}>
          {error}
        </p>
      ) : null}
      {hint !== null ? (
        <p id={hintId} className={HINT_TEXT_CLASS}>
          {hint}
        </p>
      ) : null}
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" onClick={onBack} disabled={saving} className={BUTTON_SECONDARY_CLASS}>
          {CANCEL_LABEL}
        </button>
        <button type="button" onClick={save} disabled={!canSave} aria-describedby={hint !== null ? hintId : undefined} className={BUTTON_PRIMARY_CLASS}>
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
    <CashflowSidePanel title={PANEL_TITLE} onClose={onBack} closeDisabled={saving} footer={footer}>
      <button type="button" onClick={onBack} disabled={saving} className={`mb-4 ${TEXT_BUTTON_CLASS} text-sm ${MUTED_TEXT_CLASS}`}>
        {BACK_LABEL}
      </button>

      <div className="flex flex-col gap-4">
        <div>
          <label htmlFor={matchId} className={FIELD_LABEL_CLASS}>
            Match Text
          </label>
          <input
            id={matchId}
            type="text"
            value={draft.match}
            disabled={saving}
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            onChange={(event) => setDraft(changeRuleDraft(draft, { match: event.target.value }))}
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
            disabled={saving}
            onChange={(event) => setDraft(changeRuleDraft(draft, { account: event.target.value as RuleAccount }))}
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
            disabled={saving}
            onChange={(event) => setDraft(changeRuleDraft(draft, { direction: event.target.value as RuleDirection }))}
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
            disabled={saving}
            onChange={(event) => setDraft(changeRuleDraft(draft, { result: event.target.value as RuleResult, category: "", newCategory: null }))}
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
          {draft.result !== "" && countedOnOtherSide(draft.account, draft.direction, draft.result) ? (
            <p className={`mt-1 text-sm ${MUTED_TEXT_CLASS}`}>{COUNTED_OTHER_SIDE_TEXT}</p>
          ) : null}
        </div>

        {isNamedCategory ? (
          <div>
            <label htmlFor={categoryId} className={FIELD_LABEL_CLASS}>
              {draft.result === RULE_RESULT.SPENDING ? "Spending Category" : "Income Category"}
            </label>
            <select
              id={categoryId}
              value={newCategoryOpen ? NEW_CATEGORY_VALUE : options.includes(draft.category) ? draft.category : ""}
              disabled={saving || (options.length === 0 && draft.result === RULE_RESULT.INCOME)}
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
                disabled={saving}
                onName={(name) => setNewCategory(editNewCategoryName(draft.newCategory ?? newCategoryDraft(), name))}
                onUseExisting={useExisting}
                onBack={() => setNewCategory(null)}
              />
            ) : null}
          </div>
        ) : null}

        <section aria-labelledby={`${idBase}-preview`} className={CARD_CLASS}>
          <h3 id={`${idBase}-preview`} className="text-sm font-semibold">
            {PREVIEW_HEADING}
          </h3>
          <PreviewBody
            hasBody={body !== null}
            current={current}
            failed={failed}
            account={draft.account}
            direction={draft.direction}
            result={draft.result}
          />
        </section>

        <p className={`text-sm ${MUTED_TEXT_CLASS}`}>{NOTE_TEXT}</p>
      </div>
    </CashflowSidePanel>
  );
}

function PreviewBody({
  hasBody,
  current,
  failed,
  account,
  direction,
  result,
}: {
  hasBody: boolean;
  current: { preview: CashflowRulePreview } | null;
  failed: boolean;
  account: RuleAccount;
  direction: RuleDirection;
  result: RuleResult | "";
}) {
  if (!hasBody) return <p className={`mt-2 text-sm ${MUTED_TEXT_CLASS}`}>{RULE_PREVIEW_INCOMPLETE_TEXT}</p>;
  if (failed) return <p role="alert" className={`mt-2 ${ERROR_TEXT_CLASS}`}>{RULE_PREVIEW_FAILED_MESSAGE}</p>;
  if (current === null) return <p className={`mt-2 text-sm ${MUTED_TEXT_CLASS}`}>{RULE_PREVIEW_PENDING_TEXT}</p>;
  const { preview } = current;
  return (
    <div className="mt-2 flex flex-col gap-2 text-sm">
      <ul className="flex list-none flex-col gap-1">
        {previewLines(preview).map((line) => (
          <li key={line} className="break-words">
            {line}
          </li>
        ))}
      </ul>
      {countedOnOtherSide(account, direction, result) ? <p className={MUTED_TEXT_CLASS}>{COUNTED_OTHER_SIDE_TEXT}</p> : null}
    </div>
  );
}
