import { describe, expect, it } from "vitest";
import {
  deltaTone,
  flaggedTone,
  formatBrl,
  formatDecimal,
  formatDeltaText,
  formatMonDay,
  formatMonthLong,
  formatMonthName,
  formatMonthShort,
  parseCalendarDate,
  shortLabel,
  formatPercentValue,
  formatRatio,
  formatThousands,
  formatUsually,
  NO_VALUE,
} from "./cashflow-format";
import { DELTA_FLAG, type Delta } from "./cashflow-types";

const GOOD_TONE = "text-emerald-300";
const BAD_TONE = "text-rose-300";
const MUTED_TONE = "text-white/45";

function delta(flag: Delta["flag"], pct: number | null, isNew = false): Delta {
  return { flag, is_new: isNew, pct };
}

describe("formatBrl", () => {
  it.each([
    ["null", null, NO_VALUE],
    ["zero", 0, "R$ 0"],
    ["whole reais", 100, "R$ 1"],
    ["thousands separator", 123400, "R$ 1.234"],
    ["millions separator", 123456789, "R$ 1.234.568"],
    ["negative", -123400, "-R$ 1.234"],
    ["negative under one real rounds to zero without sign", -49, "R$ 0"],
    ["positive half rounds away from zero", 150, "R$ 2"],
    ["positive just under half rounds down", 149, "R$ 1"],
    ["negative half rounds away from zero", -150, "-R$ 2"],
    ["negative just under half rounds toward zero", -149, "-R$ 1"],
    ["fifty centavos rounds up to one real", 50, "R$ 1"],
    ["forty-nine centavos rounds down to zero", 49, "R$ 0"],
  ])("%s", (_name, input, expected) => {
    expect(formatBrl(input)).toBe(expected);
  });

  it.each([NaN, Infinity, -Infinity, 1e21, -1e21])("non-finite or huge amount %s shows no value", (input) => {
    expect(formatBrl(input)).toBe(NO_VALUE);
    expect(formatThousands(input)).toBe(NO_VALUE);
    expect(formatUsually(input)).toBe(NO_VALUE);
  });

  it("rounds every half the same way for both signs", () => {
    for (let reais = 0; reais < 2000; reais++) {
      const half = reais * 100 + 50;
      expect(formatBrl(-half)).toBe(`-${formatBrl(half)}`);
    }
  });
});

describe("formatThousands", () => {
  it.each([
    ["null", null, NO_VALUE],
    ["zero", 0, "0,0k"],
    ["one decimal", 1230000, "12,3k"],
    ["rounds down below half a tenth", 1234999, "12,3k"],
    ["half a tenth rounds up", 1235000, "12,4k"],
    ["negative half a tenth rounds away from zero", -1235000, "-12,4k"],
    ["small value rounds to zero tenths", 500, "0,0k"],
    ["thousands separator in the integer part", 123456789000, "1.234.567,9k"],
  ])("%s", (_name, input, expected) => {
    expect(formatThousands(input)).toBe(expected);
  });
});

describe("formatDecimal", () => {
  it.each([
    { input: 4.26, expected: "4,3" },
    { input: 4.0, expected: "4,0" },
    { input: -0.04, expected: "0,0" },
    { input: -2.5, expected: "-2,5" },
    { input: null, expected: "—" },
    { input: Number.NaN, expected: "—" },
  ])("formats $input as $expected", ({ input, expected }) => {
    expect(formatDecimal(input)).toBe(expected);
  });
});

describe("formatRatio and formatPercentValue", () => {
  it.each([
    ["null ratio", null, NO_VALUE],
    ["zero ratio", 0, "0,0%"],
    ["ratio to one decimal", 0.295, "29,5%"],
    ["full ratio", 1, "100,0%"],
    ["negative ratio", -0.125, "-12,5%"],
    ["ratio half a tenth rounds up", 0.0005, "0,1%"],
    ["negative ratio half a tenth rounds away", -0.0005, "-0,1%"],
    ["ratio whose float product lands just under half", 0.0285, "2,9%"],
    ["negative twin of the float case", -0.0285, "-2,9%"],
  ])("ratio: %s", (_name, input, expected) => {
    expect(formatRatio(input)).toBe(expected);
  });

  it.each([NaN, Infinity, -Infinity, 1e21, -1e21])("non-finite or huge ratio %s shows no value", (input) => {
    expect(formatRatio(input)).toBe(NO_VALUE);
    expect(formatPercentValue(input)).toBe(NO_VALUE);
  });

  it.each([
    ["null value", null, NO_VALUE],
    ["already a percentage", 42, "42,0%"],
    ["percentage with a decimal", 42.25, "42,3%"],
    ["negative percentage half a tenth rounds away", -42.25, "-42,3%"],
  ])("percentage value: %s", (_name, input, expected) => {
    expect(formatPercentValue(input)).toBe(expected);
  });
});

describe("formatDeltaText", () => {
  it.each([
    ["null delta", null, NO_VALUE],
    ["positive percent", delta(DELTA_FLAG.BAD, 12.4), "+12%"],
    ["positive half rounds up", delta(DELTA_FLAG.BAD, 12.5), "+13%"],
    ["negative percent", delta(DELTA_FLAG.GOOD, -2.6), "-3%"],
    ["negative half rounds away from zero", delta(DELTA_FLAG.GOOD, -2.5), "-3%"],
    ["rounds to zero without sign", delta(DELTA_FLAG.NONE, -0.4), "0%"],
    ["zero", delta(DELTA_FLAG.NONE, 0), "0%"],
    ["null percent is new", delta(DELTA_FLAG.NONE, null), "new"],
    ["is_new is new even with a percent", delta(DELTA_FLAG.BAD, 80, true), "new"],
  ])("%s", (_name, input, expected) => {
    expect(formatDeltaText(input)).toBe(expected);
  });
});

describe("deltaTone", () => {
  it.each([
    ["good flag", delta(DELTA_FLAG.GOOD, 5), GOOD_TONE],
    ["bad flag", delta(DELTA_FLAG.BAD, 5), BAD_TONE],
    ["none flag", delta(DELTA_FLAG.NONE, 5), MUTED_TONE],
    ["null delta", null, MUTED_TONE],
  ])("%s", (_name, input, expected) => {
    expect(deltaTone(input)).toBe(expected);
  });

  it("falls back to the muted tone for an unknown flag", () => {
    const unknown = { flag: "surprise" as Delta["flag"], is_new: false, pct: 5 };
    expect(deltaTone(unknown)).toBe(MUTED_TONE);
  });

  it.each([DELTA_FLAG.GOOD, DELTA_FLAG.BAD, DELTA_FLAG.NONE])("new month with flag %s is muted", (flag) => {
    expect(deltaTone(delta(flag, 7, true))).toBe(MUTED_TONE);
  });

  it("depends only on the flag, never on the sign of the percent", () => {
    for (const flag of Object.values(DELTA_FLAG)) {
      const tone = deltaTone(delta(flag, 7));
      expect(deltaTone(delta(flag, -7))).toBe(tone);
      expect(deltaTone(delta(flag, 0))).toBe(tone);
    }
  });
});

describe("flaggedTone", () => {
  it.each([
    ["good flag", DELTA_FLAG.GOOD, GOOD_TONE],
    ["bad flag", DELTA_FLAG.BAD, BAD_TONE],
    ["none flag", DELTA_FLAG.NONE, null],
  ])("%s", (_name, flag, expected) => {
    expect(flaggedTone(delta(flag, 5))).toBe(expected);
  });

  it("returns null for an unknown flag", () => {
    expect(flaggedTone({ flag: "surprise" as Delta["flag"], is_new: false, pct: 5 })).toBeNull();
  });
});

describe("parseCalendarDate", () => {
  it.each([
    ["2026-12-22", { year: 2026, monthIndex: 11, day: 22 }],
    ["2027-01-05", { year: 2027, monthIndex: 0, day: 5 }],
    ["2026-13-01", null],
    ["2026-00-01", null],
    ["2026-1-01", null],
    ["22/12/2026", null],
    ["", null],
    [null, null],
  ])("%s", (input, expected) => {
    expect(parseCalendarDate(input)).toEqual(expected);
  });
});

describe("formatMonDay", () => {
  const date = { year: 2026, monthIndex: 11, day: 22 };

  it.each([
    ["plain", {}, "Dec 22"],
    ["always year", { alwaysYear: true }, "Dec 22, 2026"],
    ["year equal to relativeTo", { relativeTo: 2026 }, "Dec 22"],
    ["year differs from relativeTo", { relativeTo: 2025 }, "Dec 22, 2026"],
    ["always year wins over equal relativeTo", { alwaysYear: true, relativeTo: 2026 }, "Dec 22, 2026"],
  ])("%s", (_name, options, expected) => {
    expect(formatMonDay(date, options)).toBe(expected);
  });

  it("abbreviates every month to its first three letters", () => {
    const names = Array.from({ length: 12 }, (_, monthIndex) => formatMonDay({ year: 2026, monthIndex, day: 1 }).slice(0, 3));
    expect(names).toEqual(["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]);
  });
});

describe("formatMonthName", () => {
  it.each([
    ["2026-11", "November"],
    ["2026-01", "January"],
  ])("%s", (input, name) => {
    expect(formatMonthName(input)).toBe(name);
  });

  it.each(["2026-13", "", null])("invalid input %j shows no value", (input) => {
    expect(formatMonthName(input)).toBe(NO_VALUE);
  });
});

describe("shortLabel", () => {
  it.each([
    ["2025-12", "Dec 25"],
    ["2026-01", "Jan 26"],
  ])("labels %s as %s", (input, want) => {
    expect(shortLabel(input)).toBe(want);
  });
});

describe("formatMonthLong and formatMonthShort", () => {
  it.each([
    ["2026-11", "November 2026", "Nov"],
    ["2026-01", "January 2026", "Jan"],
    ["2026-12", "December 2026", "Dec"],
  ])("%s", (input, long, short) => {
    expect(formatMonthLong(input)).toBe(long);
    expect(formatMonthShort(input)).toBe(short);
  });

  it.each(["2026-13", "2026-00", "26-11", "", null])("invalid input %j shows no value", (input) => {
    expect(formatMonthLong(input)).toBe(NO_VALUE);
    expect(formatMonthShort(input)).toBe(NO_VALUE);
  });
});

describe("formatUsually", () => {
  it.each([
    ["null", null, NO_VALUE],
    ["money", 120000, "usually R$ 1.200"],
    ["zero", 0, "usually R$ 0"],
  ])("%s", (_name, input, expected) => {
    expect(formatUsually(input)).toBe(expected);
  });
});
