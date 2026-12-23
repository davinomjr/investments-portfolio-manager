"use client";

import { useId } from "react";
import { PreviewBody } from "@/components/cashflow-rule-form";
import { previewCashflowRule } from "@/lib/cashflow-client";
import { APPLY_SIMILAR_LABEL, APPLY_SIMILAR_MATCH_LABEL } from "@/lib/cashflow-apply-similar";
import { CONTROL_CLASS, FIELD_LABEL_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowRulePreview } from "@/lib/cashflow-types";

const PREVIEW_HEADING = "Preview";
const CARD_CLASS = "flex min-w-0 flex-col gap-3 rounded-2xl border border-white/10 bg-white/5 p-3";

// The checkbox under the override fields, and while it is on, the text and the preview for the rule it would save.
// The reason sits under the box whenever the row or the chosen result cannot take a rule.
export function CashflowApplySimilar({
  checked,
  reason,
  notice,
  match,
  ready,
  previewKey,
  request,
  failedMessage,
  hasBody,
  disabled,
  onChecked,
  onMatch,
  onRetry,
}: {
  checked: boolean;
  reason: string | null;
  notice: string | null;
  match: string;
  ready: CashflowRulePreview | null;
  previewKey: string;
  request: Parameters<typeof previewCashflowRule>[0] | null;
  failedMessage: string | null;
  hasBody: boolean;
  disabled: boolean;
  onChecked: (checked: boolean) => void;
  onMatch: (match: string) => void;
  onRetry: () => void;
}) {
  const idBase = useId();
  const boxId = `${idBase}-box`;
  const reasonId = `${idBase}-reason`;
  const matchId = `${idBase}-match`;
  const previewId = `${idBase}-preview`;

  return (
    <div className={CARD_CLASS}>
      <div className="flex items-start gap-3">
        <input
          id={boxId}
          type="checkbox"
          checked={checked}
          disabled={disabled || (reason !== null && !checked)}
          aria-describedby={reason !== null ? reasonId : undefined}
          onChange={(event) => onChecked(event.target.checked)}
          className="mt-0.5 h-5 w-5 shrink-0 accent-amber-300"
        />
        <label htmlFor={boxId} className="break-words text-sm font-medium">
          {APPLY_SIMILAR_LABEL}
        </label>
      </div>
      {reason !== null ? (
        <p id={reasonId} className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>
          {reason}
        </p>
      ) : null}
      {notice !== null ? <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{notice}</p> : null}

      {checked ? (
        <>
          <div>
            <label htmlFor={matchId} className={FIELD_LABEL_CLASS}>
              {APPLY_SIMILAR_MATCH_LABEL}
            </label>
            <input
              id={matchId}
              type="text"
              value={match}
              disabled={disabled}
              autoComplete="off"
              autoCapitalize="characters"
              spellCheck={false}
              onChange={(event) => onMatch(event.target.value)}
              className={CONTROL_CLASS}
            />
          </div>
          <section aria-labelledby={previewId}>
            <h3 id={previewId} className="text-sm font-semibold">
              {PREVIEW_HEADING}
            </h3>
            <PreviewBody
              hasBody={hasBody}
              ready={ready}
              previewKey={previewKey}
              request={request}
              failedMessage={failedMessage}
              onRetry={onRetry}
              disabled={disabled}
            />
          </section>
        </>
      ) : null}
    </div>
  );
}
