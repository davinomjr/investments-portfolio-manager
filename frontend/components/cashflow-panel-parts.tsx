"use client";

import type { ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { CashflowTransactionTable, type CashflowTransactionList } from "@/components/cashflow-transaction-list";
import { Money } from "@/components/money";
import type { DrilldownRow } from "@/lib/cashflow-drilldown";
import { formatBrl } from "@/lib/cashflow-format";
import { HOVER_BUTTON_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowTransaction } from "@/lib/cashflow-types";

const SHOW_TRANSACTIONS_SUFFIX = ", show transactions";

// The sr-only title names the figure and the suffix says it opens a list. The chevron is decorative.
export function FigureButton({ title, value, onOpen }: { title: string; value: string; onOpen: () => void }) {
  return (
    <button
      type="button"
      onClick={onOpen}
      className={`inline-flex max-w-full items-center gap-2 rounded-lg text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`}
    >
      <span className="sr-only">{title}, </span>
      <Money>{value}</Money>
      <span className="sr-only">{SHOW_TRANSACTIONS_SUFFIX}</span>
      <ChevronRight aria-hidden="true" className="h-4 w-4 shrink-0 text-white/70" />
    </button>
  );
}

export function PanelSummaryFigure({ label, cents }: { label: string; cents: number }) {
  return (
    <div className="min-w-0 rounded-2xl border border-white/10 bg-white/5 p-3">
      <dt className={`break-words text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>{label}</dt>
      <dd className="break-words text-base font-semibold tabular-nums">
        <Money>{formatBrl(cents)}</Money>
      </dd>
    </div>
  );
}

// A heading with its total, then the rows of one list. Rows open the form through onSelectRow when given.
export function PanelListSection({
  heading,
  cents,
  list,
  emptyText,
  onSelectRow,
  toRow,
}: {
  heading: ReactNode;
  cents: number;
  list: CashflowTransactionList;
  emptyText: string;
  onSelectRow: (item: CashflowTransaction) => void;
  toRow: (item: CashflowTransaction) => DrilldownRow;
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
        <CashflowTransactionTable list={list} emptyText={emptyText} onSelectRow={onSelectRow} toRow={toRow} />
      </div>
    </section>
  );
}
