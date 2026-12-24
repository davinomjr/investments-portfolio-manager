import { formatUsd } from "./cashflow-format";
import { REVIEW_REASON, type CashflowTransaction } from "./cashflow-types";

const DECIMAL_SEPARATOR = ",";

export const CONVERSION_LABEL = {
  FOREIGN_AMOUNT: "Foreign Amount",
  RATE: "Rate",
  RATE_MISSING: "No rate stored yet",
  PROVISIONAL: "provisional",
} as const;

const NO_REAIS_TEXT = "This row has no amount in reais, so it is left out of every figure.";
const RATE_MISSING_TEXT = "No exchange rate is stored for this day yet, so the row has no amount in reais and is left out of every figure.";

// Fixed words per review reason. A reason this page does not know, or none, gets the generic line.
const NO_REAIS_BY_REASON: Partial<Record<string, string>> = {
  [REVIEW_REASON.EXCHANGE_RATE_MISSING]: RATE_MISSING_TEXT,
};

export type ConversionView = {
  // Already formatted; the caller wraps it in Money so Hide Values covers it.
  foreignText: string;
  // The rate in reais per dollar with a pt-BR decimal comma, or the missing-rate words when no rate exists yet.
  rateText: string;
  provisional: boolean;
};

// The stored rate with the pt-BR decimal comma used by the other money values: "5.4321" → "5,4321".
export function formatRate(rate: string): string {
  return rate.replace(".", DECIMAL_SEPARATOR);
}

// The dollar figures of a converted row, or null for a row the server sent without them.
export function conversionView(row: CashflowTransaction): ConversionView | null {
  if (row.dollar_cents === undefined || row.dollar_cents === null) return null;
  const rate = row.rate;
  const hasRate = typeof rate === "string" && rate !== "";
  return {
    foreignText: formatUsd(row.dollar_cents),
    rateText: hasRate ? `R$ ${formatRate(rate)} per US$` : CONVERSION_LABEL.RATE_MISSING,
    provisional: hasRate && row.rate_provisional === true,
  };
}

// Why a row has no amount in reais, or null when it has one.
export function noReaisText(row: CashflowTransaction): string | null {
  if (row.cents !== null) return null;
  const reason = row.review_reason;
  return Object.prototype.hasOwnProperty.call(NO_REAIS_BY_REASON, reason) ? (NO_REAIS_BY_REASON[reason] ?? NO_REAIS_TEXT) : NO_REAIS_TEXT;
}
