"use client";

import { useEffect, useRef, useState } from "react";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { Money } from "@/components/money";
import { moreText } from "@/lib/cashflow-drilldown";
import { fetchCashflowSearch } from "@/lib/cashflow-client";
import { SEARCH_LABEL, SEARCH_PAGE_SIZE, searchRowView, type SearchRowView } from "@/lib/cashflow-search";
import { HOVER_BUTTON_CLASS, HOVER_CELL_CLASS, HOVER_CHIP_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import { REVIEW_LABEL, mergeReviewItems, reloadPages } from "@/lib/cashflow-review";
import type { CashflowTransaction } from "@/lib/cashflow-types";

type LoadState = {
  items: CashflowTransaction[];
  total: number;
  // Pages loaded so far; 0 until the first load succeeds.
  page: number;
  status: "loading" | "ready" | "error";
  loadingMore: boolean;
  error: string | null;
};

const INITIAL_STATE: LoadState = { items: [], total: 0, page: 0, status: "loading", loadingMore: false, error: null };
const TAG_CLASS = `rounded-full border border-white/20 px-2 py-0.5 text-xs text-white/75 ${HOVER_CHIP_CLASS}`;
const CELL_CLASS = `border-t border-white/10 px-2 py-2 align-top ${HOVER_CELL_CLASS}`;
const HEAD_CLASS = "px-2 py-2 font-medium";
const RETRY_BUTTON_CLASS =
  `rounded-full border border-white/25 px-3 py-1 text-sm text-white/85 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;
const RETRY_LABEL = "Retry";

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : SEARCH_LABEL.LOAD_FAILED;
}

// Mounted once per submitted query (the parent keys it by query), so a new search starts from
// a fresh state. A save bumps refreshVersion and reloads the pages already loaded; a failed
// reload keeps the rows with a Retry.
export function CashflowSearchResults({ query, onClose }: { query: string; onClose: () => void }) {
  const [state, setState] = useState<LoadState>(INITIAL_STATE);
  const [editing, setEditing] = useState<CashflowTransaction | null>(null);
  const [attempt, setAttempt] = useState(0);
  // Mirrors state.page for the fetch effect, which must not re-run when it changes.
  const loadedPages = useRef(0);
  const mounted = useRef(true);
  const { refreshVersion } = useCashflowOverrides();

  useEffect(() => {
    mounted.current = true;
    let cancelled = false;
    const pages = reloadPages(loadedPages.current);
    Promise.all(pages.map((page) => fetchCashflowSearch(query, page, SEARCH_PAGE_SIZE)))
      .then((results) => {
        if (cancelled) return;
        let items: CashflowTransaction[] = [];
        for (const result of results) items = mergeReviewItems(items, result.items);
        const last = results[results.length - 1];
        loadedPages.current = pages.length;
        setState({ items, total: last.total, page: pages.length, status: "ready", loadingMore: false, error: null });
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        setState((previous) =>
          previous.page === 0
            ? { ...INITIAL_STATE, status: "error", error: errorText(error) }
            : { ...previous, loadingMore: false, error: errorText(error) },
        );
      });
    return () => {
      cancelled = true;
      mounted.current = false;
    };
  }, [query, refreshVersion, attempt]);

  function retry() {
    setState((previous) => (previous.page === 0 ? INITIAL_STATE : { ...previous, error: null }));
    setAttempt((value) => value + 1);
  }

  function loadMore() {
    if (state.loadingMore || state.status !== "ready") return;
    const nextPage = loadedPages.current + 1;
    setState((previous) => ({ ...previous, loadingMore: true, error: null }));
    fetchCashflowSearch(query, nextPage, SEARCH_PAGE_SIZE)
      .then((page) => {
        if (!mounted.current) return;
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
        if (!mounted.current) return;
        setState((previous) => ({ ...previous, loadingMore: false, error: errorText(error) }));
      });
  }

  if (editing !== null) {
    return <CashflowOverridePanel row={editing} onClose={onClose} onBack={() => setEditing(null)} />;
  }

  const more = moreText(state.total, state.items.length);
  const rows: { view: SearchRowView; onSelect: () => void }[] = state.items.map((item) => ({
    view: searchRowView(item),
    onSelect: () => setEditing(item),
  }));

  return (
    <CashflowSidePanel title={SEARCH_LABEL.TITLE} onClose={onClose}>
      <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>&ldquo;{query}&rdquo;</p>

      <div className="mt-4">
        {state.status === "loading" ? (
          <p role="status" className={`text-sm ${MUTED_TEXT_CLASS}`}>
            {SEARCH_LABEL.LOADING}
          </p>
        ) : null}

        {state.error !== null ? (
          <div role="alert" className="mb-3 flex min-w-0 flex-wrap items-center gap-3">
            <p className="break-words text-sm text-rose-300">{state.error}</p>
            <button type="button" onClick={retry} className={RETRY_BUTTON_CLASS}>
              {RETRY_LABEL}
            </button>
          </div>
        ) : null}

        {state.status === "ready" && rows.length === 0 ? (
          <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{SEARCH_LABEL.EMPTY}</p>
        ) : null}

        {rows.length > 0 ? (
          <div className="min-w-0 w-full overflow-x-auto rounded-2xl border border-white/10">
            <table className="w-full text-left text-sm">
              <thead className={`text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>
                <tr>
                  <th scope="col" className={HEAD_CLASS}>{REVIEW_LABEL.DATE_HEADER}</th>
                  <th scope="col" className={HEAD_CLASS}>{REVIEW_LABEL.ACCOUNT_HEADER}</th>
                  <th scope="col" className={HEAD_CLASS}>{REVIEW_LABEL.DESCRIPTION_HEADER}</th>
                  <th scope="col" className={`text-right ${HEAD_CLASS}`}>{REVIEW_LABEL.AMOUNT_HEADER}</th>
                  <th scope="col" className={HEAD_CLASS}>{SEARCH_LABEL.HOW_HEADER}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map(({ view, onSelect: select }) => (
                  <tr key={view.id} className={HOVER_ROW_CLASS}>
                    <td className={`whitespace-nowrap tabular-nums ${CELL_CLASS}`}>{view.date}</td>
                    <td className={`break-words ${CELL_CLASS}`}>{view.account}</td>
                    <td className={`break-words ${CELL_CLASS}`}>
                      <button type="button" onClick={select} className={TEXT_BUTTON_CLASS}>
                        {view.description}
                      </button>
                      {view.tags.map((tag) => (
                        <span key={tag} className={`ml-2 inline-block ${TAG_CLASS}`}>
                          {tag}
                        </span>
                      ))}
                    </td>
                    <td className={`whitespace-nowrap text-right tabular-nums ${CELL_CLASS}`}>
                      <Money>{view.amountText}</Money>
                    </td>
                    <td className={`break-words ${CELL_CLASS}`}>{view.countsText}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}

        {more !== null ? (
          <button
            type="button"
            onClick={loadMore}
            aria-disabled={state.loadingMore}
            className={`mt-3 w-full rounded-2xl border border-white/20 px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS} ${state.loadingMore ? "opacity-60" : ""}`}
          >
            {state.loadingMore ? SEARCH_LABEL.LOADING : more}
          </button>
        ) : null}
      </div>
    </CashflowSidePanel>
  );
}
