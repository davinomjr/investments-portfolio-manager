import { deltaTone, formatBrl, formatDeltaText, formatMonthName, formatUsually } from "./cashflow-format";
import type { Card, Delta, ThisMonth } from "./cashflow-types";

const FULL_COMPARISON_MONTHS = 3;
const NO_EARLIER_COMPARISON = "no earlier months to compare";
const NO_EARLIER_FULL_MONTHS = "No earlier full months to compare yet";
const USUAL_NOTE_PREFIX = "Usual values use the last";

const CARD_TITLE = {
  INCOME: "Income",
  SPENDING: "Spending",
  SURPLUS: "Surplus",
  INVESTED: "Invested So Far",
} as const;

export type ThisMonthCard = { title: string; value: string; usually: string; delta: string; tone: string };
export type ThisMonthCategoryRow = { category: string; current: string; usual: string; delta: string; tone: string };

export function thisMonthHeading(month: string, day: number): string {
  return `${formatMonthName(month)}, through day ${day}`;
}

export function usuallyLine(card: Card, day: number): string {
  if (card.usual_cents === null) return NO_EARLIER_COMPARISON;
  return `${formatUsually(card.usual_cents)} by day ${day}`;
}

export function monthsUsedNote(monthsUsed: number): string | null {
  if (monthsUsed >= FULL_COMPARISON_MONTHS) return null;
  if (monthsUsed === 0) return NO_EARLIER_FULL_MONTHS;
  return `${USUAL_NOTE_PREFIX} ${monthsUsed} full ${monthsUsed === 1 ? "month" : "months"}`;
}

// A new month has no comparison to colour, so it takes the muted tone that
// deltaTone gives a missing delta.
function toneOf(delta: Delta): string {
  return delta.is_new ? deltaTone(null) : deltaTone(delta);
}

function cardOf(title: string, card: Card, day: number): ThisMonthCard {
  return {
    title,
    value: formatBrl(card.current_cents),
    usually: usuallyLine(card, day),
    delta: formatDeltaText(card.delta),
    tone: toneOf(card.delta),
  };
}

export function cardsOf(thisMonth: ThisMonth): ThisMonthCard[] {
  const { day } = thisMonth;
  return [
    cardOf(CARD_TITLE.INCOME, thisMonth.income, day),
    cardOf(CARD_TITLE.SPENDING, thisMonth.spending, day),
    cardOf(CARD_TITLE.SURPLUS, thisMonth.surplus, day),
    cardOf(CARD_TITLE.INVESTED, thisMonth.invested_net, day),
  ];
}

export function categoryRowsOf(thisMonth: ThisMonth): ThisMonthCategoryRow[] {
  return thisMonth.categories.map((row) => ({
    category: row.category,
    current: formatBrl(row.current_cents),
    usual: formatBrl(row.usual_cents),
    delta: formatDeltaText(row.delta),
    tone: toneOf(row.delta),
  }));
}
