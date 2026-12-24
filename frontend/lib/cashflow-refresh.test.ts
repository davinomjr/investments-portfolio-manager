import { describe, expect, it } from "vitest";
import { createRequestGate, shouldAdoptInitial, withOverrideCategories } from "./cashflow-refresh";
import type { CashflowSummary } from "./cashflow-types";

describe("createRequestGate", () => {
  it("accepts only the newest request", () => {
    const gate = createRequestGate();
    const first = gate.next();
    const second = gate.next();
    expect(gate.isLatest(first)).toBe(false);
    expect(gate.isLatest(second)).toBe(true);
  });

  it("drops every request in flight after invalidate", () => {
    const gate = createRequestGate();
    const pending = gate.next();
    gate.invalidate();
    expect(gate.isLatest(pending)).toBe(false);
    const fresh = gate.next();
    expect(gate.isLatest(fresh)).toBe(true);
  });

  it.each([
    { name: "two responses resolve in order", resolve: [1, 2] },
    { name: "the newer response resolves first", resolve: [2, 1] },
  ])("keeps the newest response when $name", ({ resolve }) => {
    const gate = createRequestGate();
    const ids = [gate.next(), gate.next()];
    const applied: number[] = [];
    for (const id of resolve) {
      if (gate.isLatest(ids[id - 1])) applied.push(id);
    }
    expect(applied).toEqual([2]);
  });

  it("drops an older failure that resolves after a newer success", () => {
    const gate = createRequestGate();
    const failing = gate.next();
    const succeeding = gate.next();
    const outcomes: string[] = [];
    if (gate.isLatest(succeeding)) outcomes.push("ok");
    if (gate.isLatest(failing)) outcomes.push("error");
    expect(outcomes).toEqual(["ok"]);
  });
});

describe("shouldAdoptInitial", () => {
  it.each([
    { applied: false, adopt: true },
    { applied: true, adopt: false },
  ])("adopts the server props when a client read applied is $applied: $adopt", ({ applied, adopt }) => {
    expect(shouldAdoptInitial(applied)).toBe(adopt);
  });
});

describe("withOverrideCategories", () => {
  const fakeSummary = {
    this_month: { spending_cents: 1200 },
    rules_import: { failed: true, rule: 0 },
    override_categories: { spending: ["fake-old"], income: [] },
  } as unknown as CashflowSummary;

  it("replaces only the category lists and keeps every other field", () => {
    const merged = withOverrideCategories(fakeSummary, { spending: ["fake-new"], income: ["fake-income"] });
    expect(merged.override_categories).toEqual({ spending: ["fake-new"], income: ["fake-income"] });
    expect(merged.this_month).toBe(fakeSummary.this_month);
    expect(merged.rules_import).toEqual({ failed: true, rule: 0 });
  });

  it("does not change the summary it was given", () => {
    withOverrideCategories(fakeSummary, { spending: [], income: [] });
    expect(fakeSummary.override_categories).toEqual({ spending: ["fake-old"], income: [] });
  });
});
