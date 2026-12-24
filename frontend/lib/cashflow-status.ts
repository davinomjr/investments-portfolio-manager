import { formatMonDay, parseCalendarDate } from "./cashflow-format";
import {
  BAD_BODY_CLASS,
  BAD_CARD_CLASS,
  BAD_DOT_CLASS,
  BAD_HEADING_CLASS,
  BAD_TEXT_CLASS,
  GOOD_BODY_CLASS,
  GOOD_CARD_CLASS,
  GOOD_DOT_CLASS,
  GOOD_HEADING_CLASS,
  GOOD_TEXT_CLASS,
} from "./cashflow-style";
import { TERMINAL_STATUS, WARNING_CODE, type CashflowStatus, type CashflowWarning, type WarningCode } from "./cashflow-types";

export const STATUS_TONE = {
  OK: "ok",
  FAILED: "failed",
} as const;
export type StatusTone = (typeof STATUS_TONE)[keyof typeof STATUS_TONE];

// The one place the status colours are declared; header and banner read from it.
export const STATUS_TONE_STYLE: Record<StatusTone, { dot: string; text: string; card: string; heading: string; body: string }> = {
  [STATUS_TONE.OK]: {
    dot: GOOD_DOT_CLASS,
    text: GOOD_TEXT_CLASS,
    card: GOOD_CARD_CLASS,
    heading: GOOD_HEADING_CLASS,
    body: GOOD_BODY_CLASS,
  },
  [STATUS_TONE.FAILED]: {
    dot: BAD_DOT_CLASS,
    text: BAD_TEXT_CLASS,
    card: BAD_CARD_CLASS,
    heading: BAD_HEADING_CLASS,
    body: BAD_BODY_CLASS,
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

const MS_PER_MINUTE = 60_000;
const MS_PER_HOUR = 60 * MS_PER_MINUTE;
const MS_PER_DAY = 24 * MS_PER_HOUR;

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
  const stopLine = stopsAt === null ? [] : [`${DATA_STOPS_PREFIX}${formatMonDay(stopsAt, { alwaysYear: true })}`];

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

// Owner-facing wording for codes the page words itself. Unknown codes keep the server message.
// The held-out text covers a held item with no foreign account too: a provider item can be held while not ready.
const WARNING_TEXT: Partial<Record<WarningCode, string>> = {
  [WARNING_CODE.FOREIGN_ACCOUNT_HELD_OUT]: "A connected item is left out of every figure until its rows can be counted. Accounts left out:",
  [WARNING_CODE.PROVIDER_NOT_LISTED]: "A provider account is set up, but its item is not connected, so it is left out of every figure.",
  [WARNING_CODE.PROVIDER_NOT_READY]: "The provider account is connected but not ready yet, so its figures are not counted yet.",
  [WARNING_CODE.PROVIDER_RSU_STALE]: "No RSU marker has matched a foreign account row for 100 days, so the markers may be out of date.",
  [WARNING_CODE.PROVIDER_RATE_MISSING]: "Some foreign account rows have no exchange rate yet, so they are left out of every figure.",
  [WARNING_CODE.PROVIDER_CONVERSION_UNMATCHED]: "Some conversions to reais have no bank credit of the same amount within 5 days.",
  [WARNING_CODE.PROVIDER_DOUBLE_COUNT]: "Some bank rows from the foreign account have a manual kind that counts their money twice.",
};

export function warningRows(warnings: CashflowWarning[]): WarningRow[] {
  return warnings.map((warning) => {
    const base = Object.prototype.hasOwnProperty.call(WARNING_TEXT, warning.code) ? WARNING_TEXT[warning.code] ?? warning.message : warning.message;
    return {
      code: warning.code,
      text: typeof warning.count === "number" ? `${base} (${warning.count})` : base,
    };
  });
}

export function investedNotice(investedUnreliable: boolean): string | null {
  return investedUnreliable ? INVESTED_UNRELIABLE_TEXT : null;
}
