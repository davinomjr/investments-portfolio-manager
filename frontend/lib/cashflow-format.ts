import { DELTA_FLAG, type Delta } from "./cashflow-types";

const NO_VALUE = "—";
const DECIMAL_SEPARATOR = ",";
const THOUSANDS_SEPARATOR = ".";
const CENTAVOS_PER_REAL = 100;
// One tenth of a thousand reais, in centavos.
const CENTAVOS_PER_TENTH_OF_THOUSAND = 10_000;
const NEW_LABEL = "new";
const USUALLY_PREFIX = "usually";

const TONE = {
  GOOD: "text-emerald-300",
  BAD: "text-rose-300",
  MUTED: "text-white/45",
} as const;

const MONTH_NAMES = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
] as const;
const MONTH_PATTERN = /^(\d{4})-(\d{2})$/;

// Rounds half away from zero. Math.round rounds -2.5 to -2, which would make
// negative amounts round differently from positive ones.
function roundHalfAway(value: number): number {
  return value < 0 ? -Math.round(-value) : Math.round(value);
}

function groupThousands(wholeNumber: number, separator: string): string {
  return String(wholeNumber).replace(/\B(?=(\d{3})+(?!\d))/g, separator);
}

function signPrefix(rounded: number): string {
  // A value that rounds to zero is shown without a minus sign.
  return rounded < 0 ? "-" : "";
}

// Whole reais with pt-BR thousands separators: 123400 → "R$ 1.234".
export function formatBrl(cents: number | null): string {
  if (cents === null) return NO_VALUE;
  const reais = roundHalfAway(cents / CENTAVOS_PER_REAL);
  return `${signPrefix(reais)}R$ ${groupThousands(Math.abs(reais), THOUSANDS_SEPARATOR)}`;
}

// Thousands with one decimal, for the 12-month table: 1230000 → "12,3k".
export function formatThousands(cents: number | null): string {
  if (cents === null) return NO_VALUE;
  const tenths = roundHalfAway(cents / CENTAVOS_PER_TENTH_OF_THOUSAND);
  const magnitude = Math.abs(tenths);
  const whole = groupThousands(Math.floor(magnitude / 10), THOUSANDS_SEPARATOR);
  const decimal = magnitude % 10;
  return `${signPrefix(tenths)}${whole}${DECIMAL_SEPARATOR}${decimal}k`;
}

function formatPercentTenths(tenths: number | null): string {
  if (tenths === null) return NO_VALUE;
  const magnitude = Math.abs(tenths);
  const whole = Math.floor(magnitude / 10);
  return `${signPrefix(tenths)}${whole}${DECIMAL_SEPARATOR}${magnitude % 10}%`;
}

// A ratio from 0 to 1, shown as a percentage with one decimal: 0.295 → "29,5%".
export function formatRatio(ratio: number | null): string {
  return formatPercentTenths(ratio === null ? null : roundHalfAway(ratio * 1000));
}

// A value already on the 0 to 100 scale: 42.25 → "42,3%".
export function formatPercentValue(value: number | null): string {
  return formatPercentTenths(value === null ? null : roundHalfAway(value * 10));
}

// Whole-percent change text: "+12%", "-3%", or "new" for a first month.
export function formatDeltaText(delta: Delta | null): string {
  if (delta === null) return NO_VALUE;
  if (delta.is_new || delta.pct === null) return NEW_LABEL;
  const rounded = roundHalfAway(delta.pct);
  if (rounded === 0) return "0%";
  return `${rounded > 0 ? "+" : "-"}${Math.abs(rounded)}%`;
}

// The colour follows the flag alone. The sign of the number is not a signal.
export function deltaTone(delta: Delta | null): string {
  if (delta === null) return TONE.MUTED;
  switch (delta.flag) {
    case DELTA_FLAG.GOOD:
      return TONE.GOOD;
    case DELTA_FLAG.BAD:
      return TONE.BAD;
    case DELTA_FLAG.NONE:
      return TONE.MUTED;
  }
}

// "2026-11" → "November 2026".
export function formatMonthLong(month: string | null): string {
  const parts = parseMonth(month);
  if (parts === null) return NO_VALUE;
  return `${MONTH_NAMES[parts.monthIndex]} ${parts.year}`;
}

// "2026-11" → "Nov".
export function formatMonthShort(month: string | null): string {
  const parts = parseMonth(month);
  if (parts === null) return NO_VALUE;
  return MONTH_NAMES[parts.monthIndex].slice(0, 3);
}

// The "usually" comparison line, e.g. "usually R$ 1.200".
export function formatUsually(cents: number | null): string {
  if (cents === null) return NO_VALUE;
  return `${USUALLY_PREFIX} ${formatBrl(cents)}`;
}

function parseMonth(month: string | null): { year: number; monthIndex: number } | null {
  if (month === null) return null;
  const match = MONTH_PATTERN.exec(month);
  if (match === null) return null;
  const monthNumber = Number(match[2]);
  if (monthNumber < 1 || monthNumber > MONTH_NAMES.length) return null;
  return { year: Number(match[1]), monthIndex: monthNumber - 1 };
}
