import { describe, expect, it } from "vitest";
import { STATUS_TONE, banner, investedNotice, statusLine, warningRows } from "./cashflow-status";
import { TERMINAL_STATUS, WARNING_CODE, type CashflowStatus, type CashflowWarning, type WarningCode } from "./cashflow-types";

const NOW = new Date("2026-12-22T12:00:00.000Z");
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

function ago(ms: number): string {
  return new Date(NOW.getTime() - ms).toISOString();
}

function status(overrides: Partial<CashflowStatus> = {}): CashflowStatus {
  return {
    syncing: false,
    stale: false,
    failed: false,
    last_completed_at: ago(5 * MINUTE),
    last_terminal: { status: TERMINAL_STATUS.COMPLETED, detail: "", at: ago(5 * MINUTE) },
    data_stops_at: null,
    unhealthy_items: [],
    ...overrides,
  };
}

const FAILED_TERMINAL = { status: TERMINAL_STATUS.FAILED, detail: "Pluggy auth failed", at: ago(MINUTE) };

describe("statusLine", () => {
  it.each([
    ["59s", 59_000, "Accounts synced just now"],
    ["60s", MINUTE, "Accounts synced 1m ago"],
    ["59m", 59 * MINUTE, "Accounts synced 59m ago"],
    ["60m", HOUR, "Accounts synced 1h ago"],
    ["23h", 23 * HOUR, "Accounts synced 23h ago"],
    ["24h", DAY, "Accounts synced 1d ago"],
    ["48h", 2 * DAY, "Accounts synced 2d ago"],
  ])("relative time at %s", (_label, elapsed, outcome) => {
    expect(statusLine(status({ last_completed_at: ago(elapsed) }), NOW)).toEqual({
      tone: STATUS_TONE.OK,
      outcome,
      syncing: false,
    });
  });

  it("reports not synced yet when last_completed_at is null", () => {
    expect(statusLine(status({ last_completed_at: null, last_terminal: null }), NOW)).toEqual({
      tone: STATUS_TONE.OK,
      outcome: "Accounts not synced yet",
      syncing: false,
    });
  });

  it("shows failed with the data date when data_stops_at is set", () => {
    const line = statusLine(status({ failed: true, last_terminal: FAILED_TERMINAL, data_stops_at: "2026-12-17" }), NOW);
    expect(line).toEqual({ tone: STATUS_TONE.FAILED, outcome: "Sync failed · data from Dec 17", syncing: false });
  });

  it("shows just Sync failed when data_stops_at is null, even with a completed date", () => {
    const line = statusLine(status({ failed: true, last_completed_at: "2026-12-16T09:00:00Z", data_stops_at: null }), NOW);
    expect(line).toEqual({ tone: STATUS_TONE.FAILED, outcome: "Sync failed", syncing: false });
  });

  it("uses the failed tone for stale data without failing", () => {
    const line = statusLine(status({ stale: true, last_completed_at: ago(3 * DAY) }), NOW);
    expect(line).toEqual({ tone: STATUS_TONE.FAILED, outcome: "Accounts synced 3d ago", syncing: false });
  });

  it("uses the failed tone for an unhealthy item even with a fresh completed job", () => {
    const line = statusLine(
      status({ unhealthy_items: [{ name: "Banco A", reason: "LOGIN_ERROR" }] }),
      NOW,
    );
    expect(line).toEqual({ tone: STATUS_TONE.FAILED, outcome: "Accounts synced 5m ago", syncing: false });
  });

  it("reports syncing separately after a completed job", () => {
    const line = statusLine(status({ syncing: true, last_completed_at: ago(5 * MINUTE) }), NOW);
    expect(line).toEqual({ tone: STATUS_TONE.OK, outcome: "Accounts synced 5m ago", syncing: true });
  });

  it("keeps the failed outcome and tone while syncing after a failed job", () => {
    const line = statusLine(status({ syncing: true, failed: true, data_stops_at: "2026-12-17" }), NOW);
    expect(line).toEqual({ tone: STATUS_TONE.FAILED, outcome: "Sync failed · data from Dec 17", syncing: true });
  });
});

describe("banner", () => {
  it("returns null for a healthy status", () => {
    expect(banner(status())).toBeNull();
  });

  it("returns null while syncing a healthy status", () => {
    expect(banner(status({ syncing: true }))).toBeNull();
  });

  it("shows the stale title and reasons", () => {
    expect(banner(status({ stale: true, last_completed_at: ago(2 * DAY), data_stops_at: "2026-12-20" }))).toEqual({
      title: "Data Is Stale",
      lines: ["No completed sync in the last 24 hours", "Data stops at Dec 20, 2026"],
    });
  });

  it("omits the stop date when data_stops_at is null, without falling back to last_completed_at", () => {
    const result = banner(status({ stale: true, last_completed_at: "2026-12-18T08:00:00Z", data_stops_at: null }));
    expect(result?.lines).toEqual(["No completed sync in the last 24 hours"]);
  });

  it("shows the failed title even when the status is also stale", () => {
    const result = banner(status({ failed: true, stale: true, data_stops_at: "2026-12-17", last_terminal: FAILED_TERMINAL }));
    expect(result?.title).toBe("Sync Failed");
  });

  it("shows a connection problem for an unhealthy item after a fresh completed job", () => {
    const result = banner(status({ unhealthy_items: [{ name: "Banco A", reason: "LOGIN_ERROR" }] }));
    expect(result).toEqual({ title: "Connection Problem", lines: ["Not updating: Banco A"] });
  });

  it("names every unhealthy institution in the unhealthy-only banner", () => {
    const result = banner(
      status({
        unhealthy_items: [
          { name: "Banco A", reason: "LOGIN_ERROR" },
          { name: "Corretora B", reason: "OUTDATED" },
        ],
      }),
    );
    expect(result?.lines[0]).toBe("Not updating: Banco A, Corretora B");
  });

  it("adds the stop date to the unhealthy-only banner when data_stops_at is set", () => {
    const result = banner(status({ unhealthy_items: [{ name: "Banco A", reason: "LOGIN_ERROR" }], data_stops_at: "2026-12-21" }));
    expect(result?.lines).toEqual(["Not updating: Banco A", "Data stops at Dec 21, 2026"]);
  });

  it("omits the last error line from the unhealthy-only banner", () => {
    const result = banner(status({ unhealthy_items: [{ name: "Banco A", reason: "LOGIN_ERROR" }], last_terminal: FAILED_TERMINAL }));
    expect(result?.lines).toEqual(["Not updating: Banco A"]);
  });

  it("keeps Sync Failed with the institution names when an item is also unhealthy", () => {
    const result = banner(
      status({
        failed: true,
        data_stops_at: "2026-12-17",
        unhealthy_items: [{ name: "Banco A", reason: "LOGIN_ERROR" }],
        last_terminal: FAILED_TERMINAL,
      }),
    );
    expect(result).toEqual({
      title: "Sync Failed",
      lines: ["Banco A", "Data stops at Dec 17, 2026", "Pluggy auth failed"],
    });
  });

  it("uses the last sync failed reason when no institution is unhealthy", () => {
    const result = banner(status({ failed: true, data_stops_at: "2026-12-17" }));
    expect(result?.lines[0]).toBe("Last sync failed");
  });

  it("shows the failed detail text when the last terminal job failed", () => {
    const result = banner(status({ failed: true, data_stops_at: "2026-12-17", last_terminal: FAILED_TERMINAL }));
    expect(result?.lines).toEqual(["Last sync failed", "Data stops at Dec 17, 2026", "Pluggy auth failed"]);
  });

  it("omits an empty failed detail", () => {
    const result = banner(
      status({ failed: true, data_stops_at: "2026-12-17", last_terminal: { status: TERMINAL_STATUS.FAILED, detail: "", at: ago(MINUTE) } }),
    );
    expect(result?.lines).toEqual(["Last sync failed", "Data stops at Dec 17, 2026"]);
  });

  it("omits the detail when the last terminal job completed", () => {
    const result = banner(
      status({ stale: true, last_terminal: { status: TERMINAL_STATUS.COMPLETED, detail: "should not show", at: ago(MINUTE) } }),
    );
    expect(result?.lines).not.toContain("should not show");
  });

  it("still shows the failed banner while a retry is syncing", () => {
    const result = banner(status({ syncing: true, failed: true, data_stops_at: "2026-12-17", last_terminal: FAILED_TERMINAL }));
    expect(result?.title).toBe("Sync Failed");
  });
});

describe("warningRows", () => {
  it("returns no rows for no warnings", () => {
    expect(warningRows([])).toEqual([]);
  });

  it("passes a rule_skipped warning through with its message and no count", () => {
    const warnings: CashflowWarning[] = [
      { code: WARNING_CODE.RULE_SKIPPED, message: 'Rule "fake bad" is not applied: fake problem.', count: null },
    ];
    expect(warningRows(warnings)).toEqual([{ code: WARNING_CODE.RULE_SKIPPED, text: 'Rule "fake bad" is not applied: fake problem.' }]);
  });

  it("renders a code this build no longer knows, as an older backend sends, without throwing", () => {
    const warnings = [{ code: "rule_unmatched", message: "Rule no_match matches no rows.", count: null }] as unknown as CashflowWarning[];
    expect(warningRows(warnings)).toEqual([{ code: "rule_unmatched", text: "Rule no_match matches no rows." }]);
  });

  it("appends the count only when it is a number", () => {
    const warnings: CashflowWarning[] = [
      { code: WARNING_CODE.UNPARSED_DATES, message: "Some dates could not be read", count: 3 },
      { code: WARNING_CODE.RESERVE_MISSING, message: "No reserve set", count: null },
      { code: WARNING_CODE.CREDITS_WITHOUT_SOURCE, message: "Credits without a source", count: 0 },
    ];
    expect(warningRows(warnings)).toEqual([
      { code: WARNING_CODE.UNPARSED_DATES, text: "Some dates could not be read (3)" },
      { code: WARNING_CODE.RESERVE_MISSING, text: "No reserve set" },
      { code: WARNING_CODE.CREDITS_WITHOUT_SOURCE, text: "Credits without a source (0)" },
    ]);
  });

  it("keeps the order given by the API", () => {
    const warnings: CashflowWarning[] = [
      { code: WARNING_CODE.RESERVE_MISSING, message: "b", count: null },
      { code: WARNING_CODE.UNPARSED_DATES, message: "a", count: null },
    ];
    expect(warningRows(warnings).map((row) => row.code)).toEqual([WARNING_CODE.RESERVE_MISSING, WARNING_CODE.UNPARSED_DATES]);
  });
});

describe("investedNotice", () => {
  it("returns null when the invested figures are reliable", () => {
    expect(investedNotice(false)).toBeNull();
  });

  it("returns the fixed notice when the invested figures are unreliable", () => {
    expect(investedNotice(true)).toBe("Invested figures may be unreliable.");
  });
});

describe("held-out warning wording", () => {
  it("words a held-out item itself and keeps its count", () => {
    const warnings = [{ code: WARNING_CODE.FOREIGN_ACCOUNT_HELD_OUT, message: "server text", count: 2 }];
    expect(warningRows(warnings)).toEqual([
      {
        code: WARNING_CODE.FOREIGN_ACCOUNT_HELD_OUT,
        text: "A connected item is left out of every figure until its rows can be counted. Accounts left out: (2)",
      },
    ]);
  });
});

describe("provider warning wording", () => {
  it.each([
    [WARNING_CODE.PROVIDER_NOT_LISTED, undefined, "A provider account is set up, but its item is not connected, so it is left out of every figure."],
    [WARNING_CODE.PROVIDER_NOT_READY, undefined, "The provider account is connected but not ready yet, so its figures are not counted yet."],
    [WARNING_CODE.PROVIDER_RSU_STALE, undefined, "No RSU marker has matched a foreign account row for 100 days, so the markers may be out of date."],
    [WARNING_CODE.PROVIDER_RATE_MISSING, 3, "Some foreign account rows have no exchange rate yet, so they are left out of every figure. (3)"],
    [WARNING_CODE.PROVIDER_CONVERSION_UNMATCHED, 2, "Some conversions to reais have no bank credit of the same amount within 5 days. (2)"],
    [WARNING_CODE.PROVIDER_DOUBLE_COUNT, 4, "Some bank rows from the foreign account have a manual kind that counts their money twice. (4)"],
  ])("words %s with its count", (code, count, text) => {
    expect(warningRows([{ code, message: "server text", count: count ?? null }])).toEqual([{ code, text }]);
  });

  it("keeps the server message for an unknown code", () => {
    const warnings = [{ code: "future_code" as WarningCode, message: "server text", count: null }];
    expect(warningRows(warnings)).toEqual([{ code: "future_code", text: "server text" }]);
  });

  it("does not take an inherited property name as wording", () => {
    const warnings = [{ code: "constructor" as WarningCode, message: "server text", count: null }];
    expect(warningRows(warnings)).toEqual([{ code: "constructor", text: "server text" }]);
  });
});
