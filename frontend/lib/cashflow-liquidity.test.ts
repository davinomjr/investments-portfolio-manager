import { describe, expect, it } from "vitest";
import { asOfText, donut, donutSummary, historyBars, historyLines, liquidityState, message, rows, type TextPart } from "./cashflow-liquidity";
import { NO_VALUE } from "./cashflow-format";
import type { Liquidity } from "./cashflow-types";

const RESERVE_NOT_CONFIGURED = "Reserve not configured";

function liquidity(overrides: Partial<Liquidity> = {}): Liquidity {
  return {
    configured: true,
    as_of_date: "2026-12-22",
    balance_cents: 1_180_000,
    reserve_setting_cents: 1_000_000,
    emergency_reserve_cents: 1_000_000,
    available_cents: 180_000,
    missing_cents: 0,
    coverage_months: 4.26,
    history: [],
    ...overrides,
  };
}

const BELOW = liquidity({
  balance_cents: 820_000,
  emergency_reserve_cents: 820_000,
  available_cents: 0,
  missing_cents: 180_000,
  coverage_months: 3.1,
});

describe("liquidityState", () => {
  it.each([
    ["not configured even with values", liquidity({ configured: false }), "not_configured"],
    ["configured without reserve", liquidity({ reserve_setting_cents: null, emergency_reserve_cents: null }), "no_reserve"],
    ["configured with reserve", liquidity(), "ready"],
  ])("%s", (_name, input, expected) => {
    expect(liquidityState(input)).toBe(expected);
  });
});

const textOf = (parts: TextPart[]) => parts.map((part) => part.text).join("");

describe("rows", () => {
  it("shows held, available, missing and balance with the target", () => {
    expect(rows(liquidity())).toEqual([
      {
        key: "emergency",
        label: "Emergency Reserve",
        value: "R$ 10.000",
        valueMoney: true,
        note: "target R$ 10.000",
        noteMoney: true,
      },
      { key: "available", label: "Available", value: "R$ 1.800", valueMoney: true, note: null, noteMoney: false },
      { key: "missing", label: "Missing", value: "R$ 0", valueMoney: true, note: null, noteMoney: false },
      { key: "now", label: "Liquidity Now", value: "R$ 11.800", valueMoney: true, note: "As of Dec 22, 2026", noteMoney: false },
    ]);
  });

  it.each([
    { key: "emergency", want: true },
    { key: "available", want: true },
    { key: "missing", want: true },
    { key: "now", want: true },
  ])("marks the $key value as money", ({ key, want }) => {
    const row = rows(liquidity()).find((r) => r.key === key);
    expect(row?.valueMoney).toBe(want);
  });

  it("marks no value or note as money when the balance is null, so the dash stays visible", () => {
    const result = rows(liquidity({ balance_cents: null, emergency_reserve_cents: null, available_cents: null, missing_cents: null, as_of_date: null }));
    expect(result.map((row) => row.valueMoney)).toEqual([false, false, false, false]);
  });

  it("marks the target note as money only when a reserve is set", () => {
    const result = rows(liquidity({ reserve_setting_cents: null, emergency_reserve_cents: null, available_cents: null, missing_cents: null }));
    expect(result.map((row) => row.noteMoney)).toEqual([false, false, false, false]);
    expect(result.map((row) => row.valueMoney)).toEqual([false, false, false, true]);
  });

  it("uses the dash for null values", () => {
    const result = rows(liquidity({ balance_cents: null, emergency_reserve_cents: null, available_cents: null, missing_cents: null, as_of_date: null }));
    expect(result.map((row) => row.value)).toEqual([NO_VALUE, NO_VALUE, NO_VALUE, NO_VALUE]);
    expect(result[3].note).toBeNull();
  });

  it("marks the reserve rows when no reserve is set", () => {
    const result = rows(liquidity({ reserve_setting_cents: null, emergency_reserve_cents: null, available_cents: null, missing_cents: null }));
    expect(result[0]).toEqual({
      key: "emergency",
      label: "Emergency Reserve",
      value: NO_VALUE,
      valueMoney: false,
      note: RESERVE_NOT_CONFIGURED,
      noteMoney: false,
    });
    expect(result[1].value).toBe(NO_VALUE);
    expect(result[2].value).toBe(NO_VALUE);
    expect(result[3].value).toBe("R$ 11.800");
  });
});

describe("donut", () => {
  it("returns held, available and missing fractions in that order", () => {
    const result = donut(BELOW);
    expect(result.segments.map((segment) => segment.key)).toEqual(["held", "available", "missing"]);
    expect(result.segments[0].fraction).toBeCloseTo(0.82);
    expect(result.segments[1].fraction).toBe(0);
    expect(result.segments[2].fraction).toBeCloseTo(0.18);
    expect(result.centre).toBe("82%");
  });

  it("is complete at 100% when the reserve is held", () => {
    expect(donut(liquidity()).centre).toBe("100%");
  });

  it("caps the centre percentage at 100", () => {
    expect(donut(liquidity({ emergency_reserve_cents: 2_000_000 })).centre).toBe("100%");
  });

  it("returns no segments when every value is zero", () => {
    const result = donut(liquidity({ emergency_reserve_cents: 0, available_cents: 0, missing_cents: 0 }));
    expect(result.segments).toEqual([]);
    expect(result.centre).toBe("0%");
  });

  it("clamps negative values to zero", () => {
    const result = donut(liquidity({ emergency_reserve_cents: -5, available_cents: 100, missing_cents: 0 }));
    expect(result.segments.map((segment) => segment.fraction)).toEqual([0, 1, 0]);
  });

  it("shows the dash and no segments when the reserve is set but there is no snapshot", () => {
    const result = donut(liquidity({ emergency_reserve_cents: null, available_cents: null, missing_cents: null }));
    expect(result).toEqual({ segments: [], centre: NO_VALUE });
  });

  it("rounds the centre down while anything is missing", () => {
    expect(donut(liquidity({ emergency_reserve_cents: 996_000, available_cents: 0, missing_cents: 4_000 })).centre).toBe("99%");
    expect(donut(liquidity({ emergency_reserve_cents: 1_000_000, available_cents: 0, missing_cents: 0 })).centre).toBe("100%");
  });

  it("keeps the centre below 100 while anything is missing, even when held reaches the reserve", () => {
    expect(donut(liquidity({ emergency_reserve_cents: 2_000_000, available_cents: 0, missing_cents: 1 })).centre).toBe("99%");
  });

  it("shows the dash and no segments without a reserve", () => {
    expect(donut(liquidity({ reserve_setting_cents: null, emergency_reserve_cents: null }))).toEqual({ segments: [], centre: NO_VALUE });
  });

  it("shows the dash for a zero reserve instead of dividing by it", () => {
    expect(donut(liquidity({ reserve_setting_cents: 0 })).centre).toBe(NO_VALUE);
  });
});

describe("message", () => {
  it("is bad with the amount and coverage when below the reserve", () => {
    const result = message(BELOW);
    expect(result.tone).toBe("bad");
    expect(textOf(result.parts)).toBe("Below the reserve by R$ 1.800 · covers 3,1 months");
  });

  it("marks only the shortfall amount as money when below the reserve", () => {
    expect(message(BELOW).parts).toEqual([
      { text: "Below the reserve by ", money: false },
      { text: "R$ 1.800", money: true },
      { text: " · covers 3,1 months", money: false },
    ]);
  });

  it("is good when the reserve is complete, with no money part", () => {
    const result = message(liquidity());
    expect(result).toEqual({
      tone: "good",
      parts: [
        { text: "Reserve complete", money: false },
        { text: " · covers 4,3 months", money: false },
      ],
    });
  });

  it("treats a balance exactly equal to the reserve as complete", () => {
    const result = message(liquidity({ balance_cents: 1_000_000, available_cents: 0, missing_cents: 0 }));
    expect(result.tone).toBe("good");
    expect(result.parts.some((part) => part.money)).toBe(false);
  });

  it("omits the coverage part when coverage is null", () => {
    const below = message({ ...BELOW, coverage_months: null });
    expect(below.tone).toBe("bad");
    expect(textOf(below.parts)).toBe("Below the reserve by R$ 1.800");
    expect(textOf(message(liquidity({ coverage_months: null })).parts)).toBe("Reserve complete");
  });

  it("is muted without a reserve", () => {
    expect(message(liquidity({ reserve_setting_cents: null, missing_cents: null }))).toEqual({
      tone: "muted",
      parts: [{ text: RESERVE_NOT_CONFIGURED, money: false }],
    });
  });

  it("is muted when not configured", () => {
    expect(message(liquidity({ configured: false }))).toEqual({
      tone: "muted",
      parts: [{ text: "Liquidity not configured", money: false }],
    });
  });

  it("is muted when the balance is unknown", () => {
    expect(message(liquidity({ missing_cents: null, balance_cents: null }))).toEqual({
      tone: "muted",
      parts: [{ text: "Liquidity balance not available", money: false }],
    });
  });
});

describe("historyBars", () => {
  const history = [
    { month: "2026-10", balance_cents: 900_000 },
    { month: "2026-11", balance_cents: null },
    { month: "2026-12", balance_cents: 1_200_000 },
  ];

  it("scales against the larger of the top balance and the reserve", () => {
    const result = historyBars(history, 1_000_000);
    expect(result.bars.map((bar) => bar.label)).toEqual(["Oct", "Nov", "Dec"]);
    expect(result.bars.map((bar) => bar.initial)).toEqual(["O", "N", "D"]);
    expect(result.bars[0]).toMatchObject({ height: 0.75, below: true, hasData: true });
    expect(result.bars[1]).toMatchObject({ height: 0, below: false, hasData: false });
    expect(result.bars[2]).toMatchObject({ height: 1, below: false, hasData: true });
    expect(result.reserveLine).toBeCloseTo(1_000_000 / 1_200_000);
  });

  it("has no reserve line and no below flags without a reserve", () => {
    const result = historyBars(history, null);
    expect(result.reserveLine).toBeNull();
    expect(result.bars.map((bar) => bar.below)).toEqual([false, false, false]);
    expect(result.bars[2].height).toBe(1);
  });

  it("treats a balance equal to the reserve as not below", () => {
    const result = historyBars([{ month: "2026-10", balance_cents: 1_000_000 }], 1_000_000);
    expect(result.bars[0].below).toBe(false);
  });

  it("caps heights and keeps negative balances at zero", () => {
    const result = historyBars([{ month: "2026-10", balance_cents: -300_000 }], 1_000_000);
    expect(result.bars[0]).toMatchObject({ height: 0, below: true, hasData: true });
  });

  it("returns no bars for an empty history", () => {
    expect(historyBars([], null)).toEqual({ bars: [], reserveLine: null });
    expect(historyBars([], 1_000_000).reserveLine).toBe(1);
  });

  it("gives zero heights when every balance is null and there is no reserve", () => {
    const result = historyBars([{ month: "2026-10", balance_cents: null }], null);
    expect(result.bars[0]).toMatchObject({ height: 0, hasData: false });
  });
});

describe("historyLines", () => {
  it("describes each month for screen readers", () => {
    const history = [
      { month: "2026-10", balance_cents: 900_000 },
      { month: "2026-11", balance_cents: null },
      { month: "2026-12", balance_cents: 1_200_000 },
    ];
    const lines = historyLines(history, 1_000_000).map(textOf);
    expect(lines).toEqual(["Oct: R$ 9.000, below the reserve", "Nov: no data", "Dec: R$ 12.000"]);
  });

  it("marks only the balance as money, so the month names stay readable", () => {
    expect(historyLines([{ month: "2026-10", balance_cents: 900_000 }], 1_000_000)[0]).toEqual([
      { text: "Oct: ", money: false },
      { text: "R$ 9.000", money: true },
      { text: ", below the reserve", money: false },
    ]);
    expect(historyLines([{ month: "2026-11", balance_cents: null }], null)[0].some((part) => part.money)).toBe(false);
  });

  it("omits the reserve comparison when there is no reserve", () => {
    expect(historyLines([{ month: "2026-10", balance_cents: 900_000 }], null).map(textOf)).toEqual(["Oct: R$ 9.000"]);
  });
});

describe("donutSummary", () => {
  it("states the held share for screen readers", () => {
    expect(donutSummary(BELOW)).toBe("Emergency reserve 82% funded");
  });

  it("is null without a reserve", () => {
    expect(donutSummary(liquidity({ reserve_setting_cents: null, emergency_reserve_cents: null }))).toBeNull();
  });
});

describe("asOfText", () => {
  it.each([
    ["2026-12-22", "As of Dec 22, 2026"],
    ["2027-01-03", "As of Jan 3, 2027"],
    [null, null],
    ["not a date", null],
  ])("formats %s", (input, expected) => {
    expect(asOfText(input)).toBe(expected);
  });
});
