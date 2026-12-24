import type { TransactionFilter } from "./cashflow-client";
import { DRILLDOWN_LABEL, drilldownRow, type DrilldownRow } from "./cashflow-drilldown";
import { formatBrl } from "./cashflow-format";
import { BUCKET, type CashflowTransaction, type MonthReview, type ThisMonth } from "./cashflow-types";

export const INCOME_LABEL = {
  TITLE: "Income",
  TITLE_SO_FAR: "Income So Far",
  TOTAL: "Total",
  SALARY: "Salary",
  RSU: "RSU",
  OTHER_INCOME: "Other Income",
  OTHER_CATEGORIES: "Other Categories",
  EMPTY: "Nothing from this source.",
} as const;

// The category names the server stores on a source's rows. The filter takes these, not the labels above.
export const INCOME_CATEGORY = {
  SALARY: "Salary",
  RSU: "RSU",
  OTHER_INCOME: "Other income",
} as const;

// The period a panel covers. throughDay is set only for the current month, where the figure stops at today.
export type IncomeScope = {
  month: string;
  throughDay?: number;
};

export function incomeScopeOfThisMonth(thisMonth: Pick<ThisMonth, "month" | "day">): IncomeScope {
  return { month: thisMonth.month, throughDay: thisMonth.day };
}

export function incomePanelTitle(scope: IncomeScope): string {
  return scope.throughDay === undefined ? INCOME_LABEL.TITLE : INCOME_LABEL.TITLE_SO_FAR;
}

// One income list. A category narrows it to one source; without it the list holds every income row of the period.
export function incomeListFilter(scope: IncomeScope, category?: string): TransactionFilter {
  const filter: TransactionFilter = { month: scope.month, bucket: BUCKET.INCOME };
  if (category !== undefined) filter.category = category;
  if (scope.throughDay !== undefined) filter.throughDay = scope.throughDay;
  return filter;
}

// Source totals and the figure, all in centavos. Null from an older API, which leaves the figure as plain text.
export type IncomeTotals = {
  figureCents: number;
  salaryCents: number;
  rsuCents: number;
  otherIncomeCents: number;
  // The figure minus the three sources, so the four groups always add up to the figure.
  otherCategoriesCents: number;
};

export function incomeTotalsOf(thisMonth: ThisMonth): IncomeTotals | null {
  return incomeTotalsFrom(thisMonth.income.current_cents, thisMonth.salary_cents, thisMonth.rsu_cents, thisMonth.other_income_cents);
}

// A full month's income lines from month_review. Null when any line is missing, so the Total stays plain text.
export function reviewIncomeTotals(income: MonthReview["income"]): IncomeTotals | null {
  return incomeTotalsFrom(income.total_cents, income.salary_cents, income.rsu_cents, income.other_income_cents);
}

function incomeTotalsFrom(figure: unknown, salary: unknown, rsu: unknown, other: unknown): IncomeTotals | null {
  if (typeof figure !== "number" || typeof salary !== "number" || typeof rsu !== "number" || typeof other !== "number") return null;
  return {
    figureCents: figure,
    salaryCents: salary,
    rsuCents: rsu,
    otherIncomeCents: other,
    otherCategoriesCents: figure - salary - rsu - other,
  };
}

export type IncomeSourceGroup = { label: string; category: string; cents: number };

// The three source groups in display order.
export function incomeSourceGroups(totals: IncomeTotals): IncomeSourceGroup[] {
  return [
    { label: INCOME_LABEL.SALARY, category: INCOME_CATEGORY.SALARY, cents: totals.salaryCents },
    { label: INCOME_LABEL.RSU, category: INCOME_CATEGORY.RSU, cents: totals.rsuCents },
    { label: INCOME_LABEL.OTHER_INCOME, category: INCOME_CATEGORY.OTHER_INCOME, cents: totals.otherIncomeCents },
  ];
}

const SOURCE_CATEGORIES: ReadonlySet<string> = new Set(Object.values(INCOME_CATEGORY));

// True for an income row that none of the three source groups holds.
export function isOtherCategory(item: CashflowTransaction): boolean {
  return !SOURCE_CATEGORIES.has(item.category);
}

// The fourth group shows when its total is not zero or it holds rows. An error stays visible so Retry is reachable.
export function otherCategoriesShown(cents: number, rows: { items: unknown[]; status: string }): boolean {
  return cents !== 0 || rows.items.length > 0 || rows.status === "error";
}

// Key of the fourth group. The three source groups use their stored category names as keys.
export const OTHER_GROUP_KEY = "other-categories";

export type IncomePanelGroup = { key: string; label: string; cents: number };

// Every visible group of the income panel, in display order. The panel renders from this list, so the
// tests on it cover what the owner sees, including the fourth group.
export function incomePanelGroups(totals: IncomeTotals, others: { items: unknown[]; status: string }): IncomePanelGroup[] {
  const groups: IncomePanelGroup[] = incomeSourceGroups(totals).map((group) => ({
    key: group.category,
    label: group.label,
    cents: group.cents,
  }));
  if (otherCategoriesShown(totals.otherCategoriesCents, others)) {
    groups.push({ key: OTHER_GROUP_KEY, label: INCOME_LABEL.OTHER_CATEGORIES, cents: totals.otherCategoriesCents });
  }
  return groups;
}

// Income is positive and keeps its sign: a row that reduces income is negative. It is never a refund.
export function incomeRow(item: CashflowTransaction): DrilldownRow {
  const row = drilldownRow(item);
  return {
    ...row,
    amountText: formatBrl(item.cents),
    tags: row.tags.filter((tag) => tag !== DRILLDOWN_LABEL.REFUND),
  };
}

// Reads every page in order and returns the rows of all of them. A page that is missing or empty stops the loop.
export async function collectAllPages(
  fetchPage: (page: number) => Promise<{ items: CashflowTransaction[]; total: number }>,
): Promise<CashflowTransaction[]> {
  const items: CashflowTransaction[] = [];
  for (let page = 1; ; page++) {
    const result = await fetchPage(page);
    items.push(...result.items);
    if (items.length >= result.total || result.items.length === 0) return items;
  }
}
