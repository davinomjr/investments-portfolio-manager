import { deltaTone, flaggedTone, formatBrl, formatDeltaText, shortLabel } from "./cashflow-format";
import { MUTED_TEXT_CLASS } from "./cashflow-style";
import type { CategoriesReport, Delta } from "./cashflow-types";

// The API sends months_used as the number of full months averaged, capped at 6.
const FULL_AVERAGE_MONTHS = 6;

export type CategoryColumn = {
  month: string;
  label: string;
};

export type CategoryCell = {
  month: string;
  text: string;
  tone: string;
};

export type CategoryTableRow = {
  key: string;
  name: string;
  cells: CategoryCell[];
  average: string;
  last: { text: string; tone: string };
};

export type IncreaseItem = {
  category: string;
  text: string;
};

export function categoryColumns(report: CategoriesReport): CategoryColumn[] {
  return report.months.map((month) => ({ month, label: shortLabel(month) }));
}

// Only a flagged amount is coloured. A new month has no comparison, so it stays muted.
function amountTone(delta: Delta): string {
  if (delta.is_new) return MUTED_TEXT_CLASS;
  return flaggedTone(delta) ?? "";
}

export function categoryRows(report: CategoriesReport): CategoryTableRow[] {
  return report.categories.map((row) => ({
    key: row.category,
    name: row.category,
    cells: row.months.map((cell) => ({ month: cell.month, text: formatBrl(cell.cents), tone: amountTone(cell.delta) })),
    average: formatBrl(row.average_cents),
    last: { text: formatDeltaText(row.last_month_delta), tone: deltaTone(row.last_month_delta) },
  }));
}

export function biggestIncreases(report: CategoriesReport): IncreaseItem[] {
  return report.biggest_increases.map((item) => ({
    category: item.category,
    text: `${formatBrl(item.increase_cents)} more than usual`,
  }));
}

export function monthsUsedNote(monthsUsed: number): string | null {
  if (monthsUsed >= FULL_AVERAGE_MONTHS) return null;
  return `Average uses the last ${monthsUsed} full ${monthsUsed === 1 ? "month" : "months"}`;
}
