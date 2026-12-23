"use client";

import { useEffect, useState } from "react";
import { sectionTitleId } from "@/components/cashflow-section";
import { Money } from "@/components/money";
import { moreText } from "@/lib/cashflow-drilldown";
import { fetchCashflowReview } from "@/lib/cashflow-client";
import {
  REVIEW_LABEL,
  REVIEW_PAGE_SIZE,
  REVIEW_SECTION_NUMBER,
  REVIEW_TAB_ALL,
  reviewReasonFor,
  reviewRowView,
  reviewTabs,
  type ReviewRowView,
  type ReviewTab,
} from "@/lib/cashflow-review";
import { BODY_CELL_CLASS, CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, HEADER_CELL_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CashflowReviewItem, Review } from "@/lib/cashflow-types";

const TAB_BASE_CLASS =
  "whitespace-nowrap rounded-full border px-3 py-1.5 text-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-white";
const TAB_IDLE_CLASS = `${TAB_BASE_CLASS} border-white/15 text-white/75 hover:border-white/30`;
const TAB_ACTIVE_CLASS = `${TAB_BASE_CLASS} border-amber-300/60 bg-amber-300/15 text-amber-100`;
const TAB_COUNT_CLASS = "ml-1.5 tabular-nums text-white/55";
const HEADER_LEFT_CLASS = `whitespace-nowrap px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`;
const LEFT_CELL_CLASS = `whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-left`;
const STICKY_CELL_CLASS = `${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left whitespace-nowrap`;
const STATE_TEXT_CLASS = `break-words text-sm ${MUTED_TEXT_CLASS}`;
const ERROR_TEXT_CLASS = "break-words text-sm text-rose-300";

type QueueState = {
  items: CashflowReviewItem[];
  total: number;
  page: number;
  status: "loading" | "ready" | "error";
  loadingMore: boolean;
  error: string | null;
};

const INITIAL_QUEUE: QueueState = { items: [], total: 0, page: 0, status: "loading", loadingMore: false, error: null };

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : REVIEW_LABEL.LOAD_FAILED;
}

// The section's tabs and queue. The queue is keyed by the tab and the summary, so a new
// override save (which changes the summary) remounts it and fetches the queue again.
export function CashflowReview({
  review,
  onSelect,
}: {
  review: Review;
  onSelect?: (item: CashflowReviewItem) => void;
}) {
  const [tab, setTab] = useState<ReviewTab>(REVIEW_TAB_ALL);
  const tabs = reviewTabs(review);
  const queueKey = `${tab}|${JSON.stringify(review)}`;

  return (
    <>
      <div role="group" aria-label={REVIEW_LABEL.TAB_GROUP} className="flex min-w-0 flex-wrap gap-2">
        {tabs.map((item) => (
          <button
            key={item.tab}
            type="button"
            aria-pressed={item.tab === tab}
            onClick={() => setTab(item.tab)}
            className={item.tab === tab ? TAB_ACTIVE_CLASS : TAB_IDLE_CLASS}
          >
            {item.label}
            <span className={TAB_COUNT_CLASS}>{item.count}</span>
          </button>
        ))}
      </div>
      <ReviewQueue key={queueKey} tab={tab} onSelect={onSelect} />
    </>
  );
}

function ReviewQueue({ tab, onSelect }: { tab: ReviewTab; onSelect?: (item: CashflowReviewItem) => void }) {
  const [state, setState] = useState<QueueState>(INITIAL_QUEUE);
  const reason = reviewReasonFor(tab);

  useEffect(() => {
    let cancelled = false;
    fetchCashflowReview(reason, 1, REVIEW_PAGE_SIZE)
      .then((page) => {
        if (!cancelled) setState({ items: page.items, total: page.total, page: page.page, status: "ready", loadingMore: false, error: null });
      })
      .catch((error: unknown) => {
        if (!cancelled) setState({ ...INITIAL_QUEUE, status: "error", error: errorText(error) });
      });
    return () => {
      cancelled = true;
    };
  }, [reason]);

  function loadMore() {
    if (state.loadingMore) return;
    const nextPage = state.page + 1;
    setState((previous) => ({ ...previous, loadingMore: true, error: null }));
    fetchCashflowReview(reason, nextPage, REVIEW_PAGE_SIZE)
      .then((page) => {
        setState((previous) => ({
          ...previous,
          items: [...previous.items, ...page.items],
          total: page.total,
          page: page.page,
          loadingMore: false,
        }));
      })
      .catch((error: unknown) => {
        setState((previous) => ({ ...previous, loadingMore: false, error: errorText(error) }));
      });
  }

  const more = moreText(state.total, state.items.length);
  const rows = state.items.map((item) => ({ view: reviewRowView(item), item }));

  return (
    <div className="flex min-w-0 flex-col gap-3">
      {state.status === "loading" ? (
        <p role="status" className={STATE_TEXT_CLASS}>
          {REVIEW_LABEL.LOADING}
        </p>
      ) : null}

      {state.status === "error" ? (
        <p role="alert" className={ERROR_TEXT_CLASS}>
          {state.error}
        </p>
      ) : null}

      {state.status === "ready" && rows.length === 0 ? <p className={STATE_TEXT_CLASS}>{REVIEW_LABEL.EMPTY}</p> : null}

      {rows.length > 0 ? (
        <>
          <div className="min-w-0 overflow-x-auto">
            <table aria-labelledby={sectionTitleId(REVIEW_SECTION_NUMBER)} className="w-full min-w-[44rem] border-separate border-spacing-0 text-sm tabular-nums">
              <thead>
                <tr>
                  <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${HEADER_LEFT_CLASS}`}>
                    {REVIEW_LABEL.DATE_HEADER}
                  </th>
                  <th scope="col" className={HEADER_LEFT_CLASS}>
                    {REVIEW_LABEL.ACCOUNT_HEADER}
                  </th>
                  <th scope="col" className={HEADER_LEFT_CLASS}>
                    {REVIEW_LABEL.DESCRIPTION_HEADER}
                  </th>
                  <th scope="col" className={HEADER_CELL_CLASS}>
                    {REVIEW_LABEL.AMOUNT_HEADER}
                  </th>
                  <th scope="col" className={HEADER_LEFT_CLASS}>
                    {REVIEW_LABEL.REASON_HEADER}
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.map(({ view, item }) => (
                  <ReviewRowCells key={view.id} view={view} onSelect={onSelect ? () => onSelect(item) : undefined} />
                ))}
              </tbody>
            </table>
          </div>
          {more !== null ? (
            <button type="button" onClick={loadMore} disabled={state.loadingMore} className={`${TEXT_BUTTON_CLASS} self-start text-sm ${MUTED_TEXT_CLASS}`}>
              {state.loadingMore ? REVIEW_LABEL.LOADING : more}
            </button>
          ) : null}
          {state.error !== null && state.status === "ready" ? (
            <p role="alert" className={ERROR_TEXT_CLASS}>
              {state.error}
            </p>
          ) : null}
        </>
      ) : null}
    </div>
  );
}

function ReviewRowCells({ view, onSelect }: { view: ReviewRowView; onSelect?: () => void }) {
  return (
    <tr>
      <td className={STICKY_CELL_CLASS}>{view.date}</td>
      <td className={LEFT_CELL_CLASS}>{view.account}</td>
      <td className={`${CELL_BORDER_CLASS} px-3 py-2 text-left`}>
        {onSelect ? (
          <button type="button" onClick={onSelect} className={TEXT_BUTTON_CLASS}>
            {view.description}
          </button>
        ) : (
          view.description
        )}
      </td>
      <td className={BODY_CELL_CLASS}>
        <Money>{view.amountText}</Money>
      </td>
      <td className={LEFT_CELL_CLASS}>{view.reasonLabel}</td>
    </tr>
  );
}
