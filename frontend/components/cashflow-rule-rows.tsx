"use client";

import { useEffect, useState } from "react";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { Money } from "@/components/money";
import { moreText } from "@/lib/cashflow-drilldown";
import { fetchCashflowTransactions } from "@/lib/cashflow-client";
import { formatBrl } from "@/lib/cashflow-format";
import { mergeReviewItems } from "@/lib/cashflow-review";
import { HOVER_BUTTON_CLASS, HOVER_CELL_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import { RULE_ROWS_PAGE_SIZE, RULES_PAGE_LABEL, rowsEmptyText } from "@/lib/cashflow-rules-page";
import type { CashflowTransaction } from "@/lib/cashflow-types";

type RowsState = {
  items: CashflowTransaction[];
  total: number;
  // Pages loaded so far; 0 until the first page arrives.
  page: number;
  status: "loading" | "ready" | "error";
  loadingMore: boolean;
  error: string | null;
};

const INITIAL_STATE: RowsState = { items: [], total: 0, page: 0, status: "loading", loadingMore: false, error: null };
const CELL_CLASS = `border-t border-white/10 px-2 py-2 align-top ${HOVER_CELL_CLASS}`;
const HEADER_CLASS = `text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`;
const RETRY_BUTTON_CLASS = `rounded-full border border-white/25 px-3 py-1 text-sm text-white/85 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;
const DATE_HEADER = "Date";
const ACCOUNT_HEADER = "Account";
const DESCRIPTION_HEADER = "Description";
const AMOUNT_HEADER = "Amount";

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : RULES_PAGE_LABEL.ROWS_LOAD_FAILED;
}

// The rows one stored rule decides, in every month. Read only: a row opens no override form here. Amounts are the
// bank's cash effect, so a purchase is negative, and they hide with the rest of the page's money.
export function CashflowRuleRows({
  ruleId,
  heading,
  skipped,
  onClose,
}: {
  ruleId: string;
  heading: string;
  // A skipped rule decides no rows; its empty list says so instead of reporting no match.
  skipped: boolean;
  onClose: () => void;
}) {
  const [state, setState] = useState<RowsState>(INITIAL_STATE);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    fetchCashflowTransactions({ ruleId, page: 1, pageSize: RULE_ROWS_PAGE_SIZE })
      .then((result) => {
        if (cancelled) return;
        setState({ items: result.items, total: result.total, page: 1, status: "ready", loadingMore: false, error: null });
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        setState({ ...INITIAL_STATE, status: "error", error: errorText(error) });
      });
    return () => {
      cancelled = true;
    };
  }, [ruleId, attempt]);

  function retry() {
    setState(INITIAL_STATE);
    setAttempt((value) => value + 1);
  }

  function loadMore() {
    if (state.loadingMore || state.status !== "ready") return;
    const nextPage = state.page + 1;
    setState((previous) => ({ ...previous, loadingMore: true, error: null }));
    fetchCashflowTransactions({ ruleId, page: nextPage, pageSize: RULE_ROWS_PAGE_SIZE })
      .then((result) => {
        setState((previous) => ({
          ...previous,
          items: mergeReviewItems(previous.items, result.items),
          total: result.total,
          page: nextPage,
          loadingMore: false,
        }));
      })
      .catch((error: unknown) => {
        setState((previous) => ({ ...previous, loadingMore: false, error: errorText(error) }));
      });
  }

  const more = moreText(state.total, state.items.length);

  return (
    <CashflowSidePanel title={RULES_PAGE_LABEL.ROWS_HEADING} onClose={onClose}>
      <p className="break-words text-sm font-medium">{heading}</p>

      <div className="mt-5">
        {state.status === "loading" ? (
          <p role="status" className={`text-sm ${MUTED_TEXT_CLASS}`}>
            {RULES_PAGE_LABEL.ROWS_LOADING}
          </p>
        ) : null}

        {state.error !== null ? (
          <div role="alert" className="mb-3 flex min-w-0 flex-wrap items-center gap-3">
            <p className="break-words text-sm text-rose-300">{state.error}</p>
            {state.status === "error" ? (
              <button type="button" onClick={retry} className={RETRY_BUTTON_CLASS}>
                {RULES_PAGE_LABEL.RETRY}
              </button>
            ) : null}
          </div>
        ) : null}

        {state.status === "ready" && state.items.length === 0 ? (
          <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{rowsEmptyText(skipped)}</p>
        ) : null}

        {state.items.length > 0 ? (
          <div className="min-w-0 w-full overflow-x-auto rounded-2xl border border-white/10">
            <table className="w-full text-left text-sm">
              <thead className={HEADER_CLASS}>
                <tr>
                  <th scope="col" className="px-2 py-2 font-medium">{DATE_HEADER}</th>
                  <th scope="col" className="px-2 py-2 font-medium">{ACCOUNT_HEADER}</th>
                  <th scope="col" className="px-2 py-2 font-medium">{DESCRIPTION_HEADER}</th>
                  <th scope="col" className="px-2 py-2 text-right font-medium">{AMOUNT_HEADER}</th>
                </tr>
              </thead>
              <tbody>
                {state.items.map((item) => (
                  <tr key={item.id}>
                    <td className={`whitespace-nowrap tabular-nums ${CELL_CLASS}`}>{item.effective_date || item.date}</td>
                    <td className={`break-words ${CELL_CLASS}`}>{item.account}</td>
                    <td className={`break-words ${CELL_CLASS}`}>{item.description}</td>
                    <td className={`whitespace-nowrap text-right tabular-nums ${CELL_CLASS}`}>
                      <Money>{formatBrl(item.cents)}</Money>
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
            onClick={loadMore}
            aria-disabled={state.loadingMore}
            className={`mt-3 w-full rounded-2xl border border-white/20 px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS} ${state.loadingMore ? "opacity-60" : ""}`}
          >
            {state.loadingMore ? RULES_PAGE_LABEL.ROWS_LOADING : more}
          </button>
        ) : null}
      </div>
    </CashflowSidePanel>
  );
}
