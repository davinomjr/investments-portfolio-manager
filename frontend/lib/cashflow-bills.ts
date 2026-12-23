import { formatBrl, formatMonDay, NO_VALUE, parseCalendarDate } from "./cashflow-format";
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

export const BILL_INTRO =
  "Each row is a credit card statement: the card, its due date and the total the bank reported. Match compares that total with the transactions we hold for the same statement. Open bills are not compared until they close; no total means the bank has not reported a statement total.";
export const BILL_NOTE =
  "Differs means the transactions we hold add up to a different amount than the statement. Common causes: a missing or extra transaction, or interest and fees the bank did not list as rows. It is information only and changes no number.";

// The amount is the part of the match text that is money; it is rendered after text.
export type BillMatch = {
  state: BillMatchState;
  symbol: string | null;
  text: string;
  amount: { text: string; money: boolean } | null;
};

export type BillRow = {
  key: string;
  card: string;
  due: string;
  total: string;
  totalMoney: boolean;
  match: BillMatch;
};

export const BILLS_SHOWN = 6;

export function splitBills<T>(rows: T[], limit: number): { shown: T[]; older: T[] } {
  return { shown: rows.slice(0, limit), older: rows.slice(limit) };
}

export function dueDateText(date: string, currentYear: number): string {
  const parsed = parseCalendarDate(date);
  if (parsed === null) return NO_VALUE;
  return formatMonDay(parsed, { relativeTo: currentYear });
}

function billMatch(bill: Bill): BillMatch {
  if (bill.status === BILL_STATUS.OPEN) return { state: BILL_MATCH.OPEN, symbol: null, text: BILL_MATCH_TEXT.OPEN, amount: null };
  if (bill.matches === null || bill.diff_cents === null) {
    return { state: BILL_MATCH.NO_TOTAL, symbol: null, text: BILL_MATCH_TEXT.NO_TOTAL, amount: null };
  }
  if (bill.matches) {
    return { state: BILL_MATCH.MATCHED, symbol: BILL_MATCH_SYMBOL.MATCHED, text: BILL_MATCH_TEXT.MATCHED, amount: null };
  }
  return {
    state: BILL_MATCH.DIFFERS,
    symbol: BILL_MATCH_SYMBOL.DIFFERS,
    text: BILL_MATCH_TEXT.DIFFERS_PREFIX,
    amount: { text: formatBrl(Math.abs(bill.diff_cents)), money: true },
  };
}

export function billRows(bills: Bill[], currentYear: number): BillRow[] {
  return bills.map((bill) => ({
    key: `${bill.account_id}:${bill.bill_id}`,
    card: bill.card,
    due: dueDateText(bill.due_date, currentYear),
    total: formatBrl(bill.total_cents),
    totalMoney: bill.total_cents !== null,
    match: billMatch(bill),
  }));
}
