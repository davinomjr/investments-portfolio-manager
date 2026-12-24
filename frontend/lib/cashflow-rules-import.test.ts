import { describe, expect, it } from "vitest";
import { RULES_IMPORT_TITLE, rulesImportBanner } from "./cashflow-rules-import";

describe("rulesImportBanner", () => {
  it("shows nothing when the import worked", () => {
    expect(rulesImportBanner({ failed: false, rule: 0 })).toBeNull();
  });

  it("does not throw and shows nothing when the summary has no rules_import", () => {
    expect(() => rulesImportBanner(undefined)).not.toThrow();
    expect(rulesImportBanner(undefined)).toBeNull();
  });

  it("names no rule for a database or parse failure", () => {
    const banner = rulesImportBanner({ failed: true, rule: 0 });
    expect(banner?.title).toBe(RULES_IMPORT_TITLE);
    expect(banner?.lines).toHaveLength(1);
    expect(banner?.lines[0]).toContain("not applied");
    expect(banner?.lines[0]).toContain("retried on the next restart");
    expect(banner?.lines.join(" ")).not.toMatch(/Rule \d/);
  });

  it("names the rule for a validation failure", () => {
    const banner = rulesImportBanner({ failed: true, rule: 2 });
    expect(banner?.lines).toHaveLength(2);
    expect(banner?.lines[1]).toBe("Rule 2 failed validation: fix it in CASHFLOW_RULES, then restart.");
  });

  it("is Title Case and carries no rule text", () => {
    const banner = rulesImportBanner({ failed: true, rule: 3 });
    expect(banner?.title).toBe("Cashflow Rules Not Applied");
    expect(banner?.lines.join(" ")).not.toContain("FAKE");
  });
});
