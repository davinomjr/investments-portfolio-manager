import { TERMINAL_STATUS, type CashflowStatus, type CashflowWarning, type WarningCode } from "./cashflow-types";

export const STATUS_TONE = {
  OK: "ok",
  FAILED: "failed",
} as const;
export type StatusTone = (typeof STATUS_TONE)[keyof typeof STATUS_TONE];

// The one place the status colours are declared; header and banner read from it.
export const STATUS_TONE_STYLE: Record<StatusTone, { dot: string; text: string; card: string; heading: string; body: string }> = {
  [STATUS_TONE.OK]: {
    dot: "bg-emerald-300",
    text: "text-emerald-300",
    card: "border-emerald-300/30 bg-emerald-500/10",
    heading: "text-emerald-100",
    body: "text-emerald-50/85",
  },
  [STATUS_TONE.FAILED]: {
    dot: "bg-rose-300",
    text: "text-rose-300",
    card: "border-rose-300/40 bg-rose-500/10",
    heading: "text-rose-100",
    body: "text-rose-50/85",
  },
};

export type StatusLine = { tone: StatusTone; outcome: string; syncing: boolean };
export type Banner = { title: string; lines: string[] };
export type WarningRow = { code: WarningCode; text: string };

const SYNC_FAILED = "Sync failed";
const DATA_FROM_PREFIX = " · data from ";
const ACCOUNTS_SYNCED_PREFIX = "Accounts synced ";
const ACCOUNTS_NOT_SYNCED = "Accounts not synced yet";

const BANNER_TITLE = {
  FAILED: "Sync Failed",
  STALE: "Data Is Stale",
  CONNECTION: "Connection Problem",
} as const;
const LAST_SYNC_FAILED = "Last sync failed";
const NO_RECENT_SYNC = "No completed sync in the last 24 hours";
const NOT_UPDATING_PREFIX = "Not updating: ";
const DATA_STOPS_PREFIX = "Data stops at ";

const INVESTED_UNRELIABLE_TEXT = "Invested figures may be unreliable.";

const MONTH_NAMES = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"] as const;
const MONTHS_PER_YEAR = MONTH_NAMES.length;
// A bare YYYY-MM-DD, as the backend sends data_stops_at.
const CALENDAR_DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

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
  // A completion stamp a little ahead of this clock would otherwise show a negative age.
  return Math.max(0, now.getTime() - completed);
}

function baseOutcome(status: CashflowStatus, now: Date): string {
  if (status.failed) {
    const day = parseCalendarDate(status.data_stops_at);
    return day === null ? SYNC_FAILED : `${SYNC_FAILED}${DATA_FROM_PREFIX}${formatMonDay(day)}`;
  }
  const elapsed = elapsedSince(status.last_completed_at, now);
  if (elapsed === null) return ACCOUNTS_NOT_SYNCED;
  return `${ACCOUNTS_SYNCED_PREFIX}${relativeSince(elapsed)}`;
}

export function statusLine(status: CashflowStatus, now: Date): StatusLine {
  const needsAttention = status.failed || status.stale || status.unhealthy_items.length > 0;
  return {
    tone: needsAttention ? STATUS_TONE.FAILED : STATUS_TONE.OK,
    outcome: baseOutcome(status, now),
    syncing: status.syncing,
  };
}

// Failure wins over staleness, and both win over an unhealthy item on a fresh
// sync: a failed or stale sync is the more urgent message.
export function banner(status: CashflowStatus): Banner | null {
  const names = status.unhealthy_items.map((item) => item.name);
  const hasUnhealthy = names.length > 0;
  if (!status.failed && !status.stale && !hasUnhealthy) return null;

  const stopsAt = parseCalendarDate(status.data_stops_at);
  const stopLine = stopsAt === null ? [] : [`${DATA_STOPS_PREFIX}${formatMonDayYear(stopsAt)}`];

  if (!status.failed && !status.stale) {
    return { title: BANNER_TITLE.CONNECTION, lines: [`${NOT_UPDATING_PREFIX}${names.join(", ")}`, ...stopLine] };
  }

  const title = status.failed ? BANNER_TITLE.FAILED : BANNER_TITLE.STALE;
  const who = hasUnhealthy ? names.join(", ") : status.failed ? LAST_SYNC_FAILED : NO_RECENT_SYNC;
  const lines = [who, ...stopLine];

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
