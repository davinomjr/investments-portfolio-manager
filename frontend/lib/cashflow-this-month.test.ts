import { describe, expect, it } from "vitest";
import { categoryRowsOf, cardsOf, monthsUsedNote, thisMonthHeading, usualHeader, usuallyLine } from "./cashflow-this-month";
import { NO_VALUE } from "./cashflow-format";
import { DELTA_FLAG, type Card, type Delta, type ThisMonth } from "./cashflow-types";
import { FAINT_TEXT_CLASS } from "./cashflow-style";

const GOOD_TONE = "text-emerald-300";
const BAD_TONE = "text-rose-300";
const MUTED_TONE = "text-white/45";
const INVESTED_INDEX = 3;
const SURPLUS_INDEX = 2;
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
    ["one full month", 1, "Avg By Day 20 is based on the last full month, each cut at the same day"],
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
      "Net Invested So Far",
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
      flows: null,
    });
  });

  it.each([
    { title: "Income", index: 0, want: true },
    { title: "Spending", index: 1, want: true },
    { title: "Net", index: 2, want: true },
    { title: "Net Invested So Far", index: 3, want: true },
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

function investedFixture(current: number, usual: number | null, d: Delta, flows?: { applied: number; redeemed: number }): ThisMonth {
  return thisMonthFixture({
    invested_net: card(current, usual, d),
    ...(flows === undefined ? {} : { invested_applied_cents: flows.applied, invested_redeemed_cents: flows.redeemed }),
  });
}

function investedCard(thisMonth: ThisMonth) {
  return cardsOf(thisMonth)[INVESTED_INDEX];
}

describe("invested card sign rule", () => {
  it.each([
    { name: "+/+", current: 120_000, usual: 100_000, flag: DELTA_FLAG.GOOD, pct: 20, delta: "+20%", tone: GOOD_TONE },
    { name: "+/+ bad flag", current: 120_000, usual: 100_000, flag: DELTA_FLAG.BAD, pct: 20, delta: "+20%", tone: BAD_TONE },
    { name: "-/+", current: -50_000, usual: 100_000, flag: DELTA_FLAG.BAD, pct: -150, delta: "", tone: FAINT_TEXT_CLASS },
    { name: "+/-", current: 50_000, usual: -100_000, flag: DELTA_FLAG.GOOD, pct: -150, delta: "", tone: FAINT_TEXT_CLASS },
    { name: "-/-", current: -50_000, usual: -100_000, flag: DELTA_FLAG.GOOD, pct: 50, delta: "", tone: FAINT_TEXT_CLASS },
    { name: "0/-", current: 0, usual: -100_000, flag: DELTA_FLAG.NONE, pct: 100, delta: "", tone: FAINT_TEXT_CLASS },
    { name: "-/0", current: -50_000, usual: 0, flag: DELTA_FLAG.NONE, pct: null, isNew: true, delta: "", tone: FAINT_TEXT_CLASS },
  ])("$name", ({ current, usual, flag, pct, isNew = false, delta: want, tone }) => {
    const invested = investedCard(investedFixture(current, usual, delta(flag, pct, isNew)));
    expect(invested.delta).toBe(want);
    expect(invested.tone).toBe(tone);
  });

  it("shows no percentage and no new for a negative current with no usual value", () => {
    const invested = investedCard(investedFixture(-50_000, null, delta(DELTA_FLAG.NONE, null, true)));
    expect(invested.delta).toBe("");
    expect(invested.tone).toBe(FAINT_TEXT_CLASS);
  });

  it("still shows new for a positive current with no usual value", () => {
    const invested = investedCard(investedFixture(50_000, null, delta(DELTA_FLAG.NONE, null, true)));
    expect(invested.delta).toBe("new");
    expect(invested.tone).toBe(FAINT_TEXT_CLASS);
  });

  it("keeps the delta text and flag colour when neither value is negative", () => {
    const invested = investedCard(investedFixture(90_000, 100_000, delta(DELTA_FLAG.BAD, -10)));
    expect(invested.delta).toBe("-10%");
    expect(invested.tone).toBe(BAD_TONE);
  });

  it("shows new with no colour at usual 0 for a positive current", () => {
    const invested = investedCard(investedFixture(50_000, 0, delta(DELTA_FLAG.NONE, null, true)));
    expect(invested.delta).toBe("new");
    expect(invested.tone).toBe(FAINT_TEXT_CLASS);
  });

  it("shows no colour within 3%", () => {
    const invested = investedCard(investedFixture(102_000, 100_000, delta(DELTA_FLAG.NONE, 2)));
    expect(invested.delta).toBe("+2%");
    expect(invested.tone).toBe(FAINT_TEXT_CLASS);
  });

  it("leaves the other cards unchanged, including a negative Net", () => {
    const cards = cardsOf(
      thisMonthFixture({
        surplus: card(-5_000, 4_000, delta(DELTA_FLAG.BAD, -225)),
        invested_net: card(-50_000, 100_000, delta(DELTA_FLAG.BAD, -150)),
      }),
    );
    expect(cards[SURPLUS_INDEX].delta).toBe("-225%");
    expect(cards[SURPLUS_INDEX].tone).toBe(BAD_TONE);
    expect(cards[0].flows).toBeNull();
    expect(cards[SURPLUS_INDEX].flows).toBeNull();
  });
});

describe("invested card put in and taken out", () => {
  it("shows both amounts from the applied and redeemed fields", () => {
    expect(investedCard(investedFixture(17_500, 100_000, delta(DELTA_FLAG.NONE, -82), { applied: 30_000, redeemed: 12_500 })).flows).toEqual({
      putIn: "R$ 300",
      takenOut: "R$ 125",
    });
  });

  it("shows both amounts even when both are 0", () => {
    expect(investedCard(investedFixture(0, 100_000, delta(DELTA_FLAG.BAD, -100), { applied: 0, redeemed: 0 })).flows).toEqual({
      putIn: "R$ 0",
      takenOut: "R$ 0",
    });
  });

  it("shows the amounts with a negative net", () => {
    expect(investedCard(investedFixture(-50_000, 100_000, delta(DELTA_FLAG.BAD, -150), { applied: 10_000, redeemed: 60_000 })).flows).toEqual({
      putIn: "R$ 100",
      takenOut: "R$ 600",
    });
  });

  it("leaves the line out when the fields are missing", () => {
    expect(investedCard(investedFixture(90_000, 100_000, delta(DELTA_FLAG.NONE, -10))).flows).toBeNull();
  });

  it("leaves the line out when only one field is present", () => {
    const partial = thisMonthFixture({ invested_applied_cents: 30_000 });
    expect(investedCard(partial).flows).toBeNull();
  });
});
