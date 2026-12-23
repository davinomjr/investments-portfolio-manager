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
  money: boolean;
  tone: string;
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

// Only a flagged amount is coloured. A new month has no comparison, so it stays muted.
function amountTone(delta: Delta): string {
  if (delta.is_new) return MUTED_TEXT_CLASS;
  return flaggedTone(delta) ?? "";
}

export function categoryRows(report: CategoriesReport): CategoryTableRow[] {
  return report.categories.map((row) => ({
    key: row.category,
    name: row.category,
    cells: row.months.map((cell) => ({ month: cell.month, text: formatBrl(cell.cents), money: true, tone: amountTone(cell.delta) })),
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
