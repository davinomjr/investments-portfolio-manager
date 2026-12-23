import { describe, expect, it } from "vitest";
import { BILL_MATCH, BILL_MATCH_SYMBOL, BILL_MATCH_TEXT, BILLS_SHOWN, billRows, dueDateText, splitBills } from "./cashflow-bills";
import { NO_VALUE } from "./cashflow-format";
import { BILL_STATUS, type Bill } from "./cashflow-types";

const YEAR = 2026;

function bill(overrides: Partial<Bill> = {}): Bill {
  return {
    bill_id: "bill-1",
    account_id: "acc-1",
    card: "Nubank",
    due_date: "2026-03-05",
    closing_date: "2026-02-25",
    status: BILL_STATUS.CLOSED,
    total_cents: 123_400,
    matches: true,
    diff_cents: 0,
    ...overrides,
  };
}

describe("dueDateText", () => {
  it("shows month and day without the year in the current year", () => {
    expect(dueDateText("2026-03-05", YEAR)).toBe("Mar 5");
  });

  it("adds the year when it is not the current year", () => {
    expect(dueDateText("2027-01-10", YEAR)).toBe("Jan 10, 2027");
  });

  it("shows the no-value dash for a malformed date", () => {
    expect(dueDateText("05/03/2026", YEAR)).toBe(NO_VALUE);
  });
});

describe("billRows", () => {
  it("is empty for no bills", () => {
    expect(billRows([], YEAR)).toEqual([]);
  });

  it("marks an open bill as Open with no symbol and the dash for a missing total", () => {
    const [row] = billRows([bill({ status: BILL_STATUS.OPEN, total_cents: null, matches: null, diff_cents: null })], YEAR);
    expect(row).toMatchObject({
      card: "Nubank",
      due: "Mar 5",
      total: NO_VALUE,
      match: { state: BILL_MATCH.OPEN, symbol: null, text: BILL_MATCH_TEXT.OPEN },
    });
  });

  it("marks an open bill as Open even when it has a total", () => {
    const [row] = billRows([bill({ status: BILL_STATUS.OPEN, total_cents: 50_000, matches: null, diff_cents: null })], YEAR);
    expect(row).toMatchObject({ total: "R$ 500", match: { state: BILL_MATCH.OPEN, symbol: null, text: BILL_MATCH_TEXT.OPEN } });
  });

  it("marks a closed bill with no total as No total", () => {
    const [row] = billRows([bill({ total_cents: null, matches: null, diff_cents: null })], YEAR);
    expect(row).toMatchObject({ total: NO_VALUE, match: { state: BILL_MATCH.NO_TOTAL, symbol: null, text: BILL_MATCH_TEXT.NO_TOTAL } });
  });

  it("marks a matching closed bill with a check symbol and the word Matches", () => {
    const [row] = billRows([bill({ matches: true, diff_cents: 0 })], YEAR);
    expect(row).toMatchObject({
      total: "R$ 1.234",
      match: { state: BILL_MATCH.MATCHED, symbol: BILL_MATCH_SYMBOL.MATCHED, text: "Matches" },
    });
  });

  it("shows the absolute difference when the bill differs", () => {
    const [over] = billRows([bill({ matches: false, diff_cents: 1_250 })], YEAR);
    const [under] = billRows([bill({ matches: false, diff_cents: -1_250 })], YEAR);
    const differs = { state: BILL_MATCH.DIFFERS, symbol: BILL_MATCH_SYMBOL.DIFFERS, text: "Differs by", amount: { text: "R$ 13", money: true } };
    expect(over.match).toEqual(differs);
    expect(under.match).toEqual(differs);
  });

  it("marks the total as money when there is one, and not when it is missing", () => {
    const [withTotal] = billRows([bill({ total_cents: 123_400 })], YEAR);
    const [withoutTotal] = billRows([bill({ total_cents: null, matches: null, diff_cents: null })], YEAR);
    expect(withTotal.totalMoney).toBe(true);
    expect(withoutTotal.totalMoney).toBe(false);
  });

  it("has no money amount for the Open, No total and Matches states", () => {
    const states = billRows(
      [
        bill({ status: BILL_STATUS.OPEN, matches: null, diff_cents: null }),
        bill({ total_cents: null, matches: null, diff_cents: null }),
        bill({ matches: true, diff_cents: 0 }),
      ],
      YEAR,
    );
    expect(states.map((row) => row.match.amount)).toEqual([null, null, null]);
  });

  it("keeps the API order", () => {
    const rows = billRows([bill({ bill_id: "b", card: "Second" }), bill({ bill_id: "a", card: "First" })], YEAR);
    expect(rows.map((row) => row.card)).toEqual(["Second", "First"]);
  });

  it("uses the year rule for each bill's own due date", () => {
    const rows = billRows([bill({ due_date: "2026-12-20" }), bill({ bill_id: "bill-2", due_date: "2027-01-02" })], YEAR);
    expect(rows.map((row) => row.due)).toEqual(["Dec 20", "Jan 2, 2027"]);
  });
});

describe("splitBills", () => {
  function rowsOf(count: number): number[] {
    return Array.from({ length: count }, (_, index) => index);
  }

  it("shows the limit constant as six bills", () => {
    expect(BILLS_SHOWN).toBe(6);
  });

  it("has nothing older for zero rows", () => {
    expect(splitBills(rowsOf(0), BILLS_SHOWN)).toEqual({ shown: [], older: [] });
  });

  it("has nothing older for five rows", () => {
    expect(splitBills(rowsOf(5), BILLS_SHOWN)).toEqual({ shown: rowsOf(5), older: [] });
  });

  it("has nothing older at exactly the limit", () => {
    expect(splitBills(rowsOf(6), BILLS_SHOWN)).toEqual({ shown: rowsOf(6), older: [] });
  });

  it("moves the seventh row to older", () => {
    expect(splitBills(rowsOf(7), BILLS_SHOWN)).toEqual({ shown: rowsOf(6), older: [6] });
  });

  it("splits seventeen rows into six shown and eleven older, keeping the order", () => {
    const { shown, older } = splitBills(rowsOf(17), BILLS_SHOWN);
    expect(shown).toEqual(rowsOf(17).slice(0, 6));
    expect(older).toEqual(rowsOf(17).slice(6));
    expect(older).toHaveLength(11);
  });
});
