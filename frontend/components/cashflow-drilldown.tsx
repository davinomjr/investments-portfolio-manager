"use client";

import { useEffect, useState } from "react";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { useCashflowOverrides } from "@/components/cashflow-override-context";
import { Money } from "@/components/money";
import { fetchCashflowTransactions } from "@/lib/cashflow-client";
import {
  DRILLDOWN_BUCKET,
  DRILLDOWN_LABEL,
  DRILLDOWN_PAGE_SIZE,
  drilldownHeader,
  drilldownRow,
  moreText,
  type DrilldownRow,
  type DrilldownTarget,
} from "@/lib/cashflow-drilldown";
import { MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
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

function errorText(error: unknown): string {
  return error instanceof Error && error.message !== "" ? error.message : DRILLDOWN_LABEL.LOAD_FAILED;
}

// Mounted once per target, so a new target gets a fresh key and fresh state.
export function CashflowDrilldown({ target, onClose }: { target: DrilldownTarget; onClose: () => void }) {
  const [state, setState] = useState<LoadState>(INITIAL_STATE);
  const [editing, setEditing] = useState<CashflowTransaction | null>(null);
  const { refreshVersion } = useCashflowOverrides();
  const { category, month, throughDay } = target;

  // The list state stays mounted while the form replaces the list, so Back returns to it as it was.
  // A save bumps refreshVersion, which reloads the first page here.
  useEffect(() => {
    let cancelled = false;
    fetchCashflowTransactions({ month, category, bucket: DRILLDOWN_BUCKET, throughDay, page: 1, pageSize: DRILLDOWN_PAGE_SIZE })
      .then((page) => {
        if (!cancelled) setState({ items: page.items, total: page.total, page: page.page, status: "ready", loadingMore: false, error: null });
      })
      .catch((error: unknown) => {
        if (!cancelled) setState({ ...INITIAL_STATE, status: "error", error: errorText(error) });
      });
    return () => {
      cancelled = true;
    };
  }, [month, category, throughDay, refreshVersion]);

  function loadMore() {
    if (state.loadingMore) return;
    const nextPage = state.page + 1;
    setState((previous) => ({ ...previous, loadingMore: true, error: null }));
    fetchCashflowTransactions({ month, category, bucket: DRILLDOWN_BUCKET, throughDay, page: nextPage, pageSize: DRILLDOWN_PAGE_SIZE })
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

  if (editing !== null) {
    return <CashflowOverridePanel row={editing} onClose={onClose} onBack={() => setEditing(null)} />;
  }

  const header = drilldownHeader(target);
  const more = moreText(state.total, state.items.length);
  const rows: DrilldownRow[] = state.items.map((item) => ({
    ...drilldownRow(item),
    onSelect: () => setEditing(item),
  }));

  return (
    <CashflowSidePanel title={header.category} onClose={onClose}>
      <dl className="grid grid-cols-2 gap-3">
        <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
          <dt className={`break-words text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>{header.monthLabel}</dt>
          <dd className="break-words text-lg font-semibold">
            <Money>{header.monthTotalText}</Money>
            <span className={`block text-xs font-normal ${MUTED_TEXT_CLASS}`}>{header.monthTotalLabel}</span>
          </dd>
        </div>
        <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
          <dt className={`break-words text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>{header.averageLabel}</dt>
          <dd className="break-words text-lg font-semibold">
            <Money>{header.averageText}</Money>
          </dd>
        </div>
      </dl>

      <div className="mt-5">
        {state.status === "loading" ? (
          <p role="status" className={`text-sm ${MUTED_TEXT_CLASS}`}>
            {DRILLDOWN_LABEL.LOADING}
          </p>
        ) : null}

        {state.status === "error" ? (
          <p role="alert" className="break-words text-sm text-rose-300">
            {state.error}
          </p>
        ) : null}

        {state.status === "ready" && rows.length === 0 ? (
          <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{DRILLDOWN_LABEL.EMPTY}</p>
        ) : null}

        {rows.length > 0 ? (
          <div className="min-w-0 w-full overflow-x-auto rounded-2xl border border-white/10">
            <table className="w-full text-left text-sm">
              <thead className={`text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>
                <tr>
                  <th scope="col" className="px-2 py-2 font-medium">Date</th>
                  <th scope="col" className="px-2 py-2 font-medium">Account</th>
                  <th scope="col" className="px-2 py-2 font-medium">Description</th>
                  <th scope="col" className="px-2 py-2 text-right font-medium">Amount</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.id}>
                    <td className={`whitespace-nowrap tabular-nums ${CELL_CLASS}`}>{row.date}</td>
                    <td className={`break-words ${CELL_CLASS}`}>{row.account}</td>
                    <td className={`break-words ${CELL_CLASS}`}>
                      {row.onSelect ? (
                        <button type="button" onClick={row.onSelect} className={TEXT_BUTTON_CLASS}>
                          {row.description}
                        </button>
                      ) : (
                        row.description
                      )}
                      {row.tags.map((tag) => (
                        <span key={tag} className={`ml-2 inline-block ${TAG_CLASS}`}>
                          {tag}
                        </span>
                      ))}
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
            {state.loadingMore ? DRILLDOWN_LABEL.LOADING : more}
          </button>
        ) : null}
      </div>
    </CashflowSidePanel>
  );
}
