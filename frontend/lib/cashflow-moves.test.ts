import { describe, expect, it } from "vitest";
import { MOVE_NOTE, moveTable } from "./cashflow-moves";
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

describe("moveTable", () => {
  it("labels each month with the short name and two-digit year, oldest first", () => {
    const table = moveTable(moves([{ line: MOVE_LINE.OTHER_MANUAL, cents: [1] }], ["2025-12", "2026-01"]));
    expect(table?.columns).toEqual([
      { month: "2025-12", label: "Dec 25" },
      { month: "2026-01", label: "Jan 26" },
    ]);
  });

  it("shows the exact row labels in the API order", () => {
    const table = moveTable(fullMoves());
    expect(table?.rows.map((row) => [row.key, row.label])).toEqual([
      [MOVE_LINE.CARD_PAYMENTS, "Card Bill Payments"],
      [MOVE_LINE.OWN_TRANSFERS, "Own Transfers (connected accounts)"],
      [MOVE_LINE.INTO_LIQUIDITY, "Into Liquidity (gross)"],
      [MOVE_LINE.OUT_OF_LIQUIDITY, "Out Of Liquidity (gross)"],
      [MOVE_LINE.INTO_INVESTMENTS, "Into Investments (gross)"],
      [MOVE_LINE.OUT_OF_INVESTMENTS, "Out Of Investments (gross)"],
      [MOVE_LINE.INVESTMENT_TAXES, "Investment Taxes"],
      [MOVE_LINE.AUTOMATIC_SWEEPS, "Automatic Sweeps (gross)"],
      [MOVE_LINE.OTHER_MANUAL, "Other Moves (manual)"],
    ]);
  });

  it("formats each month cell as whole reais and keeps zero as R$ 0", () => {
    const table = moveTable(moves([{ line: MOVE_LINE.OTHER_MANUAL, cents: [123_400, 0] }]));
    expect(table?.rows[0].cells.map((cell) => cell.text)).toEqual(["R$ 1.234", "R$ 0"]);
  });

  it("formats negative values with the minus sign", () => {
    const table = moveTable(moves([{ line: MOVE_LINE.OUT_OF_LIQUIDITY, cents: [-1_250_000, -50] }]));
    expect(table?.rows[0].cells.map((cell) => cell.text)).toEqual(["-R$ 12.500", "-R$ 1"]);
  });

  it("shows the dash for months missing from a short cents array", () => {
    const table = moveTable(moves([{ line: MOVE_LINE.CARD_PAYMENTS, cents: [500_00] }]));
    expect(table?.rows[0].cells.map((cell) => cell.text)).toEqual(["R$ 500", "—"]);
    expect(table?.rows[0].cells.map((cell) => cell.month)).toEqual(MONTHS);
  });

  it("marks every amount as money, zero and negative included, and the missing-month dash as not money", () => {
    const table = moveTable(moves([{ line: MOVE_LINE.OUT_OF_LIQUIDITY, cents: [-1_250_000, 0] }, { line: MOVE_LINE.CARD_PAYMENTS, cents: [500_00] }]));
    expect(table?.rows.map((row) => row.cells.map((cell) => cell.money))).toEqual([
      [true, true],
      [true, false],
    ]);
  });

  it("notes only automatic sweeps, that they stay as cash", () => {
    const withNote = (moveTable(fullMoves())?.rows ?? []).filter((row) => row.note !== null);
    expect(withNote.map((row) => row.key)).toEqual([MOVE_LINE.AUTOMATIC_SWEEPS]);
    expect(withNote[0].note).toBe("These stay as cash in the account.");
  });

  it("carries the section note that moves do not count", () => {
    expect(moveTable(fullMoves())?.note).toBe(MOVE_NOTE);
    expect(MOVE_NOTE).toBe("None of these count in income, spending or the savings rate.");
  });

  it("is null when there are no months or no lines", () => {
    expect(moveTable(moves([], MONTHS))).toBeNull();
    expect(moveTable(moves([{ line: MOVE_LINE.OTHER_MANUAL, cents: [1, 2] }], []))).toBeNull();
  });
});
