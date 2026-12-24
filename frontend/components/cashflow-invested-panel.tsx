"use client";

import { useState } from "react";
import { ChevronRight } from "lucide-react";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { CashflowTransactionTable, useCashflowTransactionList, type CashflowTransactionList } from "@/components/cashflow-transaction-list";
import { Money } from "@/components/money";
import { totalLabel } from "@/lib/cashflow-drilldown";
import { formatBrl, formatMonthLong } from "@/lib/cashflow-format";
import {
  INVESTED_LABEL,
  investedListFilters,
  investedPanelTitle,
  investedRow,
  type InvestedScope,
  type InvestedSide,
  type InvestedTotals,
} from "@/lib/cashflow-invested";
import { HOVER_BUTTON_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowTransaction } from "@/lib/cashflow-types";

// The sr-only card title and suffix name the figure and say it opens a list. The chevron is decorative.
export function InvestedFigureButton({ title, value, onOpen }: { title: string; value: string; onOpen: () => void }) {
  return (
    <button
      type="button"
      onClick={onOpen}
      className={`inline-flex max-w-full items-center gap-2 rounded-lg text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`}
    >
      <span className="sr-only">{title}, </span>
      <Money>{value}</Money>
      <span className="sr-only">{INVESTED_LABEL.OPEN_SUFFIX}</span>
      <ChevronRight aria-hidden="true" className="h-4 w-4 shrink-0 text-white/70" />
    </button>
  );
}

// Takes its totals from the caller on every render, so a save-driven refresh updates them.
// A past full month can open it with the same props, its totals read from that month's outputs.
export function CashflowInvestedPanel({
  scope,
  totals,
  onClose,
}: {
  scope: InvestedScope;
  totals: InvestedTotals;
  onClose: () => void;
}) {
  const [editing, setEditing] = useState<CashflowTransaction | null>(null);
  // Both hooks run before the form check, so paging and Retry survive opening and leaving the form.
  const filters = investedListFilters(scope);
  const putIn = useCashflowTransactionList(filters.putIn);
  const takenOut = useCashflowTransactionList(filters.takenOut);

  if (editing !== null) {
    return <CashflowOverridePanel row={editing} onClose={onClose} onBack={() => setEditing(null)} />;
  }

  return (
    <CashflowSidePanel title={investedPanelTitle(scope)} onClose={onClose}>
      <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>
        {formatMonthLong(scope.month)} · {totalLabel(scope.throughDay)}
      </p>

      <dl className="mt-4 grid grid-cols-3 gap-2">
        <SummaryFigure label={INVESTED_LABEL.PUT_IN} cents={totals.putInCents} />
        <SummaryFigure label={INVESTED_LABEL.TAKEN_OUT} cents={totals.takenOutCents} />
        <SummaryFigure label={INVESTED_LABEL.NET} cents={totals.netCents} />
      </dl>

      <FlowSection
        heading={INVESTED_LABEL.PUT_IN}
        cents={totals.putInCents}
        list={putIn}
        emptyText={INVESTED_LABEL.PUT_IN_EMPTY}
        side="putIn"
        onSelect={setEditing}
      />
      <FlowSection
        heading={INVESTED_LABEL.TAKEN_OUT}
        cents={totals.takenOutCents}
        list={takenOut}
        emptyText={INVESTED_LABEL.TAKEN_OUT_EMPTY}
        side="takenOut"
        onSelect={setEditing}
      />
    </CashflowSidePanel>
  );
}

function SummaryFigure({ label, cents }: { label: string; cents: number }) {
  return (
    <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
      <dt className={`break-words text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>{label}</dt>
      <dd className="break-words text-base font-semibold tabular-nums">
        <Money>{formatBrl(cents)}</Money>
      </dd>
    </div>
  );
}

function FlowSection({
  heading,
  cents,
  list,
  emptyText,
  side,
  onSelect,
}: {
  heading: string;
  cents: number;
  list: CashflowTransactionList;
  emptyText: string;
  side: InvestedSide;
  onSelect: (item: CashflowTransaction) => void;
}) {
  return (
    <section className="mt-5 min-w-0">
      <h3 className="flex flex-wrap items-baseline justify-between gap-2 text-sm font-semibold">
        <span>{heading}</span>
        <span className="tabular-nums">
          <Money>{formatBrl(cents)}</Money>
        </span>
      </h3>
      <div className="mt-2">
        <CashflowTransactionTable
          list={list}
          emptyText={emptyText}
          onSelectRow={onSelect}
          toRow={(item) => investedRow(item, side)}
        />
      </div>
    </section>
  );
}
