import { deltaTone, formatBrl, formatDeltaText, formatMonthName } from "./cashflow-format";
import { FAINT_TEXT_CLASS } from "./cashflow-style";
import type { Card, ThisMonth } from "./cashflow-types";

const NO_EARLIER_COMPARISON = "no earlier months to compare";
const NO_EARLIER_FULL_MONTHS = "No earlier full months to compare yet";
const USUAL_HEADER_PREFIX = "Avg By Day";
const USUAL_CARD_PREFIX = "Avg";
const USUAL_NOTE_AVERAGE = "is the average of the last";
const USUAL_NOTE_ONE_MONTH = "is based on the last full month";
const USUAL_NOTE_CUT = "each cut at the same day";

export const CARD_TITLE = {
  INCOME: "Income",
  SPENDING: "Spending",
  SURPLUS: "Net",
  INVESTED: "Net Invested So Far",
} as const;

// putIn and takenOut are R$ amounts, hidden with the values.
export type ThisMonthFlows = { putIn: string; takenOut: string };

// valueMoney and usuallyMoney say whether the text is a R$ amount (and so hidden with the values).
export type ThisMonthCard = {
  title: string;
  value: string;
  valueMoney: boolean;
  usually: string;
  usuallyMoney: boolean;
  delta: string;
  tone: string;
  flows: ThisMonthFlows | null;
};
export type ThisMonthCategoryRow = {
  category: string;
  current: string;
  currentMoney: boolean;
  usual: string;
  usualMoney: boolean;
  delta: string;
  tone: string;
};

export function thisMonthHeading(month: string, day: number): string {
  return `${formatMonthName(month)}, through day ${day}`;
}

export function usualHeader(day: number): string {
  return `${USUAL_HEADER_PREFIX} ${day}`;
}

export function usuallyLine(card: Card, day: number): string {
  if (card.usual_cents === null) return NO_EARLIER_COMPARISON;
  return `${USUAL_CARD_PREFIX} ${formatBrl(card.usual_cents)} by day ${day}`;
}

export function monthsUsedNote(monthsUsed: number, day: number): string {
  if (monthsUsed === 0) return NO_EARLIER_FULL_MONTHS;
  if (monthsUsed === 1) return `${usualHeader(day)} ${USUAL_NOTE_ONE_MONTH}, ${USUAL_NOTE_CUT}`;
  return `${usualHeader(day)} ${USUAL_NOTE_AVERAGE} ${monthsUsed} full months, ${USUAL_NOTE_CUT}`;
}

function cardOf(title: string, card: Card, day: number): ThisMonthCard {
  return {
    title,
    value: formatBrl(card.current_cents),
    valueMoney: true,
    usually: usuallyLine(card, day),
    usuallyMoney: card.usual_cents !== null,
    delta: formatDeltaText(card.delta),
    tone: deltaTone(card.delta),
    flows: null,
  };
}

// A negative value makes "+n%" read as more invested, so the invested card drops its percentage and colour.
function hasNegativeValue(card: Card): boolean {
  return card.current_cents < 0 || (card.usual_cents !== null && card.usual_cents < 0);
}

// Both fields come from the API together; an older API omits them and the line is left out.
function flowsOf(thisMonth: ThisMonth): ThisMonthFlows | null {
  const { invested_applied_cents: applied, invested_redeemed_cents: redeemed } = thisMonth;
  if (typeof applied !== "number" || typeof redeemed !== "number") return null;
  return { putIn: formatBrl(applied), takenOut: formatBrl(redeemed) };
}

function investedCardOf(thisMonth: ThisMonth): ThisMonthCard {
  const card = cardOf(CARD_TITLE.INVESTED, thisMonth.invested_net, thisMonth.day);
  const flows = flowsOf(thisMonth);
  if (!hasNegativeValue(thisMonth.invested_net)) return { ...card, flows };
  return { ...card, delta: "", tone: FAINT_TEXT_CLASS, flows };
}

export function cardsOf(thisMonth: ThisMonth): ThisMonthCard[] {
  const { day } = thisMonth;
  return [
    cardOf(CARD_TITLE.INCOME, thisMonth.income, day),
    cardOf(CARD_TITLE.SPENDING, thisMonth.spending, day),
    cardOf(CARD_TITLE.SURPLUS, thisMonth.surplus, day),
    investedCardOf(thisMonth),
  ];
}

export function categoryRowsOf(thisMonth: ThisMonth): ThisMonthCategoryRow[] {
  return thisMonth.categories.map((row) => ({
    category: row.category,
    current: formatBrl(row.current_cents),
    currentMoney: true,
    usual: formatBrl(row.usual_cents),
    usualMoney: row.usual_cents !== null,
    delta: formatDeltaText(row.delta),
    tone: deltaTone(row.delta),
  }));
}
