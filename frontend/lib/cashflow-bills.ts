import { formatBrl, formatMonthShort, NO_VALUE } from "./cashflow-format";
import { BILL_STATUS, type Bill } from "./cashflow-types";

export const BILL_MATCH = {
  OPEN: "open",
  NO_TOTAL: "no_total",
  MATCHED: "matched",
  DIFFERS: "differs",
} as const;
export type BillMatchState = (typeof BILL_MATCH)[keyof typeof BILL_MATCH];

export const BILL_MATCH_TEXT = {
  OPEN: "Open",
  NO_TOTAL: "No total",
  MATCHED: "✓ Matches",
  DIFFERS_PREFIX: "✗ Differs by",
  DIFFERS_NO_AMOUNT: "✗ Differs",
} as const;

export const BILL_NOTE = "The match is information only and does not change any number.";

const ISO_DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

export type BillMatch = {
  state: BillMatchState;
  text: string;
};

export type BillRow = {
  key: string;
  card: string;
  due: string;
  total: string;
  match: BillMatch;
};

// "2026-03-05" → "Mar 5". The year is added only when it differs from the current year.
export function dueDateText(date: string, currentYear: number): string {
  const parts = ISO_DATE_PATTERN.exec(date);
  if (parts === null) return NO_VALUE;
  const day = Number(parts[3]);
  const text = `${formatMonthShort(`${parts[1]}-${parts[2]}`)} ${day}`;
  return Number(parts[1]) === currentYear ? text : `${text}, ${parts[1]}`;
}

function billMatch(bill: Bill): BillMatch {
  if (bill.status === BILL_STATUS.OPEN) return { state: BILL_MATCH.OPEN, text: BILL_MATCH_TEXT.OPEN };
  if (bill.matches === null || bill.total_cents === null) {
    return { state: BILL_MATCH.NO_TOTAL, text: BILL_MATCH_TEXT.NO_TOTAL };
  }
  if (bill.matches) return { state: BILL_MATCH.MATCHED, text: BILL_MATCH_TEXT.MATCHED };
  if (bill.diff_cents === null) return { state: BILL_MATCH.DIFFERS, text: BILL_MATCH_TEXT.DIFFERS_NO_AMOUNT };
  return {
    state: BILL_MATCH.DIFFERS,
    text: `${BILL_MATCH_TEXT.DIFFERS_PREFIX} ${formatBrl(Math.abs(bill.diff_cents))}`,
  };
}

// Keeps the API order. The match is shown for information only and never changes a number.
export function billRows(bills: Bill[], currentYear: number): BillRow[] {
  return bills.map((bill) => ({
    key: `${bill.account_id}:${bill.bill_id}`,
    card: bill.card,
    due: dueDateText(bill.due_date, currentYear),
    total: formatBrl(bill.total_cents),
    match: billMatch(bill),
  }));
}
