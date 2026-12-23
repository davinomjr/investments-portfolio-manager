import { formatBrl, formatMonthLong, NO_VALUE } from "./cashflow-format";
import type { Committed, CommittedMonth } from "./cashflow-types";

export const COMMITTED_LABEL = {
  DUE_NOW: "Due Now",
  LATER: "Later",
  TOTAL: "Total",
} as const;

// Calendar months after the current one that get their own row. Any month beyond them folds into Later.
export const COMMITTED_MONTHS_SHOWN = 4;

// amountMoney marks the R$ amount, which is hidden with the values; purchases never is.
export type CommittedDisplayRow = {
  key: string;
  label: string;
  amount: string;
  amountMoney: boolean;
  purchases: string;
  emphasis: boolean;
  total: boolean;
};

function purchasesText(count: number): string {
  return `${count} ${count === 1 ? "purchase" : "purchases"}`;
}

// "2026-12" plus 1 → "2027-01". Zero-padded months keep string order the same as calendar order.
function addMonths(month: string, count: number): string {
  const [year, monthNumber] = month.split("-").map(Number);
  const index = year * 12 + (monthNumber - 1) + count;
  return `${Math.floor(index / 12)}-${String((index % 12) + 1).padStart(2, "0")}`;
}

function monthRow(month: CommittedMonth, label: string): CommittedDisplayRow {
  return {
    key: `month:${month.month}`,
    label,
    amount: formatBrl(month.cents),
    amountMoney: true,
    purchases: purchasesText(month.count),
    emphasis: false,
    total: false,
  };
}

// The API puts the current month, and any overdue ones, in `due_now`, and lists only later months that
// have rows, so the calendar window is computed from currentMonth rather than read from list positions.
// Returns null when nothing is committed so the caller can show its empty state.
export function committedRows(committed: Committed, currentMonth: string): CommittedDisplayRow[] | null {
  if (committed.due_now === null && committed.months.length === 0) return null;

  const rows: CommittedDisplayRow[] = [];
  if (committed.due_now !== null) {
    rows.push({
      key: "due-now",
      label: COMMITTED_LABEL.DUE_NOW,
      amount: formatBrl(committed.due_now.cents),
      amountMoney: true,
      purchases: purchasesText(committed.due_now.count),
      emphasis: true,
      total: false,
    });
  }

  const windowEnd = addMonths(currentMonth, COMMITTED_MONTHS_SHOWN);
  for (let offset = 1; offset <= COMMITTED_MONTHS_SHOWN; offset += 1) {
    const calendarMonth = addMonths(currentMonth, offset);
    const entry = committed.months.find((candidate) => candidate.month === calendarMonth);
    if (entry !== undefined) rows.push(monthRow(entry, formatMonthLong(calendarMonth)));
  }

  const later = committed.months.filter((month) => month.month > windowEnd);
  if (later.length > 0) {
    rows.push({
      key: "later",
      label: COMMITTED_LABEL.LATER,
      amount: formatBrl(later.reduce((sum, month) => sum + month.cents, 0)),
      amountMoney: true,
      purchases: NO_VALUE,
      emphasis: false,
      total: false,
    });
  }

  rows.push({
    key: "total",
    label: COMMITTED_LABEL.TOTAL,
    amount: formatBrl(committed.total_cents),
    amountMoney: true,
    purchases: "",
    emphasis: false,
    total: true,
  });
  return rows;
}
