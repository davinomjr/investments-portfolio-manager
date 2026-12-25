import { deltaTone, formatBrl, formatDeltaText, shortLabel } from "./cashflow-format";
import { BAD_TEXT_CLASS, GOOD_TEXT_CLASS } from "./cashflow-style";
import { DELTA_FLAG, type CategoriesReport, type Delta } from "./cashflow-types";

// The API sends months_used as the number of full months averaged, capped at 6.
const FULL_AVERAGE_MONTHS = 6;

export type CategoryColumn = {
  month: string;
  label: string;
};

// The arrow marks a flagged amount; the amount's own text colour stays the default.
export type CategoryArrow = {
  glyph: string;
  label: string;
  tone: string;
};

export type CategoryCell = {
  month: string;
  text: string;
  money: boolean;
  arrow: CategoryArrow | null;
};

export type CategoryTableRow = {
  key: string;
  name: string;
  cells: CategoryCell[];
  average: { text: string; money: boolean };
  last: { text: string; tone: string };
};

// The amount is hidden with the values; the suffix is plain text.
export type IncreaseItem = {
  category: string;
  amount: string;
  amountMoney: boolean;
  suffix: string;
};

const MORE_THAN_USUAL_SUFFIX = " more than usual";

export function categoryColumns(report: CategoriesReport): CategoryColumn[] {
  return report.months.map((month) => ({ month, label: shortLabel(month) }));
}

// The arrow follows the flag alone, never the sign of the amount. A new month has no comparison, so it gets none.
export function cellArrow(delta: Delta): CategoryArrow | null {
  if (delta.is_new) return null;
  switch (delta.flag) {
    case DELTA_FLAG.BAD:
      return { glyph: "▲", label: "above average", tone: BAD_TEXT_CLASS };
    case DELTA_FLAG.GOOD:
      return { glyph: "▼", label: "below average", tone: GOOD_TEXT_CLASS };
    default:
      return null;
  }
}

export function categoryRows(report: CategoriesReport): CategoryTableRow[] {
  return report.categories.map((row) => ({
    key: row.category,
    name: row.category,
    cells: row.months.map((cell) => ({ month: cell.month, text: formatBrl(cell.cents), money: true, arrow: cellArrow(cell.delta) })),
    average: { text: formatBrl(row.average_cents), money: true },
    last: { text: formatDeltaText(row.last_month_delta), tone: deltaTone(row.last_month_delta) },
  }));
}

export function biggestIncreases(report: CategoriesReport): IncreaseItem[] {
  return report.biggest_increases.map((item) => ({
    category: item.category,
    amount: formatBrl(item.increase_cents),
    amountMoney: true,
    suffix: MORE_THAN_USUAL_SUFFIX,
  }));
}

export function monthsUsedNote(monthsUsed: number): string | null {
  if (monthsUsed >= FULL_AVERAGE_MONTHS) return null;
  return `Average uses the last ${monthsUsed} full ${monthsUsed === 1 ? "month" : "months"}`;
}
