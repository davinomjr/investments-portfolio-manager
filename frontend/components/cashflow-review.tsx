"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { sectionTitleId } from "@/components/cashflow-section";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { Money } from "@/components/money";
import { moreText } from "@/lib/cashflow-drilldown";
import { fetchCashflowReview } from "@/lib/cashflow-client";
import {
  REVIEW_LABEL,
  REVIEW_PAGE_SIZE,
  REVIEW_SECTION_NUMBER,
  REVIEW_TAB_ALL,
  focusPendingOnStart,
  mergeReviewItems,
  reloadPages,
  reviewReasonFor,
  reviewRowView,
  reviewTabs,
  shouldRestoreTabFocus,
  type ReviewRowView,
  type ReviewTab,
} from "@/lib/cashflow-review";
import { CashflowScroll } from "@/components/cashflow-scroll";
import { BODY_CELL_CLASS, CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, HEADER_CELL_CLASS, HOVER_BUTTON_CLASS, HOVER_CELL_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CashflowReviewItem, Review } from "@/lib/cashflow-types";

const TAB_BASE_CLASS =
  "whitespace-nowrap rounded-full border px-3 py-1.5 text-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-white";
const TAB_IDLE_CLASS = `${TAB_BASE_CLASS} border-white/15 text-white/75 ${HOVER_BUTTON_CLASS}`;
const TAB_ACTIVE_CLASS = `${TAB_BASE_CLASS} border-amber-300/60 bg-amber-300/15 text-amber-100`;
const TAB_COUNT_CLASS = "ml-1.5 tabular-nums text-white/55";
const HEADER_LEFT_CLASS = `whitespace-nowrap px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`;
const LEFT_CELL_CLASS = `whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-left ${HOVER_CELL_CLASS}`;
const STICKY_CELL_CLASS = `${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left whitespace-nowrap`;
const STATE_TEXT_CLASS = `break-words text-sm ${MUTED_TEXT_CLASS}`;
const ERROR_TEXT_CLASS = "break-words text-sm text-rose-300";
const RETRY_BUTTON_CLASS =
  `rounded-full border border-white/25 px-3 py-1 text-sm text-white/85 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;
const MORE_BUTTON_CLASS = `${TEXT_BUTTON_CLASS} self-start text-sm ${MUTED_TEXT_CLASS} aria-disabled:cursor-wait aria-disabled:opacity-60`;

type QueueState = {
  items: CashflowReviewItem[];
  total: number;
  // Pages loaded so far; 0 until the first load succeeds.
  page: number;
  status: "loading" | "ready" | "error";
  loadingMore: boolean;
  error: string | null;
  // Counts settled reloads, so focus is checked once the DOM shows the settled rows.
  settles: number;
};

const INITIAL_QUEUE: QueueState = { items: [], total: 0, page: 0, status: "loading", loadingMore: false, error: null, settles: 0 };

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : REVIEW_LABEL.LOAD_FAILED;
}

// Tabs and the queue for one tab. A new refreshVersion, or any change in the counts,
// reloads the pages already loaded in place, so the rows stay on screen meanwhile.
// The queue is keyed by tab only, so a tab change starts from a fresh first load.
export function CashflowReview({ review }: { review: Review }) {
  const [tab, setTab] = useState<ReviewTab>(REVIEW_TAB_ALL);
  const [selected, setSelected] = useState<CashflowReviewItem | null>(null);
  const groupRef = useRef<HTMLDivElement>(null);
  const { refreshVersion } = useCashflowOverrides();
  const tabs = reviewTabs(review);
  const refreshKey = `${refreshVersion}|${JSON.stringify(review)}`;

  // Stable, so the queue's focus check does not re-run on every render of this component.
  const focusActiveTab = useCallback(() => {
    groupRef.current?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus();
  }, []);

  return (
    <>
      <div ref={groupRef} role="group" aria-label={REVIEW_LABEL.TAB_GROUP} className="flex min-w-0 flex-wrap gap-2">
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
      <ReviewQueue key={tab} tab={tab} refreshKey={refreshKey} onSelect={setSelected} onFocusLost={focusActiveTab} />
      {selected !== null ? <CashflowOverridePanel row={selected} onClose={() => setSelected(null)} /> : null}
    </>
  );
}

function ReviewQueue({
  tab,
  refreshKey,
  onSelect,
  onFocusLost,
}: {
  tab: ReviewTab;
  refreshKey: string;
  onSelect?: (item: CashflowReviewItem) => void;
  onFocusLost: () => void;
}) {
  const [state, setState] = useState<QueueState>(INITIAL_QUEUE);
  const [attempt, setAttempt] = useState(0);
  const containerRef = useRef<HTMLDivElement>(null);
  // Mirrors state.page for the fetch effect, which must not re-run when it changes.
  const loadedPages = useRef(0);
  // Set when a reload starts with focus in the queue; a focused row the reload removes hands
  // focus back to the active tab once the reload settles.
  const focusPending = useRef(false);
  const reason = reviewReasonFor(tab);

  useEffect(() => {
    let cancelled = false;
    const pages = reloadPages(loadedPages.current);
    focusPending.current = focusPendingOnStart(focusPending.current, containerRef.current?.contains(document.activeElement) ?? false);
    Promise.all(pages.map((page) => fetchCashflowReview(reason, page, REVIEW_PAGE_SIZE)))
      .then((results) => {
        if (cancelled) return;
        let items: CashflowReviewItem[] = [];
        for (const result of results) items = mergeReviewItems(items, result.items);
        const last = results[results.length - 1];
        loadedPages.current = pages.length;
        setState((previous) => ({
          items,
          total: last.total,
          page: pages.length,
          status: "ready",
          loadingMore: false,
          error: null,
          settles: previous.settles + 1,
        }));
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        setState((previous) =>
          previous.page === 0
            ? { ...INITIAL_QUEUE, status: "error", error: errorText(error), settles: previous.settles + 1 }
            : { ...previous, loadingMore: false, error: errorText(error), settles: previous.settles + 1 },
        );
      });
    return () => {
      cancelled = true;
    };
  }, [reason, refreshKey, attempt]);

  useEffect(() => {
    const active = document.activeElement;
    const focusLost = active === null || active === document.body;
    if (shouldRestoreTabFocus(focusPending.current, focusLost)) onFocusLost();
    focusPending.current = false;
  }, [state.settles, onFocusLost]);

  function retry() {
    focusPending.current = true;
    setState((previous) => (previous.page === 0 ? { ...INITIAL_QUEUE, settles: previous.settles } : { ...previous, error: null }));
    setAttempt((value) => value + 1);
  }

  function loadMore() {
    if (state.loadingMore || state.status !== "ready") return;
    const nextPage = loadedPages.current + 1;
    setState((previous) => ({ ...previous, loadingMore: true, error: null }));
    fetchCashflowReview(reason, nextPage, REVIEW_PAGE_SIZE)
      .then((page) => {
        loadedPages.current = nextPage;
        setState((previous) => ({
          ...previous,
          items: mergeReviewItems(previous.items, page.items),
          total: page.total,
          page: nextPage,
          loadingMore: false,
        }));
      })
      .catch((error: unknown) => {
        setState((previous) => ({ ...previous, loadingMore: false, error: errorText(error) }));
      });
  }

  const more = moreText(state.total, state.items.length);
  const rows = state.items.map((item) => ({ view: reviewRowView(item), item }));
  const statusText = state.status === "loading" ? REVIEW_LABEL.LOADING : state.status === "ready" && rows.length === 0 ? REVIEW_LABEL.EMPTY : "";

  return (
    <div ref={containerRef} className="flex min-w-0 flex-col gap-3">
      <p role="status" className={STATE_TEXT_CLASS}>
        {statusText}
      </p>

      {state.error !== null ? (
        <div role="alert" className="flex min-w-0 flex-wrap items-center gap-3">
          <p className={ERROR_TEXT_CLASS}>{state.error}</p>
          <button type="button" onClick={retry} className={RETRY_BUTTON_CLASS}>
            {REVIEW_LABEL.RETRY}
          </button>
        </div>
      ) : null}

      {rows.length > 0 ? (
        <>
          <CashflowScroll>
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
          </CashflowScroll>
          {more !== null ? (
            <button type="button" aria-disabled={state.loadingMore} onClick={loadMore} className={MORE_BUTTON_CLASS}>
              {state.loadingMore ? REVIEW_LABEL.MORE_LOADING : more}
            </button>
          ) : null}
        </>
      ) : null}
    </div>
  );
}

function ReviewRowCells({ view, onSelect }: { view: ReviewRowView; onSelect?: () => void }) {
  return (
    <tr className={HOVER_ROW_CLASS}>
      <td className={STICKY_CELL_CLASS}>{view.date}</td>
      <td className={LEFT_CELL_CLASS}>{view.account}</td>
      <td className={`${CELL_BORDER_CLASS} px-3 py-2 text-left ${HOVER_CELL_CLASS}`}>
        {onSelect ? (
          <button type="button" onClick={onSelect} className={TEXT_BUTTON_CLASS}>
            {view.description}
          </button>
        ) : (
          view.description
        )}
        {view.tags.map((tag) => (
          <span key={tag} className="ml-2 inline-block rounded-full border border-white/20 px-2 py-0.5 text-xs text-white/75">
            {tag}
          </span>
        ))}
      </td>
      <td className={BODY_CELL_CLASS}>
        <Money>{view.amountText}</Money>
      </td>
      <td className={LEFT_CELL_CLASS}>{view.reasonLabel}</td>
    </tr>
  );
}
