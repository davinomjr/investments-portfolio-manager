import { describe, expect, it } from "vitest";
import { DRILLDOWN_LABEL, PANEL_LIST_LABEL } from "./cashflow-drilldown";
import { REVIEW_LABEL } from "./cashflow-review";

// The spending panel shows money spent as positive, so its amount is not a cash effect; income keeps the cash effect's sign.
// To Review and search keep the cash-effect label, because money out is negative there.
describe("panel list labels", () => {
  it("names the panel list columns Description and Amount", () => {
    expect(PANEL_LIST_LABEL).toEqual({ DESCRIPTION_HEADER: "Description", AMOUNT_HEADER: "Amount" });
  });

  it("keeps the cash-effect amount header on To Review and search", () => {
    expect(REVIEW_LABEL.AMOUNT_HEADER).toBe("Amount (Cash Effect)");
  });

  it("gives the spending panel its money-back note", () => {
    expect(DRILLDOWN_LABEL.NEGATIVE_NOTE).toBe("Negative means money back.");
  });
});
