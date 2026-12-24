"use client";

import { useState } from "react";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { PanelListSection, PanelSummaryFigure } from "@/components/cashflow-panel-parts";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import {
  useCashflowAllTransactionList,
  useCashflowTransactionList,
  type CashflowTransactionList,
} from "@/components/cashflow-transaction-list";
import { totalLabel } from "@/lib/cashflow-drilldown";
import { formatMonthLong } from "@/lib/cashflow-format";
import {
  INCOME_CATEGORY,
  INCOME_LABEL,
  incomeListFilter,
  incomePanelTitle,
  incomeRow,
  incomeSourceGroups,
  isOtherCategory,
  otherCategoriesShown,
  type IncomeScope,
  type IncomeTotals,
} from "@/lib/cashflow-income";
import { MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowTransaction } from "@/lib/cashflow-types";

const EMPTY_TEXT = INCOME_LABEL.EMPTY;

// Takes its totals from the caller on every render, so a save-driven refresh updates them.
// Each source list is a server filter on the stored category; the fourth list reads every income row and keeps the rest.
export function CashflowIncomePanel({ scope, totals, onClose }: { scope: IncomeScope; totals: IncomeTotals; onClose: () => void }) {
  const [editing, setEditing] = useState<CashflowTransaction | null>(null);
  // Every hook runs before the form check, so paging and Retry survive opening and leaving the form.
  const lists: Record<string, CashflowTransactionList> = {
    [INCOME_CATEGORY.SALARY]: useCashflowTransactionList(incomeListFilter(scope, INCOME_CATEGORY.SALARY)),
    [INCOME_CATEGORY.RSU]: useCashflowTransactionList(incomeListFilter(scope, INCOME_CATEGORY.RSU)),
    [INCOME_CATEGORY.OTHER_INCOME]: useCashflowTransactionList(incomeListFilter(scope, INCOME_CATEGORY.OTHER_INCOME)),
  };
  const others = useCashflowAllTransactionList(incomeListFilter(scope), isOtherCategory);

  if (editing !== null) {
    return <CashflowOverridePanel row={editing} onClose={onClose} onBack={() => setEditing(null)} />;
  }

  return (
    <CashflowSidePanel title={incomePanelTitle(scope)} onClose={onClose}>
      <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>
        {formatMonthLong(scope.month)} · {totalLabel(scope.throughDay)}
      </p>

      <dl className="mt-4 grid grid-cols-1 gap-2">
        <PanelSummaryFigure label={INCOME_LABEL.TOTAL} cents={totals.figureCents} />
      </dl>

      {incomeSourceGroups(totals).map((group) => (
        <PanelListSection
          key={group.category}
          heading={group.label}
          cents={group.cents}
          list={lists[group.category]}
          emptyText={EMPTY_TEXT}
          onSelectRow={setEditing}
          toRow={incomeRow}
        />
      ))}

      {otherCategoriesShown(totals.otherCategoriesCents, others) ? (
        <PanelListSection
          heading={INCOME_LABEL.OTHER_CATEGORIES}
          cents={totals.otherCategoriesCents}
          list={others}
          emptyText={EMPTY_TEXT}
          onSelectRow={setEditing}
          toRow={incomeRow}
        />
      ) : null}
    </CashflowSidePanel>
  );
}
