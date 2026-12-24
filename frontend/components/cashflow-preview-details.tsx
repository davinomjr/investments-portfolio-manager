"use client";

import { useEffect, useReducer, useRef } from "react";
import { Money } from "@/components/money";
import { previewCashflowRule } from "@/lib/cashflow-client";
import { formatBrl, formatMonthLong } from "@/lib/cashflow-format";
import { HOVER_BUTTON_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import {
  PREVIEW_LOADING_MORE,
  PREVIEW_MONTHS_TITLE,
  PREVIEW_ROWS_TITLE,
  PREVIEW_ROW_CHANGED,
  PREVIEW_ROW_MANUAL,
  PREVIEW_ROW_UNCHANGED,
  PREVIEW_SHOW_MORE,
  hasMoreRows,
  initialPreviewRows,
  monthFigures,
  nextPreviewPage,
  outcomeText,
  pageOutcome,
  reducePreviewRows,
  shouldApplyMoreAnswer,
} from "@/lib/cashflow-preview-rows";
import type { CashflowRulePreview, CashflowRulePreviewRow } from "@/lib/cashflow-types";

type PreviewRequest = Parameters<typeof previewCashflowRule>[0];

const SUMMARY_CLASS = "cursor-pointer text-sm font-medium";
const LIST_CLASS = "flex max-h-72 list-none flex-col gap-2 overflow-y-auto px-1";
const ITEM_CLASS = "flex min-w-0 flex-col gap-1 rounded-xl border border-white/10 bg-white/5 p-2 text-sm";
const TAG_CLASS = "inline-flex w-fit rounded-full border border-white/20 px-2 py-0.5 text-xs";
const BUTTON_CLASS = `rounded-2xl border border-white/20 px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:cursor-not-allowed disabled:opacity-50 ${HOVER_BUTTON_CLASS}`;

// Monthly figures and the matching rows, both collapsed by default. The rows list pages through the server's
// page and page size. The parent keys this by the accepted answer, so a new answer, even for the same draft, remounts it.
export function CashflowPreviewDetails({
  answerId,
  preview,
  request,
  onRerun,
}: {
  answerId: string;
  preview: CashflowRulePreview;
  request: PreviewRequest;
  onRerun: () => void;
}) {
  const [state, dispatch] = useReducer(reducePreviewRows, preview.rows, (rows) => initialPreviewRows(answerId, rows));
  // Read when an answer arrives, not when the request started: a closed list or a replaced answer ignores it.
  const mounted = useRef(false);
  const currentAnswerId = useRef(answerId);
  useEffect(() => {
    currentAnswerId.current = answerId;
  }, [answerId]);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  function applies(requestAnswerId: string): boolean {
    return shouldApplyMoreAnswer(mounted.current, currentAnswerId.current, requestAnswerId);
  }

  function showMore() {
    if (state.loading) return;
    const page = nextPreviewPage(state);
    dispatch({ type: "start", answerId });
    previewCashflowRule(request, page, state.pageSize)
      .then((data) => {
        if (!applies(answerId)) return;
        if (pageOutcome(state, data.rows.total) === "rerun") {
          onRerun();
          return;
        }
        dispatch({ type: "page", answerId, page, items: data.rows.items });
      })
      .catch(() => {
        if (applies(answerId)) dispatch({ type: "failed", answerId });
      });
  }

  return (
    <div className="flex min-w-0 flex-col gap-3">
      {preview.months.length > 0 ? (
        <details>
          <summary className={SUMMARY_CLASS}>{PREVIEW_MONTHS_TITLE}</summary>
          <ul className="mt-2 flex list-none flex-col gap-2 text-sm">
            {preview.months.map((month) => (
              <li key={month.month} className="flex min-w-0 flex-col gap-1 rounded-xl border border-white/10 bg-white/5 p-2">
                <span className="font-medium">{formatMonthLong(month.month)}</span>
                {monthFigures(month).map((figure) => (
                  <span key={figure.label} className="break-words">
                    {figure.label}: <Money>{formatBrl(figure.before)}</Money> → <Money>{formatBrl(figure.after)}</Money>
                  </span>
                ))}
              </li>
            ))}
          </ul>
        </details>
      ) : null}

      {state.total > 0 ? (
        <details>
          <summary className={SUMMARY_CLASS}>
            {PREVIEW_ROWS_TITLE} ({state.total})
          </summary>
          <div className="mt-2 flex flex-col gap-2">
            <ul className={LIST_CLASS}>
              {state.items.map((item) => (
                <PreviewRowItem key={item.id} item={item} />
              ))}
            </ul>
            {state.error !== null ? (
              <p role="alert" className="break-words text-sm text-rose-300">
                {state.error}
              </p>
            ) : null}
            {hasMoreRows(state) ? (
              <button type="button" onClick={showMore} disabled={state.loading} className={`${BUTTON_CLASS} self-start`}>
                {state.loading ? PREVIEW_LOADING_MORE : PREVIEW_SHOW_MORE}
              </button>
            ) : null}
          </div>
        </details>
      ) : null}
    </div>
  );
}

function PreviewRowItem({ item }: { item: CashflowRulePreviewRow }) {
  return (
    <li className={ITEM_CLASS}>
      <span className={`text-xs ${MUTED_TEXT_CLASS}`}>{item.date}</span>
      <span className="break-words font-medium">{item.description}</span>
      <div className="flex flex-wrap gap-2">
        <span className={TAG_CLASS}>{item.changed ? PREVIEW_ROW_CHANGED : PREVIEW_ROW_UNCHANGED}</span>
        {item.manual_edit ? <span className={TAG_CLASS}>{PREVIEW_ROW_MANUAL}</span> : null}
      </div>
      <span className="break-words">Becomes: {outcomeText(item.after)}</span>
      {item.changed ? <span className={`break-words text-xs ${MUTED_TEXT_CLASS}`}>Was: {outcomeText(item.before)}</span> : null}
    </li>
  );
}
