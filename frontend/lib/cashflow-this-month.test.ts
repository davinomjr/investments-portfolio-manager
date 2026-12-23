import { describe, expect, it } from "vitest";
import { categoryRowsOf, cardsOf, monthsUsedNote, thisMonthHeading, usualHeader, usuallyLine } from "./cashflow-this-month";
import { NO_VALUE } from "./cashflow-format";
import { DELTA_FLAG, type Card, type Delta, type ThisMonth } from "./cashflow-types";

const GOOD_TONE = "text-emerald-300";
const BAD_TONE = "text-rose-300";
const MUTED_TONE = "text-white/45";
const NO_EARLIER = "no earlier months to compare";
const NO_EARLIER_FULL = "No earlier full months to compare yet";

function delta(flag: Delta["flag"], pct: number | null, isNew = false): Delta {
  return { flag, is_new: isNew, pct };
}

function card(currentCents: number, usualCents: number | null, d: Delta): Card {
  return { current_cents: currentCents, usual_cents: usualCents, delta: d };
}

function thisMonthFixture(overrides: Partial<ThisMonth> = {}): ThisMonth {
  return {
    day: 20,
    month: "2026-12",
    months_used: 3,
    income: card(500000, 420000, delta(DELTA_FLAG.GOOD, 19)),
    spending: card(300000, 280000, delta(DELTA_FLAG.BAD, 7)),
    surplus: card(200000, 140000, delta(DELTA_FLAG.GOOD, 43)),
    invested_net: card(90000, 100000, delta(DELTA_FLAG.NONE, -10)),
    categories: [],
    ...overrides,
  };
}

describe("thisMonthHeading", () => {
  it.each([
    ["December", "2026-12", 20, "December, through day 20"],
    ["January", "2026-01", 1, "January, through day 1"],
    ["September", "2026-09", 31, "September, through day 31"],
    ["unparsed month", "not-a-month", 5, `${NO_VALUE}, through day 5`],
  ])("%s", (_name, month, day, want) => {
    expect(thisMonthHeading(month, day)).toBe(want);
  });
});

describe("usualHeader", () => {
  it.each([
    [1, "Avg By Day 1"],
    [20, "Avg By Day 20"],
    [31, "Avg By Day 31"],
  ])("day %i", (day, want) => {
    expect(usualHeader(day)).toBe(want);
  });
});

describe("usuallyLine", () => {
  it("names the average usual value and the day it is compared to", () => {
    expect(usuallyLine(card(300000, 420000, delta(DELTA_FLAG.NONE, 0)), 20)).toBe("Avg R$ 4.200 by day 20");
  });

  it("says there is nothing to compare when usual is null", () => {
    expect(usuallyLine(card(300000, null, delta(DELTA_FLAG.NONE, null, true)), 20)).toBe(NO_EARLIER);
  });
});

describe("monthsUsedNote", () => {
  it.each([
    ["no full months", 0, NO_EARLIER_FULL],
    ["one full month", 1, "Avg By Day 20 is the average of the last 1 full month, each cut at the same day"],
    ["two full months", 2, "Avg By Day 20 is the average of the last 2 full months, each cut at the same day"],
    ["three full months", 3, "Avg By Day 20 is the average of the last 3 full months, each cut at the same day"],
  ])("%s", (_name, monthsUsed, want) => {
    expect(monthsUsedNote(monthsUsed, 20)).toBe(want);
  });
});

describe("cardsOf", () => {
  it("returns Income, Spending, Net and Invested So Far in order", () => {
    expect(cardsOf(thisMonthFixture()).map((c) => c.title)).toEqual([
      "Income",
      "Spending",
      "Net",
      "Invested So Far",
    ]);
  });

  it("formats value, usually line, delta text and tone", () => {
    const [income] = cardsOf(thisMonthFixture());
    expect(income).toEqual({
      title: "Income",
      value: "R$ 5.000",
      valueMoney: true,
      usually: "Avg R$ 4.200 by day 20",
      usuallyMoney: true,
      delta: "+19%",
      tone: GOOD_TONE,
    });
  });

  it.each([
    { title: "Income", index: 0, want: true },
    { title: "Spending", index: 1, want: true },
    { title: "Net", index: 2, want: true },
    { title: "Invested So Far", index: 3, want: true },
  ])("marks the $title value as money", ({ index, want }) => {
    expect(cardsOf(thisMonthFixture())[index].valueMoney).toBe(want);
  });

  it("marks the usually line as money only when there is a usual value", () => {
    const [income] = cardsOf(thisMonthFixture({ income: card(500000, null, delta(DELTA_FLAG.GOOD, null, true)) }));
    expect(income.usuallyMoney).toBe(false);
  });

  it("uses the flag for colour, so a bad flag is red even when the change is positive", () => {
    const [, spending] = cardsOf(thisMonthFixture());
    expect(spending.delta).toBe("+7%");
    expect(spending.tone).toBe(BAD_TONE);
  });

  it("keeps a good flag green when the surplus change is negative", () => {
    const surplus = cardsOf(thisMonthFixture({ surplus: card(200000, 140000, delta(DELTA_FLAG.GOOD, -5)) }))[2];
    expect(surplus.delta).toBe("-5%");
    expect(surplus.tone).toBe(GOOD_TONE);
  });

  it("uses no colour for a flag of none, whatever the sign", () => {
    const invested = cardsOf(thisMonthFixture())[3];
    expect(invested.delta).toBe("-10%");
    expect(invested.tone).toBe(MUTED_TONE);
  });

  it("shows new with no colour for a first month", () => {
    const income = cardsOf(
      thisMonthFixture({ income: card(500000, null, delta(DELTA_FLAG.GOOD, null, true)) }),
    )[0];
    expect(income.delta).toBe("new");
    expect(income.tone).toBe(MUTED_TONE);
    expect(income.usually).toBe(NO_EARLIER);
  });
});

describe("categoryRowsOf", () => {
  it("returns no rows when the month has no spending", () => {
    expect(categoryRowsOf(thisMonthFixture({ categories: [] }))).toEqual([]);
  });

  it("formats each category row", () => {
    const rows = categoryRowsOf(
      thisMonthFixture({
        categories: [
          { category: "Groceries", current_cents: 123400, usual_cents: 100000, delta: delta(DELTA_FLAG.BAD, 23) },
        ],
      }),
    );
    expect(rows).toEqual([
      {
        category: "Groceries",
        current: "R$ 1.234",
        currentMoney: true,
        usual: "R$ 1.000",
        usualMoney: true,
        delta: "+23%",
        tone: BAD_TONE,
      },
    ]);
  });

  it("shows the dash and no colour for a new category, even when its flag is bad", () => {
    const rows = categoryRowsOf(
      thisMonthFixture({
        categories: [{ category: "Travel", current_cents: 5000, usual_cents: null, delta: delta(DELTA_FLAG.BAD, null, true) }],
      }),
    );
    expect(rows[0]).toEqual({
      category: "Travel",
      current: "R$ 50",
      currentMoney: true,
      usual: NO_VALUE,
      usualMoney: false,
      delta: "new",
      tone: MUTED_TONE,
    });
  });
});
