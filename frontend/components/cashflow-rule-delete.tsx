"use client";

import { useEffect, useReducer, useRef } from "react";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { deleteCashflowRule, fetchCashflowRules, previewCashflowRuleDelete } from "@/lib/cashflow-client";
import { RULE_DELETE_FAILED_MESSAGE, RULE_PREVIEW_FAILED_MESSAGE } from "@/lib/cashflow-messages";
import { isRuleChanged, isRuleGone } from "@/lib/cashflow-rule-form";
import {
  RULES_MANAGE_LABEL,
  canCloseRuleDelete,
  deleteSummaryFrom,
  deleteSummaryLines,
  initialRuleDelete,
  isUnconfirmedFailure,
  reduceRuleDelete,
} from "@/lib/cashflow-rules-manage";
import { ruleCardView } from "@/lib/cashflow-rules-page";
import { HOVER_BUTTON_CLASS, HOVER_TINT_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowRuleView } from "@/lib/cashflow-types";

const BUTTON_BASE_CLASS = "rounded-2xl border px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:cursor-not-allowed disabled:opacity-50";
const BUTTON_SECONDARY_CLASS = `${BUTTON_BASE_CLASS} border-white/20 ${HOVER_BUTTON_CLASS}`;
const BUTTON_DANGER_CLASS = `${BUTTON_BASE_CLASS} border-rose-300/60 bg-rose-500/15 text-rose-100 ${HOVER_TINT_CLASS}`;
const RETRY_BUTTON_CLASS = `rounded-full border border-white/30 px-3 py-1 text-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;

// Confirms one rule's delete. The preview runs on open and again after a rule changed elsewhere; Delete stays off until a preview is shown.
export function CashflowRuleDelete({
  rule,
  onClose,
  onDeleted,
  onListChanged,
}: {
  rule: CashflowRuleView;
  onClose: () => void;
  onDeleted: () => void;
  // Reloads the Rules page list when the rule changed or is gone.
  onListChanged: () => void;
}) {
  // The dialog's rule is the stored rule as last read; a reload replaces it, so the heading and revision follow it.
  const [state, dispatch] = useReducer(reduceRuleDelete, rule, initialRuleDelete);
  const ruleId = state.rule.id;
  const { status, generation } = state;
  // The page passes a new callback each render; the check must not restart for that.
  const listChangedRef = useRef(onListChanged);
  listChangedRef.current = onListChanged;

  // A check reads the rows the rule decides; it writes nothing and takes no revision.
  useEffect(() => {
    if (status !== "checking") return;
    let cancelled = false;
    previewCashflowRuleDelete(ruleId)
      .then((preview) => {
        if (cancelled) return;
        const summary = deleteSummaryFrom(preview);
        if (summary === null) dispatch({ type: "checkFailed", generation, message: RULES_MANAGE_LABEL.CHECK_FAILED });
        else dispatch({ type: "checked", generation, summary });
      })
      .catch((failure: unknown) => {
        if (cancelled) return;
        if (isRuleGone(failure)) {
          dispatch({ type: "gone" });
          listChangedRef.current();
          return;
        }
        dispatch({ type: "checkFailed", generation, message: RULE_PREVIEW_FAILED_MESSAGE });
      });
    return () => {
      cancelled = true;
    };
  }, [status, generation, ruleId]);

  // Reads the rule again after a 409, so the heading, the revision and the preview all come from the stored rule.
  function reloadRule() {
    return fetchCashflowRules()
      .then((list) => {
        const fresh = list.rules.find((candidate) => candidate.id === ruleId);
        if (fresh === undefined) dispatch({ type: "gone" });
        else dispatch({ type: "reloaded", rule: fresh });
      })
      .catch(() => dispatch({ type: "reloadFailed" }));
  }

  async function remove() {
    dispatch({ type: "deleteStart" });
    try {
      await deleteCashflowRule(ruleId, state.rule.revision);
      onDeleted();
    } catch (failure) {
      if (isRuleChanged(failure)) {
        dispatch({ type: "changed" });
        onListChanged();
        await reloadRule();
        return;
      }
      if (isRuleGone(failure)) {
        dispatch({ type: "gone" });
        onListChanged();
        return;
      }
      if (isUnconfirmedFailure(failure)) {
        dispatch({ type: "deleteUnconfirmed" });
        onListChanged();
        return;
      }
      dispatch({ type: "deleteFailed", message: RULE_DELETE_FAILED_MESSAGE });
    }
  }

  const deleting = status === "deleting";
  const lines = state.summary !== null ? deleteSummaryLines(state.summary) : [];
  const closePanel = () => {
    if (canCloseRuleDelete(state)) onClose();
  };

  const footer = (
    <div className="flex flex-wrap justify-end gap-2">
      <button type="button" onClick={closePanel} disabled={deleting} className={BUTTON_SECONDARY_CLASS}>
        {RULES_MANAGE_LABEL.CANCEL}
      </button>
      <button type="button" onClick={() => void remove()} disabled={status !== "ready"} className={BUTTON_DANGER_CLASS}>
        {RULES_MANAGE_LABEL.DELETE}
      </button>
    </div>
  );

  return (
    <CashflowSidePanel title={RULES_MANAGE_LABEL.RULE_DELETE_HEADING} onClose={closePanel} closeDisabled={deleting} footer={footer}>
      <div className="flex min-w-0 flex-col gap-4">
        <p className="break-words text-base font-semibold">{ruleCardView(state.rule).matchLine}</p>
        {status === "checking" ? (
          <p role="status" className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>
            {RULES_MANAGE_LABEL.CHECKING}
          </p>
        ) : null}
        {lines.length > 0 ? (
          <ul className="flex list-none flex-col gap-2">
            {lines.map((line) => (
              <li key={line} className="break-words text-sm">
                {line}
              </li>
            ))}
          </ul>
        ) : null}
        {state.error !== null ? (
          <p role="alert" className="break-words text-sm text-rose-200">
            {state.error}
          </p>
        ) : null}
        {status === "failed" ? (
          <button type="button" onClick={() => dispatch({ type: "retry" })} className={RETRY_BUTTON_CLASS}>
            {RULES_MANAGE_LABEL.RETRY}
          </button>
        ) : null}
      </div>
    </CashflowSidePanel>
  );
}
