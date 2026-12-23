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
  MATCHED: "Matches",
  DIFFERS_PREFIX: "Differs by",
} as const;

// Shown beside the match text, which carries the meaning on its own.
export const BILL_MATCH_SYMBOL = {
  MATCHED: "✓",
  DIFFERS: "✗",
} as const;

export const BILL_NOTE = "The match is information only and does not change any number.";

const ISO_DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

export type BillMatch = {
  state: BillMatchState;
  symbol: string | null;
  text: string;
};

export type BillRow = {
  key: string;
  card: string;
  due: string;
  total: string;
  match: BillMatch;
};

export function dueDateText(date: string, currentYear: number): string {
  const parts = ISO_DATE_PATTERN.exec(date);
  if (parts === null) return NO_VALUE;
  const text = `${formatMonthShort(`${parts[1]}-${parts[2]}`)} ${Number(parts[3])}`;
  return Number(parts[1]) === currentYear ? text : `${text}, ${parts[1]}`;
}

function billMatch(bill: Bill): BillMatch {
  if (bill.status === BILL_STATUS.OPEN) return { state: BILL_MATCH.OPEN, symbol: null, text: BILL_MATCH_TEXT.OPEN };
  if (bill.matches === null || bill.diff_cents === null) {
    return { state: BILL_MATCH.NO_TOTAL, symbol: null, text: BILL_MATCH_TEXT.NO_TOTAL };
  }
  if (bill.matches) {
    return { state: BILL_MATCH.MATCHED, symbol: BILL_MATCH_SYMBOL.MATCHED, text: BILL_MATCH_TEXT.MATCHED };
  }
  return {
    state: BILL_MATCH.DIFFERS,
    symbol: BILL_MATCH_SYMBOL.DIFFERS,
    text: `${BILL_MATCH_TEXT.DIFFERS_PREFIX} ${formatBrl(Math.abs(bill.diff_cents))}`,
  };
}

export function billRows(bills: Bill[], currentYear: number): BillRow[] {
  return bills.map((bill) => ({
    key: `${bill.account_id}:${bill.bill_id}`,
    card: bill.card,
    due: dueDateText(bill.due_date, currentYear),
    total: formatBrl(bill.total_cents),
    match: billMatch(bill),
  }));
}
