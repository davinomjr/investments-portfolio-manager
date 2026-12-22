import { TERMINAL_STATUS, type CashflowStatus, type CashflowWarning, type WarningCode } from "./cashflow-types";

export const STATUS_TONE = {
  OK: "ok",
  FAILED: "failed",
} as const;
export type StatusTone = (typeof STATUS_TONE)[keyof typeof STATUS_TONE];

export type StatusLine = { tone: StatusTone; text: string };
export type Banner = { title: string; lines: string[] };
export type WarningRow = { code: WarningCode; text: string };

export const SYNCING_SUFFIX = " · syncing";

const SYNC_FAILED = "Sync failed";
const DATA_FROM_PREFIX = " · data from ";
const ACCOUNTS_SYNCED_PREFIX = "Accounts synced ";
const ACCOUNTS_NOT_SYNCED = "Accounts not synced yet";

const BANNER_TITLE = {
  FAILED: "Sync Failed",
  STALE: "Data Is Stale",
} as const;
const LAST_SYNC_FAILED = "Last sync failed";
const NO_RECENT_SYNC = "No completed sync in the last 24 hours";
const DATA_STOPS_PREFIX = "Data stops at ";

const INVESTED_UNRELIABLE_TEXT = "Invested figures may be unreliable until the warnings above are resolved.";

const MONTH_NAMES = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"] as const;
const MONTHS_PER_YEAR = MONTH_NAMES.length;
// Accepts a bare YYYY-MM-DD or the date part of an RFC3339 timestamp.
const CALENDAR_DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})(?:$|T)/;

const MS_PER_MINUTE = 60_000;
const MS_PER_HOUR = 60 * MS_PER_MINUTE;
const MS_PER_DAY = 24 * MS_PER_HOUR;

type CalendarDate = { year: number; monthIndex: number; day: number };

function parseCalendarDate(value: string | null): CalendarDate | null {
  if (value === null) return null;
  const match = CALENDAR_DATE_PATTERN.exec(value);
  if (match === null) return null;
  const monthIndex = Number(match[2]) - 1;
  if (monthIndex < 0 || monthIndex >= MONTHS_PER_YEAR) return null;
  return { year: Number(match[1]), monthIndex, day: Number(match[3]) };
}

function formatMonDay(date: CalendarDate): string {
  return `${MONTH_NAMES[date.monthIndex]} ${date.day}`;
}

function formatMonDayYear(date: CalendarDate): string {
  return `${formatMonDay(date)}, ${date.year}`;
}

// Elapsed time is clamped at zero so a clock skew never shows a negative age.
function relativeSince(elapsedMs: number): string {
  if (elapsedMs < MS_PER_MINUTE) return "just now";
  if (elapsedMs < MS_PER_HOUR) return `${Math.floor(elapsedMs / MS_PER_MINUTE)}m ago`;
  if (elapsedMs < MS_PER_DAY) return `${Math.floor(elapsedMs / MS_PER_HOUR)}h ago`;
  return `${Math.floor(elapsedMs / MS_PER_DAY)}d ago`;
}

function elapsedSince(iso: string | null, now: Date): number | null {
  if (iso === null) return null;
  const completed = Date.parse(iso);
  if (Number.isNaN(completed)) return null;
  return Math.max(0, now.getTime() - completed);
}

function baseStatusText(status: CashflowStatus, now: Date): string {
  if (status.failed) {
    const day = parseCalendarDate(status.data_stops_at) ?? parseCalendarDate(status.last_completed_at);
    return day === null ? SYNC_FAILED : `${SYNC_FAILED}${DATA_FROM_PREFIX}${formatMonDay(day)}`;
  }
  const elapsed = elapsedSince(status.last_completed_at, now);
  if (elapsed === null) return ACCOUNTS_NOT_SYNCED;
  return `${ACCOUNTS_SYNCED_PREFIX}${relativeSince(elapsed)}`;
}

export function statusLine(status: CashflowStatus, now: Date): StatusLine {
  const tone = status.failed || status.stale ? STATUS_TONE.FAILED : STATUS_TONE.OK;
  const base = baseStatusText(status, now);
  return { tone, text: status.syncing ? `${base}${SYNCING_SUFFIX}` : base };
}

// Failure wins over staleness: a failed sync can also leave data stale, and
// the failure is the more actionable message.
export function banner(status: CashflowStatus): Banner | null {
  if (!status.failed && !status.stale) return null;

  const title = status.failed ? BANNER_TITLE.FAILED : BANNER_TITLE.STALE;
  const names = status.unhealthy_items.map((item) => item.name);
  const who = names.length > 0 ? names.join(", ") : status.failed ? LAST_SYNC_FAILED : NO_RECENT_SYNC;
  const lines = [who];

  const stopsAt = parseCalendarDate(status.data_stops_at) ?? parseCalendarDate(status.last_completed_at);
  if (stopsAt !== null) lines.push(`${DATA_STOPS_PREFIX}${formatMonDayYear(stopsAt)}`);

  const terminal = status.last_terminal;
  if (terminal !== null && terminal.status === TERMINAL_STATUS.FAILED && terminal.detail.length > 0) {
    lines.push(terminal.detail);
  }

  return { title, lines };
}

export function warningRows(warnings: CashflowWarning[]): WarningRow[] {
  return warnings.map((warning) => ({
    code: warning.code,
    text: typeof warning.count === "number" ? `${warning.message} (${warning.count})` : warning.message,
  }));
}

export function investedNotice(investedUnreliable: boolean): string | null {
  return investedUnreliable ? INVESTED_UNRELIABLE_TEXT : null;
}
