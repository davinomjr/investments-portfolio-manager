import { formatBrl, NO_VALUE, shortLabel } from "./cashflow-format";
import { MOVE_LINE, type MoveLine, type Moves } from "./cashflow-types";

// Typed by MoveLine, so a missing line is a compile error.
const MOVE_LABEL: Record<MoveLine, string> = {
  [MOVE_LINE.CARD_PAYMENTS]: "Card Bill Payments",
  [MOVE_LINE.OWN_TRANSFERS]: "Own Transfers (connected accounts)",
  [MOVE_LINE.INTO_LIQUIDITY]: "Into Liquidity (gross)",
  [MOVE_LINE.OUT_OF_LIQUIDITY]: "Out Of Liquidity (gross)",
  [MOVE_LINE.INTO_INVESTMENTS]: "Into Investments (gross)",
  [MOVE_LINE.OUT_OF_INVESTMENTS]: "Out Of Investments (gross)",
  [MOVE_LINE.INVESTMENT_TAXES]: "Investment Taxes",
  [MOVE_LINE.AUTOMATIC_SWEEPS]: "Automatic Sweeps (gross)",
  [MOVE_LINE.OTHER_MANUAL]: "Other Moves (manual)",
};

const SWEEPS_NOTE = "These stay as cash in the account.";
export const MOVE_NOTE = "None of these count in income, spending or the savings rate.";

export type MoveColumn = {
  month: string;
  label: string;
};

export type MoveCell = {
  month: string;
  text: string;
  money: boolean;
};

export type MoveRow = {
  key: MoveLine;
  label: string;
  cells: MoveCell[];
  note: string | null;
};

export type MovesModel = {
  columns: MoveColumn[];
  rows: MoveRow[];
  note: string;
};

// Null when there are no months or no lines, so the component shows its empty text.
// A missing cell is shown as a dash rather than a made-up zero.
export function moveTable(moves: Moves): MovesModel | null {
  if (moves.months.length === 0 || moves.lines.length === 0) return null;
  return {
    columns: moves.months.map((month) => ({ month, label: shortLabel(month) })),
    rows: moves.lines.map(({ line, cents }) => ({
      key: line,
      label: MOVE_LABEL[line],
      cells: moves.months.map((month, index) => {
        const hasValue = index < cents.length;
        return { month, text: hasValue ? formatBrl(cents[index]) : NO_VALUE, money: hasValue };
      }),
      note: line === MOVE_LINE.AUTOMATIC_SWEEPS ? SWEEPS_NOTE : null,
    })),
    note: MOVE_NOTE,
  };
}
