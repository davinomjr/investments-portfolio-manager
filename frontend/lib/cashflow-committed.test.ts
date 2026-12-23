import { describe, expect, it } from "vitest";
import { COMMITTED_LABEL, committedRows } from "./cashflow-committed";
import { NO_VALUE } from "./cashflow-format";
import type { Committed, CommittedMonth } from "./cashflow-types";

const CURRENT = "2026-12";

function month(value: string, cents: number, count: number): CommittedMonth {
  return { month: value, cents, count, rows: [] };
}

function committed(overrides: Partial<Committed> = {}): Committed {
  return { total_cents: 0, due_now: null, months: [], ...overrides };
}

describe("committedRows", () => {
  it("is null when nothing is committed", () => {
    expect(committedRows(committed(), CURRENT)).toBeNull();
  });

  it("shows only Due Now and the total when there are no later months", () => {
    const rows = committedRows(committed({ due_now: month(CURRENT, 150_000, 2), total_cents: 150_000 }), CURRENT);
    expect(rows).toEqual([
      { key: "due-now", label: COMMITTED_LABEL.DUE_NOW, amount: "R$ 1.500", purchases: "2 purchases", emphasis: true, total: false, amountMoney: true },
      { key: "total", label: COMMITTED_LABEL.TOTAL, amount: "R$ 1.500", purchases: "", emphasis: false, total: true, amountMoney: true },
    ]);
  });

  it("omits Due Now when due_now is null and lists the months that have rows", () => {
    const rows = committedRows(committed({ months: [month("2027-01", 20_000, 1)], total_cents: 20_000 }), CURRENT);
    expect(rows).toEqual([
      { key: "month:2027-01", label: "January 2027", amount: "R$ 200", purchases: "1 purchase", emphasis: false, total: false, amountMoney: true },
      { key: "total", label: COMMITTED_LABEL.TOTAL, amount: "R$ 200", purchases: "", emphasis: false, total: true, amountMoney: true },
    ]);
  });

  it("skips calendar months in the window that have no rows", () => {
    // Current 2026-12: the window is Jan to Apr 2027. Feb 2027 has no rows, so it gets no row.
    const rows = committedRows(
      committed({
        months: [month("2027-01", 10_000, 1), month("2027-03", 30_000, 2)],
        total_cents: 40_000,
      }),
      CURRENT,
    );
    expect(rows?.map((row) => row.key)).toEqual(["month:2027-01", "month:2027-03", "total"]);
  });

  it("folds months after the window into Later, including after a gap", () => {
    // Window is Jan to Apr 2027. Jan and Mar show. Jul 2027, Dec 2027 and Feb 2028 fold into Later.
    const rows = committedRows(
      committed({
        months: [month("2027-01", 10_000, 1), month("2027-03", 20_000, 1), month("2027-07", 30_000, 2), month("2027-12", 40_000, 1), month("2028-02", 50_000, 3)],
        total_cents: 150_000,
      }),
      CURRENT,
    );
    expect(rows).toEqual([
      { key: "month:2027-01", label: "January 2027", amount: "R$ 100", purchases: "1 purchase", emphasis: false, total: false, amountMoney: true },
      { key: "month:2027-03", label: "March 2027", amount: "R$ 200", purchases: "1 purchase", emphasis: false, total: false, amountMoney: true },
      { key: "later", label: COMMITTED_LABEL.LATER, amount: "R$ 1.200", purchases: NO_VALUE, emphasis: false, total: false, amountMoney: true },
      { key: "total", label: COMMITTED_LABEL.TOTAL, amount: "R$ 1.500", purchases: "", emphasis: false, total: true, amountMoney: true },
    ]);
  });

  it("shows the fourth calendar month after the current month and folds the fifth", () => {
    const rows = committedRows(
      committed({ months: [month("2027-04", 10_000, 1), month("2027-05", 20_000, 1)], total_cents: 30_000 }),
      CURRENT,
    );
    expect(rows?.map((row) => row.key)).toEqual(["month:2027-04", "later", "total"]);
    expect(rows?.[1]).toMatchObject({ label: COMMITTED_LABEL.LATER, amount: "R$ 200" });
  });

  it("rolls the window over the year boundary", () => {
    const rows = committedRows(committed({ months: [month("2027-02", 10_000, 1)], total_cents: 10_000 }), "2026-11");
    expect(rows?.map((row) => row.key)).toEqual(["month:2027-02", "total"]);
  });

  it("folds the window's leftovers into one Later row with the summed amount and a dash", () => {
    const months = ["2027-01", "2027-02", "2027-03", "2027-04", "2027-05", "2027-06"].map((value, index) =>
      month(value, 10_000 * (index + 1), index % 2 === 0 ? 0 : 2),
    );
    const rows = committedRows(committed({ months, total_cents: 210_000 }), CURRENT);
    expect(rows).toEqual([
      { key: "month:2027-01", label: "January 2027", amount: "R$ 100", purchases: "0 purchases", emphasis: false, total: false, amountMoney: true },
      { key: "month:2027-02", label: "February 2027", amount: "R$ 200", purchases: "2 purchases", emphasis: false, total: false, amountMoney: true },
      { key: "month:2027-03", label: "March 2027", amount: "R$ 300", purchases: "0 purchases", emphasis: false, total: false, amountMoney: true },
      { key: "month:2027-04", label: "April 2027", amount: "R$ 400", purchases: "2 purchases", emphasis: false, total: false, amountMoney: true },
      { key: "later", label: COMMITTED_LABEL.LATER, amount: "R$ 1.100", purchases: NO_VALUE, emphasis: false, total: false, amountMoney: true },
      { key: "total", label: COMMITTED_LABEL.TOTAL, amount: "R$ 2.100", purchases: "", emphasis: false, total: true, amountMoney: true },
    ]);
  });

  it("shows the total the API sent instead of recomputing it", () => {
    const rows = committedRows(committed({ due_now: month(CURRENT, 10_000, 1), months: [month("2027-01", 10_000, 1)], total_cents: 99_999 }), CURRENT);
    expect(rows?.at(-1)).toMatchObject({ label: COMMITTED_LABEL.TOTAL, amount: "R$ 1.000" });
  });

  it("shows zero-count months with zero purchases", () => {
    const rows = committedRows(committed({ months: [month("2027-01", 0, 0)], total_cents: 0 }), CURRENT);
    expect(rows?.[0]).toMatchObject({ amount: "R$ 0", purchases: "0 purchases" });
  });
});
