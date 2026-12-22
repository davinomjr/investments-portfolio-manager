import { formatBrl, formatMonthLong } from "./cashflow-format";
import type { Committed, CommittedMonth } from "./cashflow-types";

export const COMMITTED_LABEL = {
  DUE_NOW: "Due Now",
  LATER: "Later",
  TOTAL: "Total",
} as const;

// Months after Due Now that get their own row. Any month beyond these folds into Later.
export const COMMITTED_MONTHS_SHOWN = 4;

export type CommittedDisplayRow = {
  key: string;
  label: string;
  amount: string;
  purchases: string;
  emphasis: boolean;
  total: boolean;
};

function purchasesText(count: number): string {
  return `${count} ${count === 1 ? "purchase" : "purchases"}`;
}

function monthRow(month: CommittedMonth, label: string, emphasis: boolean): CommittedDisplayRow {
  return {
    key: `month:${month.month}`,
    label,
    amount: formatBrl(month.cents),
    purchases: purchasesText(month.count),
    emphasis,
    total: false,
  };
}

// The API keeps months after the current one in `months` and puts the current month, and any
// overdue ones, in `due_now`. Returns null when nothing is committed so the caller can show its empty state.
export function committedRows(committed: Committed): CommittedDisplayRow[] | null {
  if (committed.due_now === null && committed.months.length === 0) return null;

  const rows: CommittedDisplayRow[] = [];
  if (committed.due_now !== null) {
    rows.push({ ...monthRow(committed.due_now, COMMITTED_LABEL.DUE_NOW, true), key: "due-now" });
  }

  const shown = committed.months.slice(0, COMMITTED_MONTHS_SHOWN);
  for (const month of shown) {
    rows.push(monthRow(month, formatMonthLong(month.month), false));
  }

  const later = committed.months.slice(COMMITTED_MONTHS_SHOWN);
  if (later.length > 0) {
    rows.push({
      key: "later",
      label: COMMITTED_LABEL.LATER,
      amount: formatBrl(later.reduce((sum, month) => sum + month.cents, 0)),
      purchases: purchasesText(later.reduce((sum, month) => sum + month.count, 0)),
      emphasis: false,
      total: false,
    });
  }

  rows.push({ key: "total", label: COMMITTED_LABEL.TOTAL, amount: formatBrl(committed.total_cents), purchases: "", emphasis: false, total: true });
  return rows;
}
