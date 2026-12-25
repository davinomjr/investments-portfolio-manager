"use client";

import { useState } from "react";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { CashflowTransactionTable, useCashflowTransactionList } from "@/components/cashflow-transaction-list";
import { Money } from "@/components/money";
import {
  DRILLDOWN_BUCKET,
  DRILLDOWN_LABEL,
  drilldownHeader,
  type DrilldownTarget,
  type DrilldownTotals,
} from "@/lib/cashflow-drilldown";
import { MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowTransaction } from "@/lib/cashflow-types";

// Mounted once per target, so a new target gets a fresh key and fresh state. The list hook
// runs here, not in the form, so its paging and Retry state survive opening and leaving the form.
export function CashflowDrilldown({
  target,
  totals,
  onClose,
}: {
  target: DrilldownTarget;
  totals: DrilldownTotals;
  onClose: () => void;
}) {
  const [editing, setEditing] = useState<CashflowTransaction | null>(null);
  const { category, month, throughDay } = target;
  const list = useCashflowTransactionList({ month, category, bucket: DRILLDOWN_BUCKET, throughDay });

  if (editing !== null) {
    return <CashflowOverridePanel row={editing} onClose={onClose} onBack={() => setEditing(null)} />;
  }

  const header = drilldownHeader(target, totals);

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
        <p className={`mb-2 break-words text-xs ${MUTED_TEXT_CLASS}`}>{DRILLDOWN_LABEL.NEGATIVE_NOTE}</p>
        <CashflowTransactionTable list={list} emptyText={DRILLDOWN_LABEL.EMPTY} onSelectRow={setEditing} />
      </div>
    </CashflowSidePanel>
  );
}
