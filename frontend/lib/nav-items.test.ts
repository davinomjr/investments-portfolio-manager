import { describe, expect, it } from "vitest";
import { NAV_ITEMS } from "./nav-items";

const TITLE_CASE_LABEL = /^[A-Z][A-Za-z]*( [A-Z][A-Za-z]*)*$/;
const CASHFLOW_HREF = "/cashflow";
const CASHFLOW_LABEL = "Cash Flow";

describe("NAV_ITEMS", () => {
  it("has unique hrefs", () => {
    const hrefs = NAV_ITEMS.map((item) => item.href);
    expect(new Set(hrefs).size).toBe(hrefs.length);
  });

  it("uses Title Case labels", () => {
    for (const item of NAV_ITEMS) {
      expect(item.label, item.href).toMatch(TITLE_CASE_LABEL);
    }
  });

  it("includes the Cash Flow item", () => {
    const item = NAV_ITEMS.find((entry) => entry.href === CASHFLOW_HREF);
    expect(item).toBeDefined();
    expect(item?.label).toBe(CASHFLOW_LABEL);
  });

  it("places Cash Flow second, right after Portfolio", () => {
    expect(NAV_ITEMS.map((item) => item.href)).toEqual([
      "/",
      CASHFLOW_HREF,
      "/fiis",
      "/simulator",
    ]);
  });
});
