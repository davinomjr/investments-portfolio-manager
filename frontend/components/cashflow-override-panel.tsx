"use client";

import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { useRouter } from "next/navigation";
import { CashflowApplySimilar } from "@/components/cashflow-apply-similar";
import { CashflowNewCategory } from "@/components/cashflow-new-category";
import { CashflowRuleForm } from "@/components/cashflow-rule-form";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { Money } from "@/components/money";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { CASHFLOW_SAVE_FAILED_MESSAGE } from "@/lib/cashflow-messages";
import { fetchCashflowRules, patchTransactionOverride } from "@/lib/cashflow-client";
import { rulesPageHref } from "@/lib/cashflow-rules-manage";
import { applySubmitPlan, committedNotice, overrideNoteText } from "@/lib/cashflow-apply-similar";
import { ruleDraftHint } from "@/lib/cashflow-rule-form";
import { useApplySimilar } from "@/lib/use-apply-similar";
import { formatBrl } from "@/lib/cashflow-format";
import { CONVERSION_LABEL, conversionView, noReaisText } from "@/lib/cashflow-conversion";
import { CHANGE_ONE_LABEL, decidedByRule, ruleNoticeText } from "@/lib/cashflow-rule-notice";
import {
  NEW_CATEGORY_LABEL,
  NEW_CATEGORY_VALUE,
  buildNewCategoryPatch,
  editNewCategoryName,
  existingSpendingCategory,
  isCategoryTaken,
  markNewCategoryTaken,
  newCategoryDraft,
  newCategoryHint,
  newCategoryOffered,
  newCategoryReady,
  type NewCategoryDraft,
} from "@/lib/cashflow-new-category";
import {
  KIND_LABEL,
  NATURAL_KIND,
  REVIEW_ACTION,
  buildOverridePatch,
  canSaveOverride,
  categoryHint,
  categoryOptions,
  categoryRequired,
  countedOnOtherSide,
  defaultCategoryOffered,
  formFromRow,
  moveTypeOptions,
  moveTypeRequired,
  monthOffsetOptions,
  formWithKind,
  reviewActionFor,
  UNTYPED_MOVE,
  type KindChoice,
  type MoveTypeChoice,
  type OverrideForm,
} from "@/lib/cashflow-override";
import {
  CONTROL_CLASS,
  FIELD_LABEL_CLASS,
  HOVER_AMBER_BUTTON_CLASS,
  HOVER_BUTTON_CLASS,
  MUTED_TEXT_CLASS,
  TEXT_BUTTON_CLASS,
} from "@/lib/cashflow-style";
import { OVERRIDE_KIND, type CashflowRuleView, type CashflowTransaction } from "@/lib/cashflow-types";

const PANEL_TITLE = "Edit transaction";
const BACK_LABEL = "Back to list";
const CANCEL_LABEL = "Cancel";
const SAVE_LABEL = "Save";
const MARK_REVIEWED_LABEL = "Mark Reviewed";
const MARK_UNREVIEWED_LABEL = "Mark Unreviewed";
const NO_CATEGORY_TEXT = "No category for this kind.";
const CHOOSE_CATEGORY_TEXT = "Choose a category";
const DEFAULT_CATEGORY_TEXT = "Default for this bucket";
const CHOOSE_TYPE_TEXT = "Choose a type";
const EDIT_RULE_LABEL = "Edit the rule";
const UNTYPED_MOVE_KEY = "untyped-move";
const COUNTED_OTHER_SIDE_TEXT = "Counted on the other side";
const KIND_CHOICES: KindChoice[] = [
  NATURAL_KIND,
  OVERRIDE_KIND.SPENDING,
  OVERRIDE_KIND.INCOME,
  OVERRIDE_KIND.MOVE,
  OVERRIDE_KIND.INVESTMENT_INCOME,
];

const BUTTON_BASE_CLASS =
  "rounded-2xl border px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:cursor-not-allowed disabled:opacity-50";
const BUTTON_SECONDARY_CLASS = `${BUTTON_BASE_CLASS} border-white/20 ${HOVER_BUTTON_CLASS}`;
const BUTTON_PRIMARY_CLASS = `${BUTTON_BASE_CLASS} border-amber-300/60 bg-amber-300/15 text-amber-100 ${HOVER_AMBER_BUTTON_CLASS}`;
const ERROR_TEXT_CLASS = "break-words text-sm text-rose-300";
const HINT_TEXT_CLASS = `break-words text-sm ${MUTED_TEXT_CLASS}`;

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : CASHFLOW_SAVE_FAILED_MESSAGE;
}

// The owner's edit form for one row. It owns the form state, so drill-down and search keep their
// own list state while it is open. Back and Cancel return to the list; a successful save does too.
export function CashflowOverridePanel({
  row,
  onClose,
  onBack,
}: {
  row: CashflowTransaction;
  onClose: () => void;
  // Set when the panel sits over a list: Back and a finished save return to that list.
  onBack?: () => void;
}) {
  const { categories, saved, refreshCategories } = useCashflowOverrides();
  const [form, setForm] = useState<OverrideForm>(() => formFromRow(row));
  // Set while the owner is typing a new spending category; null when a listed category is chosen.
  const [draft, setDraft] = useState<NewCategoryDraft | null>(null);
  const [overrideSaving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The checkbox and its rule save. Its save and the override save share the panel's busy state.
  const apply = useApplySimilar({
    row,
    form,
    newCategory: draft,
    categories,
    enabled: ruleNoticeText(row) === null,
    refreshCategories,
    onCategoryTaken: () => setDraft((current) => (current === null ? null : markNewCategoryTaken(current))),
  });
  const saving = overrideSaving || apply.saving;
  const [overrideRevealed, setOverrideRevealed] = useState(false);
  const kindRef = useRef<HTMLSelectElement>(null);
  // Focus moves to the first field the reveal shows, so a keyboard owner does not lose their place.
  useEffect(() => {
    if (overrideRevealed) kindRef.current?.focus();
  }, [overrideRevealed]);
  // The stored rule that decided this row, read for its Edit button. Null when unknown or not listed.
  const [decidingRule, setDecidingRule] = useState<CashflowRuleView | null>(null);
  const [ruleOpen, setRuleOpen] = useState(false);
  const router = useRouter();
  const idBase = useId();
  // A rule the form cannot express is edited on its card on the Rules page; the URL carries its id only.
  function editDecidingRule() {
    if (decidingRule === null) return;
    if (decidingRule.editable) setRuleOpen(true);
    else router.push(rulesPageHref(decidingRule.id));
  }
  // The panel's own exits: Back, Cancel, the X and Escape. The save path calls done directly.
  const done = onBack ?? onClose;
  const leave = () => {
    if (!saving) done();
  };
  const closeGuarded = () => {
    if (!saving) onClose();
  };
  const options = categoryOptions(form.kind, row.natural_kind, categories);
  const offered = newCategoryOffered(form.kind, row.natural_kind);
  const overrideCanSave = (draft !== null ? newCategoryReady(draft) : canSaveOverride(row, form, categories)) && !saving;
  const canSave = apply.checked ? apply.canSave : overrideCanSave;
  const overrideNote = overrideNoteText(apply.checked);
  // While a new name is typed, its length hint sits under the name field, so the footer shows none.
  // A reason under the box, or a new name's hint in its field, already says it: the footer then shows nothing.
  const hint = apply.checked
    ? apply.reason !== null || draft !== null
      ? null
      : ruleDraftHint(apply.draft, categories)
    : draft !== null
      ? null
      : categoryHint(row, form, categories);
  const draftHint = draft !== null ? newCategoryHint(draft) : null;
  const existing = draft !== null ? existingSpendingCategory(draft.name, categories) : null;
  const reviewAction = reviewActionFor(row, categories);
  const reviewLabel = reviewAction === REVIEW_ACTION.MARK_UNREVIEWED ? MARK_UNREVIEWED_LABEL : MARK_REVIEWED_LABEL;
  // Null when the server would refuse Mark Reviewed on this row, so the button is not offered.
  const noticeText = ruleNoticeText(row);
  // A rule-decided row hides its kind, category and type until the owner chooses to change this one.
  const fieldsHidden = noticeText !== null && !overrideRevealed;
  const conversion = conversionView(row);
  const reaisReason = noReaisText(row);
  const decidingRuleId = decidedByRule(row) ? row.rule_id : null;

  // Read the deciding rule only for a rule-decided row. A failed read hides the Edit button, nothing else.
  useEffect(() => {
    if (decidingRuleId === null) {
      setDecidingRule(null);
      return;
    }
    let cancelled = false;
    fetchCashflowRules()
      .then((list) => {
        if (!cancelled) setDecidingRule(list.rules.find((candidate) => candidate.id === decidingRuleId) ?? null);
      })
      .catch(() => {
        if (!cancelled) setDecidingRule(null);
      });
    return () => {
      cancelled = true;
    };
  }, [decidingRuleId]);

  function changeKind(kind: KindChoice) {
    setDraft(null);
    setForm(formWithKind(row, form, kind, categories));
  }

  function changeCategory(value: string) {
    if (value === NEW_CATEGORY_VALUE) {
      setDraft(newCategoryDraft());
      return;
    }
    setDraft(null);
    setForm({ ...form, category: value });
  }

  async function submit(action: (typeof REVIEW_ACTION)[keyof typeof REVIEW_ACTION]) {
    // Checked, Save is the one rule create the preview was run for; the override write is not sent at all.
    const plan = applySubmitPlan({
      checked: apply.checked,
      overrideCanSave,
      ruleCanSave: apply.canSave,
      body: apply.body,
      previewedKey: apply.previewedKey,
      key: apply.key,
    });
    if (plan.kind === "none") return;
    if (plan.kind === "rule") {
      await apply.save(plan.body, () => {
        saved();
        done();
      });
      return;
    }
    const patch =
      draft !== null ? buildNewCategoryPatch(row, form, action, categories, draft.name) : buildOverridePatch(row, form, action, categories);
    if (Object.keys(patch).length === 0) {
      done();
      return;
    }
    setSaving(true);
    setError(null);
    try {
      await patchTransactionOverride(row.id, patch);
      saved();
      done();
    } catch (failure) {
      setSaving(false);
      if (draft !== null && isCategoryTaken(failure)) {
        // The typed name stays. The page's list may be stale, so re-read the categories: the existing
        // one then shows with its Use button. The panel stays open and no refresh banner shows.
        setError(null);
        setDraft(markNewCategoryTaken(draft));
        void refreshCategories();
        return;
      }
      setError(errorText(failure));
    }
  }

  function useExisting(name: string) {
    setDraft(null);
    setForm({ ...form, category: name });
  }

  const monthId = `${idBase}-month`;
  const kindId = `${idBase}-kind`;
  const categoryId = `${idBase}-category`;
  const typeId = `${idBase}-type`;
  const typeNoteId = `${idBase}-type-note`;
  const hintId = `${idBase}-hint`;

  // Only the error of the save the box is set for shows: a rule error never stays after the box is cleared.
  const shownError = apply.checked ? apply.error : error;
  const footer: ReactNode = (
    <div className="flex flex-col gap-3">
      {shownError !== null ? (
        <p role="alert" className={ERROR_TEXT_CLASS}>
          {shownError}
        </p>
      ) : null}
      {hint !== null ? (
        <p id={hintId} className={HINT_TEXT_CLASS}>
          {hint}
        </p>
      ) : null}
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" onClick={leave} disabled={saving} className={BUTTON_SECONDARY_CLASS}>
          {CANCEL_LABEL}
        </button>
        {reviewAction !== null ? (
          <button
            type="button"
            onClick={() => submit(reviewAction)}
            disabled={!canSave || apply.checked}
            aria-describedby={hint !== null ? hintId : undefined}
            className={BUTTON_SECONDARY_CLASS}
          >
            {reviewLabel}
          </button>
        ) : null}
        <button type="button" onClick={() => submit(REVIEW_ACTION.SAVE)} disabled={!canSave} aria-describedby={hint !== null ? hintId : undefined} className={BUTTON_PRIMARY_CLASS}>
          {SAVE_LABEL}
        </button>
      </div>
    </div>
  );

  // The rule form replaces this panel. A saved rule changes many rows, so the panel closes and the lists reload.
  if (ruleOpen && decidingRule !== null) {
    return (
      <CashflowRuleForm
        rule={decidingRule}
        onBack={() => setRuleOpen(false)}
        onSaved={() => {
          saved();
          done();
        }}
      />
    );
  }

  return (
    <CashflowSidePanel title={PANEL_TITLE} onClose={closeGuarded} closeDisabled={saving} footer={footer}>
      {onBack ? (
        <button type="button" onClick={leave} disabled={saving} className={`mb-4 ${TEXT_BUTTON_CLASS} text-sm ${MUTED_TEXT_CLASS}`}>
          {BACK_LABEL}
        </button>
      ) : null}

      <dl className="grid grid-cols-2 gap-3">
        <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
          <dt className={FIELD_LABEL_CLASS}>Date</dt>
          <dd className="tabular-nums">{row.date}</dd>
        </div>
        <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
          <dt className={FIELD_LABEL_CLASS}>Amount</dt>
          <dd className="tabular-nums">
            <Money>{formatBrl(row.cents)}</Money>
          </dd>
        </div>
        {conversion !== null ? (
          <>
            <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
              <dt className={FIELD_LABEL_CLASS}>{CONVERSION_LABEL.FOREIGN_AMOUNT}</dt>
              <dd className="tabular-nums">
                <Money>{conversion.foreignText}</Money>
              </dd>
            </div>
            <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
              <dt className={FIELD_LABEL_CLASS}>{CONVERSION_LABEL.RATE}</dt>
              <dd className="break-words tabular-nums">
                {conversion.rateText}
                {conversion.provisional ? <span className={`block text-xs ${MUTED_TEXT_CLASS}`}>{CONVERSION_LABEL.PROVISIONAL}</span> : null}
              </dd>
            </div>
          </>
        ) : null}
        <div className="col-span-2 min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
          <dt className={FIELD_LABEL_CLASS}>Description</dt>
          <dd className="break-words">{row.description}</dd>
        </div>
        <div className="col-span-2 min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
          <dt className={FIELD_LABEL_CLASS}>Account</dt>
          <dd className="break-words">{row.account}</dd>
        </div>
      </dl>
      {reaisReason !== null ? <p className={`mt-3 break-words text-sm ${MUTED_TEXT_CLASS}`}>{reaisReason}</p> : null}

      <div className="mt-5 flex flex-col gap-4">
        {noticeText !== null ? (
          <div className="flex flex-col items-start gap-3 rounded-2xl border border-white/10 bg-white/5 p-3">
            <p className="break-words text-sm">{noticeText}</p>
            <div className="flex flex-wrap gap-2">
              {decidingRule !== null ? (
                <button type="button" onClick={editDecidingRule} disabled={saving} className={BUTTON_SECONDARY_CLASS}>
                  {EDIT_RULE_LABEL}
                </button>
              ) : null}
              {fieldsHidden ? (
                <button type="button" onClick={() => setOverrideRevealed(true)} disabled={saving} className={BUTTON_SECONDARY_CLASS}>
                  {CHANGE_ONE_LABEL}
                </button>
              ) : null}
            </div>
          </div>
        ) : null}

        {fieldsHidden ? null : (
          <>
            <div>
              <label htmlFor={kindId} className={FIELD_LABEL_CLASS}>
                Kind
              </label>
              <select
                id={kindId}
                ref={kindRef}
                value={form.kind}
                disabled={saving}
                onChange={(event) => changeKind(event.target.value as KindChoice)}
                className={CONTROL_CLASS}
              >
                {KIND_CHOICES.map((kind) => (
                  <option key={kind} value={kind} className="bg-[#1e2130]">
                    {KIND_LABEL[kind]}
                  </option>
                ))}
              </select>
            </div>

            <div>
              <label htmlFor={categoryId} className={FIELD_LABEL_CLASS}>
                Category
              </label>
              <select
                id={categoryId}
                value={draft !== null ? NEW_CATEGORY_VALUE : options.includes(form.category) ? form.category : ""}
                disabled={saving || (options.length === 0 && !offered)}
                onChange={(event) => changeCategory(event.target.value)}
                aria-describedby={hint !== null ? hintId : undefined}
                className={CONTROL_CLASS}
              >
                {options.length === 0 && !offered ? (
                  <option value="">{NO_CATEGORY_TEXT}</option>
                ) : (
                  <>
                    <option value="" disabled={!defaultCategoryOffered(row, form)}>
                      {categoryRequired(form.kind) ? CHOOSE_CATEGORY_TEXT : DEFAULT_CATEGORY_TEXT}
                    </option>
                    {options.map((name) => (
                      <option key={name} value={name} className="bg-[#1e2130]">
                        {name}
                      </option>
                    ))}
                    {offered ? (
                      <option value={NEW_CATEGORY_VALUE} className="bg-[#1e2130]">
                        {NEW_CATEGORY_LABEL}
                      </option>
                    ) : null}
                  </>
                )}
              </select>
              {draft !== null ? (
                <CashflowNewCategory
                  draft={draft}
                  existing={existing}
                  hint={draftHint}
                  disabled={saving}
                  onName={(name) => setDraft(editNewCategoryName(draft, name))}
                  onUseExisting={useExisting}
                  onBack={() => setDraft(null)}
                />
              ) : null}
            </div>

            {form.kind === OVERRIDE_KIND.MOVE ? (
              <div>
                <label htmlFor={typeId} className={FIELD_LABEL_CLASS}>
                  Type
                </label>
                <select
                  id={typeId}
                  value={form.moveType}
                  disabled={saving}
                  onChange={(event) => setForm({ ...form, moveType: event.target.value as MoveTypeChoice })}
                  aria-describedby={countedOnOtherSide(row, form.moveType) ? typeNoteId : undefined}
                  className={CONTROL_CLASS}
                >
                  {moveTypeRequired(row, form.kind) && form.moveType === UNTYPED_MOVE ? (
                    <option value="" disabled>
                      {CHOOSE_TYPE_TEXT}
                    </option>
                  ) : null}
                  {moveTypeOptions(row).map((option) => (
                    <option key={option.value || UNTYPED_MOVE_KEY} value={option.value} className="bg-[#1e2130]">
                      {option.label}
                    </option>
                  ))}
                </select>
                {countedOnOtherSide(row, form.moveType) ? (
                  <p id={typeNoteId} className={`mt-1 text-sm ${MUTED_TEXT_CLASS}`}>
                    {COUNTED_OTHER_SIDE_TEXT}
                  </p>
                ) : null}
              </div>
            ) : null}
          </>
        )}

        <div>
          <label htmlFor={monthId} className={FIELD_LABEL_CLASS}>
            Counts in Month
          </label>
          <select
            id={monthId}
            value={String(form.monthOffset)}
            disabled={saving}
            onChange={(event) => setForm({ ...form, monthOffset: Number(event.target.value) })}
            className={CONTROL_CLASS}
          >
            {monthOffsetOptions(row.date).map((option) => (
              <option key={option.offset} value={String(option.offset)} className="bg-[#1e2130]">
                {option.label}
              </option>
            ))}
          </select>
        </div>

        {noticeText === null ? (
          <CashflowApplySimilar
            checked={apply.checked}
            reason={apply.reason}
            notice={committedNotice(row)}
            match={apply.match}
            ready={apply.readyPreview}
            answerId={apply.answerId}
            request={apply.request}
            failedMessage={apply.failedMessage}
            hasBody={apply.hasBody}
            disabled={saving}
            onChecked={apply.setChecked}
            onMatch={apply.setMatch}
            onRetry={apply.retry}
          />
        ) : null}

        {overrideNote !== null ? <p className={`text-sm ${MUTED_TEXT_CLASS}`}>{overrideNote}</p> : null}
      </div>
    </CashflowSidePanel>
  );
}
