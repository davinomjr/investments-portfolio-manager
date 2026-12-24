import { describe, expect, it } from "vitest";
import { CONVERSION_LABEL, conversionView, noReaisText } from "./cashflow-conversion";
import { formatUsd, NO_VALUE } from "./cashflow-format";
import { BUCKET, REVIEW_REASON, type CashflowTransaction } from "./cashflow-types";

function row(overrides: Partial<CashflowTransaction> = {}): CashflowTransaction {
  return {
    id: "fake-tx-conv",
    account_id: "fake-acc-fx",
    account: "Foreign Account",
    account_type: "BANK",
    date: "2026-12-03",
    description: "fake conversion",
    cents: 54321,
    bucket: BUCKET.NOT_COUNTED_YET,
    natural_kind: "",
    sub: "",
    category: "",
    review_reason: "",
    effective_month: "2026-12",
    effective_date: "2026-12-03",
    status: "POSTED",
    override: null,
    rule_id: null,
    rule_match: null,
    move_types: [],
    card_purchase: false,
    ...overrides,
  };
}

describe("formatUsd", () => {
  it.each([
    [123456, "US$ 1.234,56"],
    [5, "US$ 0,05"],
    [-100000, "-US$ 1.000,00"],
    [0, "US$ 0,00"],
    [null, NO_VALUE],
  ])("formatUsd(%j) is %j", (cents, text) => {
    expect(formatUsd(cents)).toBe(text);
  });
});

describe("conversionView", () => {
  it.each([
    ["an older backend row", row(), null],
    [
      "a converted row with a rate",
      row({ dollar_cents: 10000, rate: "5.4321", rate_provisional: false }),
      { foreignText: "US$ 100,00", rateText: "R$ 5.4321 per US$", provisional: false },
    ],
    [
      "a provisional rate",
      row({ dollar_cents: -10000, rate: "5.4321", rate_provisional: true }),
      { foreignText: "-US$ 100,00", rateText: "R$ 5.4321 per US$", provisional: true },
    ],
    [
      "a converted row with no rate yet",
      row({ dollar_cents: 10000, rate: null, rate_provisional: null, cents: null }),
      { foreignText: "US$ 100,00", rateText: CONVERSION_LABEL.RATE_MISSING, provisional: false },
    ],
    [
      "an empty rate reads as missing",
      row({ dollar_cents: 10000, rate: "", rate_provisional: true }),
      { foreignText: "US$ 100,00", rateText: CONVERSION_LABEL.RATE_MISSING, provisional: false },
    ],
  ])("%s", (_name, input, expected) => {
    expect(conversionView(input)).toEqual(expected);
  });
});

describe("noReaisText", () => {
  it.each([
    ["a row with an amount", row({ cents: 100, review_reason: "" }), null],
    ["a rate missing row", row({ cents: null, review_reason: REVIEW_REASON.EXCHANGE_RATE_MISSING }), "No exchange rate is stored for this day yet, so the row has no amount in reais and is left out of every figure."],
    ["a row with no amount", row({ cents: null, review_reason: REVIEW_REASON.NO_REAIS_AMOUNT }), "This row has no amount in reais, so it is left out of every figure."],
    ["an unknown reason", row({ cents: null, review_reason: "" }), "This row has no amount in reais, so it is left out of every figure."],
    ["an inherited reason name", row({ cents: null, review_reason: "constructor" as CashflowTransaction["review_reason"] }), "This row has no amount in reais, so it is left out of every figure."],
  ])("%s", (_name, input, expected) => {
    expect(noReaisText(input)).toBe(expected);
  });
});
