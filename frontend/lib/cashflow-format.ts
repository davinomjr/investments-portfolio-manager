import { DELTA_FLAG, type Delta } from "./cashflow-types";
import { BAD_TEXT_CLASS, FAINT_TEXT_CLASS, GOOD_TEXT_CLASS } from "./cashflow-style";

export const NO_VALUE = "—";
export const SO_FAR_TEXT = "so far";
export const CLOSE_TEXT = "Close";
const FLOAT_SNAP_DECIMALS = 9;
const DECIMAL_SEPARATOR = ",";
const THOUSANDS_SEPARATOR = ".";
const CENTAVOS_PER_REAL = 100;
// One tenth of a thousand reais, in centavos.
const CENTAVOS_PER_TENTH_OF_THOUSAND = 10_000;
const NEW_LABEL = "new";

const TONE = {
  GOOD: GOOD_TEXT_CLASS,
  BAD: BAD_TEXT_CLASS,
  MUTED: FAINT_TEXT_CLASS,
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
// negative amounts round differently from positive ones. The value is first
// snapped to 9 decimals: scaled floats such as 0.0285 * 1000 = 28.499999999999996
// would otherwise round down.
function roundHalfAway(value: number): number {
  const snapped = Number(value.toFixed(FLOAT_SNAP_DECIMALS));
  return snapped < 0 ? -Math.round(-snapped) : Math.round(snapped);
}

// Values at or above this magnitude have no fixed-point rendering here, so they
// show the no-value dash like NaN and Infinity do.
const MAX_DISPLAYABLE_MAGNITUDE = 1e21;

function isDisplayable(value: number | null): value is number {
  return value !== null && Number.isFinite(value) && Math.abs(value) < MAX_DISPLAYABLE_MAGNITUDE;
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
  if (!isDisplayable(cents)) return NO_VALUE;
  const reais = roundHalfAway(cents / CENTAVOS_PER_REAL);
  return `${signPrefix(reais)}R$ ${groupThousands(Math.abs(reais), THOUSANDS_SEPARATOR)}`;
}

// Dollar cents of a foreign account row, in the same separators as formatBrl: 123456 → "US$ 1.234,56".
export function formatUsd(cents: number | null): string {
  if (!isDisplayable(cents)) return NO_VALUE;
  const magnitude = Math.abs(cents);
  const whole = groupThousands(Math.floor(magnitude / CENTAVOS_PER_REAL), THOUSANDS_SEPARATOR);
  const fraction = String(magnitude % CENTAVOS_PER_REAL).padStart(2, "0");
  return `${signPrefix(cents)}US$ ${whole}${DECIMAL_SEPARATOR}${fraction}`;
}

// Thousands with one decimal, for the 12-month table: 1230000 → "12,3k".
export function formatThousands(cents: number | null): string {
  if (!isDisplayable(cents)) return NO_VALUE;
  const tenths = roundHalfAway(cents / CENTAVOS_PER_TENTH_OF_THOUSAND);
  const magnitude = Math.abs(tenths);
  const whole = groupThousands(Math.floor(magnitude / 10), THOUSANDS_SEPARATOR);
  const decimal = magnitude % 10;
  return `${signPrefix(tenths)}${whole}${DECIMAL_SEPARATOR}${decimal}k`;
}

function formatTenths(tenths: number): string {
  const magnitude = Math.abs(tenths);
  const whole = Math.floor(magnitude / 10);
  return `${signPrefix(tenths)}${whole}${DECIMAL_SEPARATOR}${magnitude % 10}`;
}

function formatPercentTenths(tenths: number): string {
  return `${formatTenths(tenths)}%`;
}

// A plain number with one decimal: 4.26 → "4,3".
export function formatDecimal(value: number | null): string {
  if (!isDisplayable(value)) return NO_VALUE;
  return formatTenths(roundHalfAway(value * 10));
}

// A ratio from 0 to 1, shown as a percentage with one decimal: 0.295 → "29,5%".
export function formatRatio(ratio: number | null): string {
  if (!isDisplayable(ratio)) return NO_VALUE;
  return formatPercentTenths(roundHalfAway(ratio * 1000));
}

// A value already on the 0 to 100 scale: 42.25 → "42,3%".
export function formatPercentValue(value: number | null): string {
  if (!isDisplayable(value)) return NO_VALUE;
  return formatPercentTenths(roundHalfAway(value * 10));
}

// Whole-percent change text: "+12%", "-3%", or "new" for a first month.
export function formatDeltaText(delta: Delta | null): string {
  if (delta === null) return NO_VALUE;
  if (delta.is_new || delta.pct === null) return NEW_LABEL;
  const rounded = roundHalfAway(delta.pct);
  if (rounded === 0) return "0%";
  return `${rounded > 0 ? "+" : "-"}${Math.abs(rounded)}%`;
}

// The good or bad colour of a flag, or null when the flag is not coloured.
export function flaggedTone(delta: Delta): string | null {
  switch (delta.flag) {
    case DELTA_FLAG.GOOD:
      return TONE.GOOD;
    case DELTA_FLAG.BAD:
      return TONE.BAD;
    default:
      return null;
  }
}

// The colour follows the flag alone. The sign of the number is not a signal.
// A new month has no comparison, so it stays uncoloured whatever its flag.
export function deltaTone(delta: Delta | null): string {
  if (delta === null || delta.is_new) return TONE.MUTED;
  return flaggedTone(delta) ?? TONE.MUTED;
}

// "2026-11" → "November 2026".
export function formatMonthLong(month: string | null): string {
  const parts = parseMonth(month);
  if (parts === null) return NO_VALUE;
  return `${MONTH_NAMES[parts.monthIndex]} ${parts.year}`;
}

// "2026-11" → "November".
export function formatMonthName(month: string | null): string {
  const parts = parseMonth(month);
  if (parts === null) return NO_VALUE;
  return MONTH_NAMES[parts.monthIndex];
}

// "2026-11" → "Nov".
export function formatMonthShort(month: string | null): string {
  const parts = parseMonth(month);
  if (parts === null) return NO_VALUE;
  return MONTH_NAMES[parts.monthIndex].slice(0, 3);
}

const SHORT_YEAR_START = 2;
const SHORT_YEAR_END = 4;

// "2026-11" → "Nov 26".
export function shortLabel(month: string): string {
  return `${formatMonthShort(month)} ${month.slice(SHORT_YEAR_START, SHORT_YEAR_END)}`;
}

function parseMonth(month: string | null): { year: number; monthIndex: number } | null {
  if (month === null) return null;
  const match = MONTH_PATTERN.exec(month);
  if (match === null) return null;
  const monthNumber = Number(match[2]);
  if (monthNumber < 1 || monthNumber > MONTH_NAMES.length) return null;
  return { year: Number(match[1]), monthIndex: monthNumber - 1 };
}

export type CalendarDate = { year: number; monthIndex: number; day: number };

const CALENDAR_DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;
const SHORT_NAME_LENGTH = 3;

// A bare YYYY-MM-DD, as the backend sends dates. Anything else is null.
export function parseCalendarDate(value: string | null): CalendarDate | null {
  if (value === null) return null;
  const match = CALENDAR_DATE_PATTERN.exec(value);
  if (match === null) return null;
  const monthIndex = Number(match[2]) - 1;
  if (monthIndex < 0 || monthIndex >= MONTH_NAMES.length) return null;
  return { year: Number(match[1]), monthIndex, day: Number(match[3]) };
}

// "Dec 22". The year is added when alwaysYear is set, or when relativeTo is
// given and differs from the date's year: "Dec 22, 2027".
export function formatMonDay(
  date: CalendarDate,
  options: { alwaysYear?: boolean; relativeTo?: number } = {},
): string {
  const text = `${MONTH_NAMES[date.monthIndex].slice(0, SHORT_NAME_LENGTH)} ${date.day}`;
  const differs = options.relativeTo !== undefined && options.relativeTo !== date.year;
  return options.alwaysYear === true || differs ? `${text}, ${date.year}` : text;
}
