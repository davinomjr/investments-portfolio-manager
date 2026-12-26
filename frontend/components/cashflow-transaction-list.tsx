"use client";

import { useEffect, useRef, useState } from "react";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { Money } from "@/components/money";
import { fetchCashflowTransactions, type TransactionFilter } from "@/lib/cashflow-client";
import {
  DRILLDOWN_LABEL,
  DRILLDOWN_PAGE_SIZE,
  PANEL_LIST_LABEL,
  drilldownRow,
  moreText,
  type DrilldownRow,
} from "@/lib/cashflow-drilldown";
import { pageMatchesSub } from "@/lib/cashflow-invested";
import { collectAllPages } from "@/lib/cashflow-income";
import { isStillCurrent, mergeReviewItems, reloadPages } from "@/lib/cashflow-review";
import { HOVER_BUTTON_CLASS, HOVER_CELL_CLASS, HOVER_CHIP_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CashflowTransaction, CashflowTransactionsPage } from "@/lib/cashflow-types";

export type PagedListFilter = Omit<TransactionFilter, "page" | "pageSize">;

// Merges the pages in order. A page with a row of another sub means the server ignored the filter, so it is an error.
function rowsOfPages(results: CashflowTransactionsPage[], sub: TransactionFilter["sub"]): CashflowTransaction[] {
  let items: CashflowTransaction[] = [];
  for (const result of results) {
    if (!pageMatchesSub(result.items, sub)) throw new Error(DRILLDOWN_LABEL.LOAD_FAILED);
    items = mergeReviewItems(items, result.items);
  }
  return items;
}

export type CashflowTransactionList = {
  items: CashflowTransaction[];
  total: number;
  status: "loading" | "ready" | "error";
  loadingMore: boolean;
  error: string | null;
  retry: () => void;
  loadMore: () => void;
};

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
const RETRY_BUTTON_CLASS =
  `rounded-full border border-white/25 px-3 py-1 text-sm text-white/85 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;
const RETRY_LABEL = "Retry";
const NO_DESCRIPTION_LABEL = "No description";

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : DRILLDOWN_LABEL.LOAD_FAILED;
}

// One paged list of transactions. A save bumps refreshVersion and reloads the pages already
// loaded; rows stay on screen meanwhile, and a failed reload keeps them with a Retry. Call it
// once per list; the state lives in the calling component, so it survives a form swap.
export function useCashflowTransactionList(filter: PagedListFilter): CashflowTransactionList {
  const [state, setState] = useState<LoadState>(INITIAL_STATE);
  const [attempt, setAttempt] = useState(0);
  // Mirrors state.page for the fetch effect, which must not re-run when it changes.
  const loadedPages = useRef(0);
  // Bumped by every reload. A Load More started before it must not merge rows into the reloaded list.
  const generation = useRef(0);
  const { refreshVersion } = useCashflowOverrides();
  // A key, not the object, so the effect re-runs on a filter change and not on every render.
  const filterKey = JSON.stringify(filter);

  useEffect(() => {
    let cancelled = false;
    generation.current += 1;
    const pages = reloadPages(loadedPages.current);
    Promise.all(pages.map((page) => fetchCashflowTransactions({ ...filter, page, pageSize: DRILLDOWN_PAGE_SIZE })))
      .then((results) => {
        if (cancelled) return;
        const items = rowsOfPages(results, filter.sub);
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
    };
  }, [filterKey, refreshVersion, attempt]);

  function retry() {
    setState((previous) => (previous.page === 0 ? INITIAL_STATE : { ...previous, error: null }));
    setAttempt((value) => value + 1);
  }

  function loadMore() {
    if (state.loadingMore || state.status !== "ready") return;
    const nextPage = loadedPages.current + 1;
    const started = generation.current;
    setState((previous) => ({ ...previous, loadingMore: true, error: null }));
    fetchCashflowTransactions({ ...filter, page: nextPage, pageSize: DRILLDOWN_PAGE_SIZE })
      .then((page) => {
        // The filter or a save changed while this page loaded: its rows belong to the old list.
        if (!isStillCurrent(started, generation.current)) return;
        const rows = rowsOfPages([page], filter.sub);
        loadedPages.current = nextPage;
        setState((previous) => ({
          ...previous,
          items: mergeReviewItems(previous.items, rows),
          total: page.total,
          page: nextPage,
          loadingMore: false,
        }));
      })
      .catch((error: unknown) => {
        if (!isStillCurrent(started, generation.current)) return;
        setState((previous) => ({ ...previous, loadingMore: false, error: errorText(error) }));
      });
  }

  return {
    items: state.items,
    total: state.total,
    status: state.status,
    loadingMore: state.loadingMore,
    error: state.error,
    retry,
    loadMore,
  };
}

// The server's largest page. A list that keeps only some rows of the period must read every page first.
const ALL_PAGES_SIZE = 500;

// Every page of one filter, then the rows keep accepts. The filter runs after the last page, so a row on a later page is found.
// The list is complete, so it has no Load More; a failed page sets the error and Retry reads all pages again.
export function useCashflowAllTransactionList(
  filter: PagedListFilter,
  keep: (item: CashflowTransaction) => boolean,
): CashflowTransactionList {
  const [state, setState] = useState<{ items: CashflowTransaction[]; status: "loading" | "ready" | "error"; error: string | null }>({
    items: [],
    status: "loading",
    error: null,
  });
  const [attempt, setAttempt] = useState(0);
  const { refreshVersion } = useCashflowOverrides();
  const filterKey = JSON.stringify(filter);

  useEffect(() => {
    let cancelled = false;
    setState((previous) => ({ ...previous, status: previous.status === "error" ? "loading" : previous.status, error: null }));
    collectAllPages((page) => fetchCashflowTransactions({ ...filter, page, pageSize: ALL_PAGES_SIZE }))
      .then((all) => {
        if (cancelled) return;
        setState({ items: all.filter(keep), status: "ready", error: null });
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        setState((previous) => ({ ...previous, status: "error", error: errorText(error) }));
      });
    return () => {
      cancelled = true;
    };
  }, [filterKey, refreshVersion, attempt]);

  return {
    items: state.items,
    total: state.items.length,
    status: state.status,
    loadingMore: false,
    error: state.error,
    retry: () => setAttempt((value) => value + 1),
    loadMore: () => {},
  };
}

// Rows open an override form through onSelectRow; without it the rows are read-only.
// toRow maps a row for a list that shows its amounts or tags differently; the default is the drill-down row.
export function CashflowTransactionTable({
  list,
  emptyText,
  onSelectRow,
  toRow = drilldownRow,
}: {
  list: CashflowTransactionList;
  emptyText: string;
  onSelectRow?: (item: CashflowTransaction) => void;
  toRow?: (item: CashflowTransaction) => DrilldownRow;
}) {
  const more = moreText(list.total, list.items.length);
  const rows: DrilldownRow[] = list.items.map((item) => {
    const row = toRow(item);
    // An empty description gets a visible label so the row still has a button to open the form.
    return {
      ...row,
      description: row.description === "" ? NO_DESCRIPTION_LABEL : row.description,
      onSelect: onSelectRow ? () => onSelectRow(item) : undefined,
    };
  });

  return (
    <>
      {list.status === "loading" ? (
        <p role="status" className={`text-sm ${MUTED_TEXT_CLASS}`}>
          {DRILLDOWN_LABEL.LOADING}
        </p>
      ) : null}

      {list.error !== null ? (
        <div role="alert" className="mb-3 flex min-w-0 flex-wrap items-center gap-3">
          <p className="break-words text-sm text-rose-300">{list.error}</p>
          <button type="button" onClick={list.retry} className={RETRY_BUTTON_CLASS}>
            {RETRY_LABEL}
          </button>
        </div>
      ) : null}

      {list.status === "ready" && rows.length === 0 ? (
        <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{emptyText}</p>
      ) : null}

      {rows.length > 0 ? (
        // table-fixed with a set amount column: the description column takes the rest and wraps long words.
        <div className="min-w-0 w-full overflow-x-auto rounded-2xl border border-white/10">
          <table className="w-full table-fixed text-left text-sm">
            <colgroup>
              <col />
              <col className="w-32" />
            </colgroup>
            <thead className={`text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>
              <tr>
                <th scope="col" className="px-2 py-2 font-medium">{PANEL_LIST_LABEL.DESCRIPTION_HEADER}</th>
                <th scope="col" className="px-2 py-2 text-right font-medium">{PANEL_LIST_LABEL.AMOUNT_HEADER}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.id} className={HOVER_ROW_CLASS}>
                  <td className={`min-w-0 [overflow-wrap:anywhere] ${CELL_CLASS}`}>
                    {row.onSelect ? (
                      <button type="button" onClick={row.onSelect} className={`block max-w-full [overflow-wrap:anywhere] ${TEXT_BUTTON_CLASS}`}>
                        {row.description}
                      </button>
                    ) : (
                      <span className="block max-w-full">{row.description}</span>
                    )}
                    <p className={`mt-0.5 text-xs tabular-nums ${MUTED_TEXT_CLASS}`}>
                      {row.date} · {row.account}
                    </p>
                    {row.tags.length > 0 ? (
                      <div className="mt-1 flex min-w-0 flex-wrap gap-1">
                        {row.tags.map((tag) => (
                          <span key={tag} className={`max-w-full [overflow-wrap:anywhere] ${TAG_CLASS}`}>
                            {tag}
                          </span>
                        ))}
                      </div>
                    ) : null}
                  </td>
                  <td className={`whitespace-nowrap text-right tabular-nums ${CELL_CLASS}`}>
                    <Money>{row.amountText}</Money>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}

      {more !== null ? (
        <button
          type="button"
          onClick={list.loadMore}
          aria-disabled={list.loadingMore}
          className={`mt-3 w-full rounded-2xl border border-white/20 px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS} ${list.loadingMore ? "opacity-60" : ""}`}
        >
          {list.loadingMore ? DRILLDOWN_LABEL.LOADING : more}
        </button>
      ) : null}
    </>
  );
}
