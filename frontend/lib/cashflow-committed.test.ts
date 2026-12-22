import { describe, expect, it } from "vitest";
import { COMMITTED_LABEL, committedRows } from "./cashflow-committed";
import type { Committed, CommittedMonth } from "./cashflow-types";

function month(value: string, cents: number, count: number): CommittedMonth {
  return { month: value, cents, count, rows: [] };
}

function committed(overrides: Partial<Committed> = {}): Committed {
  return { total_cents: 0, due_now: null, months: [], ...overrides };
}

describe("committedRows", () => {
  it("is null when nothing is committed", () => {
    expect(committedRows(committed())).toBeNull();
  });

  it("shows only Due Now and the total when there are no later months", () => {
    const rows = committedRows(committed({ due_now: month("2026-12", 150_000, 2), total_cents: 150_000 }));
    expect(rows).toEqual([
      { key: "due-now", label: COMMITTED_LABEL.DUE_NOW, amount: "R$ 1.500", purchases: "2 purchases", emphasis: true, total: false },
      { key: "total", label: COMMITTED_LABEL.TOTAL, amount: "R$ 1.500", purchases: "", emphasis: false, total: true },
    ]);
  });

  it("lists two later months as their own rows after Due Now", () => {
    const rows = committedRows(
      committed({
        due_now: month("2026-12", 10_000, 1),
        months: [month("2027-01", 20_000, 1), month("2027-02", 30_000, 3)],
        total_cents: 60_000,
      }),
    );
    expect(rows).toEqual([
      { key: "due-now", label: COMMITTED_LABEL.DUE_NOW, amount: "R$ 100", purchases: "1 purchase", emphasis: true, total: false },
      { key: "month:2027-01", label: "January 2027", amount: "R$ 200", purchases: "1 purchase", emphasis: false, total: false },
      { key: "month:2027-02", label: "February 2027", amount: "R$ 300", purchases: "3 purchases", emphasis: false, total: false },
      { key: "total", label: COMMITTED_LABEL.TOTAL, amount: "R$ 600", purchases: "", emphasis: false, total: true },
    ]);
  });

  it("lists exactly four later months without a Later row", () => {
    const months = ["2027-01", "2027-02", "2027-03", "2027-04"].map((value) => month(value, 10_000, 1));
    const rows = committedRows(committed({ months, total_cents: 40_000 }));
    expect(rows?.map((row) => row.key)).toEqual(["month:2027-01", "month:2027-02", "month:2027-03", "month:2027-04", "total"]);
    expect(rows?.some((row) => row.label === COMMITTED_LABEL.LATER)).toBe(false);
  });

  it("folds every month after the first four into one Later row", () => {
    const months = ["2027-01", "2027-02", "2027-03", "2027-04", "2027-05", "2027-06"].map((value, index) =>
      month(value, 10_000 * (index + 1), index % 2 === 0 ? 0 : 2),
    );
    const total = 10_000 + 20_000 + 30_000 + 40_000 + 50_000 + 60_000;
    const rows = committedRows(committed({ months, total_cents: total }));
    expect(rows).toEqual([
      { key: "month:2027-01", label: "January 2027", amount: "R$ 100", purchases: "0 purchases", emphasis: false, total: false },
      { key: "month:2027-02", label: "February 2027", amount: "R$ 200", purchases: "2 purchases", emphasis: false, total: false },
      { key: "month:2027-03", label: "March 2027", amount: "R$ 300", purchases: "0 purchases", emphasis: false, total: false },
      { key: "month:2027-04", label: "April 2027", amount: "R$ 400", purchases: "2 purchases", emphasis: false, total: false },
      { key: "later", label: COMMITTED_LABEL.LATER, amount: "R$ 1.100", purchases: "2 purchases", emphasis: false, total: false },
      { key: "total", label: COMMITTED_LABEL.TOTAL, amount: "R$ 2.100", purchases: "", emphasis: false, total: true },
    ]);
  });

  it("shows the total the API sent instead of recomputing it", () => {
    const rows = committedRows(committed({ due_now: month("2026-12", 10_000, 1), months: [month("2027-01", 10_000, 1)], total_cents: 99_999 }));
    expect(rows?.at(-1)).toMatchObject({ label: COMMITTED_LABEL.TOTAL, amount: "R$ 1.000" });
  });

  it("shows zero-count months with zero purchases", () => {
    const rows = committedRows(committed({ months: [month("2027-01", 0, 0)], total_cents: 0 }));
    expect(rows?.[0]).toMatchObject({ amount: "R$ 0", purchases: "0 purchases" });
  });
});
