import { deltaTone, formatBrl, formatDeltaText, NO_VALUE } from "./cashflow-format";
import { shortLabel } from "./cashflow-twelve-months";
import type { CategoriesReport } from "./cashflow-types";

// The API sends months_used as the number of full months averaged, capped at 6.
const FULL_AVERAGE_MONTHS = 6;
const TOP_INCREASES = 3;
const NO_FULL_MONTHS_TEXT = "No full months yet";

export type CategoryColumn = {
  month: string;
  label: string;
};

export type CategoryCell = {
  text: string;
  tone: string;
};

export type CategoryTableRow = {
  key: string;
  name: string;
  cells: CategoryCell[];
  average: string;
  last: CategoryCell;
};

export type IncreaseItem = {
  category: string;
  text: string;
};

export function categoryColumns(report: CategoriesReport): CategoryColumn[] {
  return report.months.map((month) => ({ month, label: shortLabel(month) }));
}

// A month the category has no cell for shows the dash and no colour: deltaTone(null) is muted.
export function categoryRows(report: CategoriesReport): CategoryTableRow[] {
  return report.categories.map((row) => ({
    key: row.category,
    name: row.category,
    cells: report.months.map((month) => {
      const found = row.months.find((candidate) => candidate.month === month);
      if (found === undefined) return { text: NO_VALUE, tone: deltaTone(null) };
      return { text: formatBrl(found.cents), tone: deltaTone(found.delta) };
    }),
    average: formatBrl(row.average_cents),
    last: { text: formatDeltaText(row.last_month_delta), tone: deltaTone(row.last_month_delta) },
  }));
}

export function biggestIncreases(report: CategoriesReport): IncreaseItem[] {
  return report.biggest_increases
    .filter((item) => item.increase_cents > 0)
    .slice(0, TOP_INCREASES)
    .map((item) => ({ category: item.category, text: `${formatBrl(item.increase_cents)} more than usual` }));
}

export function monthsUsedNote(monthsUsed: number): string | null {
  if (monthsUsed >= FULL_AVERAGE_MONTHS) return null;
  if (monthsUsed === 0) return NO_FULL_MONTHS_TEXT;
  return `Average uses the last ${monthsUsed} full ${monthsUsed === 1 ? "month" : "months"}`;
}
