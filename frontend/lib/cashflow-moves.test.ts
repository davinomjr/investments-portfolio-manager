import { describe, expect, it } from "vitest";
import { moveColumns, moveNotes, moveRows } from "./cashflow-moves";
import { MOVE_LINE, type MoveLine, type Moves } from "./cashflow-types";

const MONTHS = ["2026-01", "2026-02"];
const API_ORDER: MoveLine[] = [
  MOVE_LINE.CARD_PAYMENTS,
  MOVE_LINE.OWN_TRANSFERS,
  MOVE_LINE.INTO_LIQUIDITY,
  MOVE_LINE.OUT_OF_LIQUIDITY,
  MOVE_LINE.INTO_INVESTMENTS,
  MOVE_LINE.OUT_OF_INVESTMENTS,
  MOVE_LINE.INVESTMENT_TAXES,
  MOVE_LINE.AUTOMATIC_SWEEPS,
  MOVE_LINE.OTHER_MANUAL,
];

function moves(lines: { line: MoveLine; cents: number[] }[], months: string[] = MONTHS): Moves {
  return { months, lines };
}

function fullMoves(): Moves {
  return moves(API_ORDER.map((line) => ({ line, cents: [100_00, 200_00] })));
}

describe("moveColumns", () => {
  it("labels each month with the short name and two-digit year, oldest first", () => {
    expect(moveColumns(moves([{ line: MOVE_LINE.OTHER_MANUAL, cents: [1] }], ["2025-12", "2026-01"]))).toEqual([
      { month: "2025-12", label: "Dec 25" },
      { month: "2026-01", label: "Jan 26" },
    ]);
  });

  it("is null when there are no months or no lines", () => {
    expect(moveColumns(moves([], MONTHS))).toBeNull();
    expect(moveColumns(moves([{ line: MOVE_LINE.OTHER_MANUAL, cents: [1, 2] }], []))).toBeNull();
  });
});

describe("moveRows", () => {
  it("has a label for every MoveLine", () => {
    for (const line of Object.values(MOVE_LINE)) {
      const rows = moveRows(moves([{ line, cents: [0] }]));
      expect(rows?.[0].label, line).toEqual(expect.any(String));
      expect(rows?.[0].label.length, line).toBeGreaterThan(0);
    }
  });

  it("gives every line a distinct label", () => {
    const rows = moveRows(fullMoves()) ?? [];
    expect(new Set(rows.map((row) => row.label)).size).toBe(API_ORDER.length);
  });

  it("keeps the API order of the lines", () => {
    const rows = moveRows(fullMoves()) ?? [];
    expect(rows.map((row) => row.key)).toEqual(API_ORDER);
  });

  it("labels the rows as the section shows them", () => {
    const rows = moveRows(fullMoves()) ?? [];
    expect(rows.map((row) => row.label)).toEqual([
      "Card Bill Payments",
      "Own Transfers",
      "Into Liquidity (gross)",
      "Out Of Liquidity (gross)",
      "Into Investments (gross)",
      "Out Of Investments (gross)",
      "Investment Taxes",
      "Automatic Sweeps (gross)",
      "Other Moves (manual)",
    ]);
  });

  it("formats each month cell as whole reais and keeps zero as R$ 0", () => {
    const rows = moveRows(moves([{ line: MOVE_LINE.OTHER_MANUAL, cents: [123_400, 0] }])) ?? [];
    expect(rows[0].cells.map((cell) => cell.text)).toEqual(["R$ 1.234", "R$ 0"]);
  });

  it("formats negative values with the minus sign", () => {
    const rows = moveRows(moves([{ line: MOVE_LINE.OUT_OF_LIQUIDITY, cents: [-1_250_000, -50] }])) ?? [];
    expect(rows[0].cells.map((cell) => cell.text)).toEqual(["-R$ 12.500", "-R$ 1"]);
  });

  it("shows the dash for months missing from a short cents array", () => {
    const rows = moveRows(moves([{ line: MOVE_LINE.CARD_PAYMENTS, cents: [500_00] }])) ?? [];
    expect(rows[0].cells.map((cell) => cell.text)).toEqual(["R$ 500", "—"]);
    expect(rows[0].cells.map((cell) => cell.month)).toEqual(MONTHS);
  });

  it("notes only automatic sweeps, that they stay as cash", () => {
    const rows = moveRows(fullMoves()) ?? [];
    const withNote = rows.filter((row) => row.note !== null);
    expect(withNote.map((row) => row.key)).toEqual([MOVE_LINE.AUTOMATIC_SWEEPS]);
    expect(withNote[0].note).toBe("These stay as cash in the account.");
  });

  it("is null when there are no months or no lines", () => {
    expect(moveRows(moves([], MONTHS))).toBeNull();
    expect(moveRows(moves([{ line: MOVE_LINE.OTHER_MANUAL, cents: [1, 2] }], []))).toBeNull();
  });
});

describe("moveNotes", () => {
  it("states that none of the moves count in income, spending or the savings rate", () => {
    expect(moveNotes()).toBe("None of these count in income, spending or the savings rate.");
  });
});
