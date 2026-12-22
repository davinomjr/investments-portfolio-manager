import { describe, expect, it } from "vitest";
import { banner, investedNotice, statusLine, warningRows } from "./cashflow-status";
import { TERMINAL_STATUS, WARNING_CODE, type CashflowStatus, type CashflowWarning } from "./cashflow-types";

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

describe("statusLine", () => {
  it.each([
    ["59s", 59_000, "Accounts synced just now"],
    ["60s", MINUTE, "Accounts synced 1m ago"],
    ["59m", 59 * MINUTE, "Accounts synced 59m ago"],
    ["60m", HOUR, "Accounts synced 1h ago"],
    ["23h", 23 * HOUR, "Accounts synced 23h ago"],
    ["24h", DAY, "Accounts synced 1d ago"],
    ["48h", 2 * DAY, "Accounts synced 2d ago"],
  ])("relative time at %s", (_label, elapsed, text) => {
    expect(statusLine(status({ last_completed_at: ago(elapsed) }), NOW)).toEqual({ tone: "ok", text });
  });

  it("reports not synced yet when last_completed_at is null", () => {
    expect(statusLine(status({ last_completed_at: null, last_terminal: null }), NOW)).toEqual({
      tone: "ok",
      text: "Accounts not synced yet",
    });
  });

  it("shows failed with the data date when data_stops_at is set", () => {
    const line = statusLine(
      status({ failed: true, last_terminal: { status: TERMINAL_STATUS.FAILED, detail: "x", at: ago(MINUTE) }, data_stops_at: "2026-12-17" }),
      NOW,
    );
    expect(line).toEqual({ tone: "failed", text: "Sync failed · data from Dec 17" });
  });

  it("falls back to the last_completed_at date when data_stops_at is null", () => {
    const line = statusLine(status({ failed: true, last_completed_at: "2026-12-16T09:00:00Z" }), NOW);
    expect(line).toEqual({ tone: "failed", text: "Sync failed · data from Dec 16" });
  });

  it("shows just Sync failed when no date is known", () => {
    const line = statusLine(status({ failed: true, last_completed_at: null, data_stops_at: null }), NOW);
    expect(line).toEqual({ tone: "failed", text: "Sync failed" });
  });

  it("uses the failed tone for stale data without failing", () => {
    const line = statusLine(status({ stale: true, last_completed_at: ago(3 * DAY) }), NOW);
    expect(line).toEqual({ tone: "failed", text: "Accounts synced 3d ago" });
  });

  it("appends the syncing suffix to the previous outcome after a completed job", () => {
    const line = statusLine(status({ syncing: true, last_completed_at: ago(5 * MINUTE) }), NOW);
    expect(line).toEqual({ tone: "ok", text: "Accounts synced 5m ago · syncing" });
  });

  it("keeps the failed text and tone while syncing after a failed job", () => {
    const line = statusLine(status({ syncing: true, failed: true, data_stops_at: "2026-12-17" }), NOW);
    expect(line).toEqual({ tone: "failed", text: "Sync failed · data from Dec 17 · syncing" });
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

  it("shows the failed title even when the status is also stale", () => {
    const result = banner(
      status({ failed: true, stale: true, data_stops_at: "2026-12-17", last_terminal: { status: TERMINAL_STATUS.FAILED, detail: "Pluggy auth failed", at: ago(MINUTE) } }),
    );
    expect(result?.title).toBe("Sync Failed");
  });

  it("names the unhealthy institutions joined with commas", () => {
    const result = banner(
      status({
        failed: true,
        data_stops_at: "2026-12-17",
        unhealthy_items: [
          { name: "Banco A", reason: "LOGIN_ERROR" },
          { name: "Corretora B", reason: "OUTDATED" },
        ],
      }),
    );
    expect(result?.lines[0]).toBe("Banco A, Corretora B");
  });

  it("uses the last sync failed reason when no institution is unhealthy", () => {
    const result = banner(status({ failed: true, data_stops_at: "2026-12-17" }));
    expect(result?.lines[0]).toBe("Last sync failed");
  });

  it("shows the failed detail text when the last terminal job failed", () => {
    const result = banner(
      status({ failed: true, data_stops_at: "2026-12-17", last_terminal: { status: TERMINAL_STATUS.FAILED, detail: "Pluggy auth failed", at: ago(MINUTE) } }),
    );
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
    const result = banner(
      status({ syncing: true, failed: true, data_stops_at: "2026-12-17", last_terminal: { status: TERMINAL_STATUS.FAILED, detail: "Pluggy auth failed", at: ago(MINUTE) } }),
    );
    expect(result?.title).toBe("Sync Failed");
  });

  it("takes the stop date from last_completed_at when data_stops_at is null", () => {
    const result = banner(status({ stale: true, last_completed_at: "2026-12-18T08:00:00Z" }));
    expect(result?.lines).toContain("Data stops at Dec 18, 2026");
  });
});

describe("warningRows", () => {
  it("returns no rows for no warnings", () => {
    expect(warningRows([])).toEqual([]);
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
    expect(investedNotice(true)).toBe("Invested figures may be unreliable until the warnings above are resolved.");
  });
});
