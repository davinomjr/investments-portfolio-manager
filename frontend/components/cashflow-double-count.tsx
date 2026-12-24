"use client";

import { useState } from "react";
import { CashflowOverridePanel } from "@/components/cashflow-override-panel";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { CashflowTransactionTable, useCashflowTransactionList } from "@/components/cashflow-transaction-list";
import { MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { CashflowTransaction } from "@/lib/cashflow-types";

const DOUBLE_COUNT_TITLE = "Counted Twice";
const DOUBLE_COUNT_EMPTY = "No row is counted twice now.";
const DOUBLE_COUNT_HINT =
  "Bank rows whose manual kind counts their money twice, because the foreign account already counts it. Set each row back to its natural kind to clear it.";

// The rows the double-count warning names, listed by the same drill-down list as a category. Each opens the edit form.
export function CashflowDoubleCountPanel({ onClose }: { onClose: () => void }) {
  const [editing, setEditing] = useState<CashflowTransaction | null>(null);
  const list = useCashflowTransactionList({ doubleCount: true });

  if (editing !== null) {
    return <CashflowOverridePanel row={editing} onClose={onClose} onBack={() => setEditing(null)} />;
  }

  return (
    <CashflowSidePanel title={DOUBLE_COUNT_TITLE} onClose={onClose}>
      <p className={`mb-4 break-words text-sm ${MUTED_TEXT_CLASS}`}>{DOUBLE_COUNT_HINT}</p>
      <CashflowTransactionTable list={list} emptyText={DOUBLE_COUNT_EMPTY} onSelectRow={setEditing} />
    </CashflowSidePanel>
  );
}
