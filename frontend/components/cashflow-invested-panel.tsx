"use client";

import { useState } from "react";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { PanelListSection, PanelSummaryFigure } from "@/components/cashflow-panel-parts";
import { useCashflowTransactionList } from "@/components/cashflow-transaction-list";
import { totalLabel } from "@/lib/cashflow-drilldown";
import { formatMonthLong } from "@/lib/cashflow-format";
import {
  INVESTED_LABEL,
  investedListFilters,
  investedPanelTitle,
  investedRow,
  type InvestedScope,
  type InvestedTotals,
} from "@/lib/cashflow-invested";
import { MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowTransaction } from "@/lib/cashflow-types";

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
        <PanelSummaryFigure label={INVESTED_LABEL.PUT_IN} cents={totals.putInCents} />
        <PanelSummaryFigure label={INVESTED_LABEL.TAKEN_OUT} cents={totals.takenOutCents} />
        <PanelSummaryFigure label={INVESTED_LABEL.NET} cents={totals.netCents} />
      </dl>

      <PanelListSection
        heading={INVESTED_LABEL.PUT_IN}
        cents={totals.putInCents}
        list={putIn}
        emptyText={INVESTED_LABEL.PUT_IN_EMPTY}
        onSelectRow={setEditing}
        toRow={(item) => investedRow(item, "putIn")}
      />
      <PanelListSection
        heading={INVESTED_LABEL.TAKEN_OUT}
        cents={totals.takenOutCents}
        list={takenOut}
        emptyText={INVESTED_LABEL.TAKEN_OUT_EMPTY}
        onSelectRow={setEditing}
        toRow={(item) => investedRow(item, "takenOut")}
      />
    </CashflowSidePanel>
  );
}
