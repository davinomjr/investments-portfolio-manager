import { NO_VALUE, formatBrl, formatDecimal, formatMonthShort } from "./cashflow-format";
import type { Liquidity } from "./cashflow-types";

export const LIQUIDITY_STATE = {
  NOT_CONFIGURED: "not_configured",
  NO_RESERVE: "no_reserve",
  READY: "ready",
} as const;
export type LiquidityState = (typeof LIQUIDITY_STATE)[keyof typeof LIQUIDITY_STATE];

export const MESSAGE_TONE = {
  GOOD: "good",
  BAD: "bad",
  MUTED: "muted",
} as const;
export type MessageTone = (typeof MESSAGE_TONE)[keyof typeof MESSAGE_TONE];

export const DONUT_KEY = {
  HELD: "held",
  AVAILABLE: "available",
  MISSING: "missing",
} as const;
export type DonutKey = (typeof DONUT_KEY)[keyof typeof DONUT_KEY];

export const ROW_KEY = {
  EMERGENCY: "emergency",
  AVAILABLE: "available",
  MISSING: "missing",
  NOW: "now",
} as const;
export type RowKey = (typeof ROW_KEY)[keyof typeof ROW_KEY];

export const RESERVE_NOT_CONFIGURED_TEXT = "Reserve not configured";
export const LIQUIDITY_NOT_CONFIGURED_TEXT = "Liquidity not configured";
const BALANCE_NOT_AVAILABLE_TEXT = "Liquidity balance not available";
const NO_DATA_TEXT = "no data";
const RESERVE_COMPLETE_TEXT = "Reserve complete";
const BELOW_RESERVE_PREFIX = "Below the reserve by";
const TARGET_PREFIX = "target";
const AS_OF_PREFIX = "As of";
const MONTHS_SUFFIX = "months";
const SEPARATOR = " · ";
const PERCENT = 100;
const AS_OF_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

export type LiquidityRow = {
  key: RowKey;
  label: string;
  value: string;
  note: string | null;
};

export type DonutSegment = {
  key: DonutKey;
  fraction: number;
};

export type Donut = {
  segments: DonutSegment[];
  centre: string;
};

export type LiquidityMessage = {
  tone: MessageTone;
  text: string;
};

export type HistoryBar = {
  label: string;
  // The month's first letter, shown on phones where three letters do not fit.
  initial: string;
  height: number;
  below: boolean;
  hasData: boolean;
};

export type HistoryBars = {
  bars: HistoryBar[];
  reserveLine: number | null;
};

export function liquidityState(liquidity: Liquidity): LiquidityState {
  if (!liquidity.configured) return LIQUIDITY_STATE.NOT_CONFIGURED;
  if (liquidity.reserve_setting_cents === null) return LIQUIDITY_STATE.NO_RESERVE;
  return LIQUIDITY_STATE.READY;
}

// The reserve rows show the dash without a reserve, because their values
// cannot be read against a target that is not set.
export function rows(liquidity: Liquidity): LiquidityRow[] {
  const hasReserve = liquidity.reserve_setting_cents !== null;
  return [
    {
      key: ROW_KEY.EMERGENCY,
      label: "Emergency Reserve",
      value: hasReserve ? formatBrl(liquidity.emergency_reserve_cents) : NO_VALUE,
      note: hasReserve ? `${TARGET_PREFIX} ${formatBrl(liquidity.reserve_setting_cents)}` : RESERVE_NOT_CONFIGURED_TEXT,
    },
    {
      key: ROW_KEY.AVAILABLE,
      label: "Available",
      value: hasReserve ? formatBrl(liquidity.available_cents) : NO_VALUE,
      note: null,
    },
    {
      key: ROW_KEY.MISSING,
      label: "Missing",
      value: hasReserve ? formatBrl(liquidity.missing_cents) : NO_VALUE,
      note: null,
    },
    {
      key: ROW_KEY.NOW,
      label: "Liquidity Now",
      value: formatBrl(liquidity.balance_cents),
      note: asOfText(liquidity.as_of_date),
    },
  ];
}

// Segments are the held, available and missing amounts as fractions of their
// sum. The centre is held / reserve, so it reads as the share of the target.
export function donut(liquidity: Liquidity): Donut {
  const reserve = liquidity.reserve_setting_cents;
  if (reserve === null || reserve <= 0) {
    return { segments: [], centre: NO_VALUE };
  }
  const held = nonNegative(liquidity.emergency_reserve_cents);
  const available = nonNegative(liquidity.available_cents);
  const missing = nonNegative(liquidity.missing_cents);
  const centre = `${Math.min(PERCENT, Math.round((held / reserve) * PERCENT))}%`;

  const sum = held + available + missing;
  if (sum === 0) return { segments: [], centre };
  return {
    segments: [
      { key: DONUT_KEY.HELD, fraction: held / sum },
      { key: DONUT_KEY.AVAILABLE, fraction: available / sum },
      { key: DONUT_KEY.MISSING, fraction: missing / sum },
    ],
    centre,
  };
}

export function message(liquidity: Liquidity): LiquidityMessage {
  if (!liquidity.configured) return { tone: MESSAGE_TONE.MUTED, text: LIQUIDITY_NOT_CONFIGURED_TEXT };
  if (liquidity.reserve_setting_cents === null) return { tone: MESSAGE_TONE.MUTED, text: RESERVE_NOT_CONFIGURED_TEXT };
  if (liquidity.missing_cents === null) return { tone: MESSAGE_TONE.MUTED, text: BALANCE_NOT_AVAILABLE_TEXT };

  const isBelow = liquidity.missing_cents > 0;
  const head = isBelow ? `${BELOW_RESERVE_PREFIX} ${formatBrl(liquidity.missing_cents)}` : RESERVE_COMPLETE_TEXT;
  const parts = [head];
  if (liquidity.coverage_months !== null) {
    parts.push(`covers ${formatDecimal(liquidity.coverage_months)} ${MONTHS_SUFFIX}`);
  }
  return { tone: isBelow ? MESSAGE_TONE.BAD : MESSAGE_TONE.GOOD, text: parts.join(SEPARATOR) };
}

// Heights share one scale: the larger of the top balance and the reserve, so
// the reserve line and the bars can be compared directly.
export function historyBars(history: Liquidity["history"], reserve: number | null): HistoryBars {
  const balances = history.map((point) => point.balance_cents).filter((value): value is number => value !== null);
  const scale = Math.max(0, ...balances, reserve ?? 0);
  const fraction = (value: number) => (scale > 0 ? clamp01(value / scale) : 0);

  const bars = history.map((point) => {
    const balance = point.balance_cents;
    const label = formatMonthShort(point.month);
    return {
      label,
      initial: label.slice(0, 1),
      height: balance === null ? 0 : fraction(balance),
      below: reserve !== null && balance !== null && balance < reserve,
      hasData: balance !== null,
    };
  });
  return { bars, reserveLine: reserve === null ? null : fraction(reserve) };
}

// The plain-text history for screen readers, one line per month.
export function historyLines(history: Liquidity["history"], reserve: number | null): string[] {
  return history.map((point) => {
    const label = formatMonthShort(point.month);
    if (point.balance_cents === null) return `${label}: ${NO_DATA_TEXT}`;
    const below = reserve !== null && point.balance_cents < reserve ? ", below the reserve" : "";
    return `${label}: ${formatBrl(point.balance_cents)}${below}`;
  });
}

// "2026-12-22" → "As of Dec 22".
export function asOfText(date: string | null): string | null {
  if (date === null) return null;
  const match = AS_OF_PATTERN.exec(date);
  if (match === null) return null;
  const month = formatMonthShort(`${match[1]}-${match[2]}`);
  if (month === NO_VALUE) return null;
  return `${AS_OF_PREFIX} ${month} ${Number(match[3])}`;
}

function nonNegative(value: number | null): number {
  return value === null || value < 0 ? 0 : value;
}

function clamp01(value: number): number {
  return Math.min(1, Math.max(0, value));
}
