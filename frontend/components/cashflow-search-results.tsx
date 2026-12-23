"use client";

import { useEffect, useRef, useState } from "react";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { Money } from "@/components/money";
import { moreText } from "@/lib/cashflow-drilldown";
import { fetchCashflowSearch } from "@/lib/cashflow-client";
import { SEARCH_LABEL, SEARCH_PAGE_SIZE, searchRowView, type SearchRowView } from "@/lib/cashflow-search";
import { MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import { REVIEW_LABEL } from "@/lib/cashflow-review";
import type { CashflowTransaction } from "@/lib/cashflow-types";

type LoadState = {
  items: CashflowTransaction[];
  total: number;
  page: number;
  status: "loading" | "ready" | "error";
  loadingMore: boolean;
  error: string | null;
};

const INITIAL_STATE: LoadState = { items: [], total: 0, page: 0, status: "loading", loadingMore: false, error: null };
const TAG_CLASS = "rounded-full border border-white/20 px-2 py-0.5 text-xs text-white/75";
const CELL_CLASS = "border-t border-white/10 px-2 py-2 align-top";
const HEAD_CLASS = "px-2 py-2 font-medium";

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : SEARCH_LABEL.LOAD_FAILED;
}

// Mounted once per submitted query (the parent keys it by query), so a new search
// starts from a fresh state and responses for the old query are dropped.
export function CashflowSearchResults({ query, onClose }: { query: string; onClose: () => void }) {
  const [state, setState] = useState<LoadState>(INITIAL_STATE);
  const [editing, setEditing] = useState<CashflowTransaction | null>(null);
  const mounted = useRef(true);
  const { refreshVersion } = useCashflowOverrides();

  // A save bumps refreshVersion, which reloads the first page; the list stays on screen meanwhile.
  useEffect(() => {
    mounted.current = true;
    let cancelled = false;
    fetchCashflowSearch(query, 1, SEARCH_PAGE_SIZE)
      .then((page) => {
        if (!cancelled) setState({ items: page.items, total: page.total, page: page.page, status: "ready", loadingMore: false, error: null });
      })
      .catch((error: unknown) => {
        if (!cancelled) setState({ ...INITIAL_STATE, status: "error", error: errorText(error) });
      });
    return () => {
      cancelled = true;
      mounted.current = false;
    };
  }, [query, refreshVersion]);

  function loadMore() {
    if (state.loadingMore) return;
    const nextPage = state.page + 1;
    setState((previous) => ({ ...previous, loadingMore: true, error: null }));
    fetchCashflowSearch(query, nextPage, SEARCH_PAGE_SIZE)
      .then((page) => {
        if (!mounted.current) return;
        setState((previous) => ({
          ...previous,
          items: [...previous.items, ...page.items],
          total: page.total,
          page: page.page,
          loadingMore: false,
        }));
      })
      .catch((error: unknown) => {
        if (!mounted.current) return;
        setState((previous) => ({ ...previous, loadingMore: false, error: errorText(error) }));
      });
  }

  const more = moreText(state.total, state.items.length);
  if (editing !== null) {
    return <CashflowOverridePanel row={editing} onClose={onClose} onBack={() => setEditing(null)} />;
  }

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

        {state.status === "error" ? (
          <p role="alert" className="break-words text-sm text-rose-300">
            {state.error}
          </p>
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
                  <tr key={view.id}>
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

        {state.error !== null && state.status === "ready" ? (
          <p role="alert" className="mt-3 break-words text-sm text-rose-300">
            {state.error}
          </p>
        ) : null}

        {more !== null ? (
          <button
            type="button"
            onClick={loadMore}
            aria-disabled={state.loadingMore}
            className={`mt-3 w-full rounded-2xl border border-white/20 px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${state.loadingMore ? "opacity-60" : ""}`}
          >
            {state.loadingMore ? SEARCH_LABEL.LOADING : more}
          </button>
        ) : null}
      </div>
    </CashflowSidePanel>
  );
}
