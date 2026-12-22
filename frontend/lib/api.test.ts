import { afterEach, describe, expect, it, vi } from "vitest";
import { cashflowErrorMessage, fetchCashflowSummary } from "./api";

vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => undefined }),
}));

const CASHFLOW_PATH = "/cashflow/summary";
const LEAKED_BODY = "database path /secret/portfolio.db";

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("cashflowErrorMessage", () => {
  it.each([
    ["internal error", 500, "Cash flow is unavailable right now"],
    ["unauthorized", 401, "Not signed in"],
    ["not found", 404, "Could not load cash flow"],
    ["bad gateway", 502, "Could not load cash flow"],
  ])("%s (%i)", (_name, status, expected) => {
    expect(cashflowErrorMessage(status)).toBe(expected);
  });
});

describe("fetchCashflowSummary", () => {
  it("returns the parsed summary from the cash flow endpoint", async () => {
    const summary = { invested_unreliable: false };
    const fetchMock = vi.fn(async () => new Response(JSON.stringify(summary), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    await expect(fetchCashflowSummary()).resolves.toEqual(summary);
    expect(String(fetchMock.mock.calls[0][0])).toMatch(new RegExp(`${CASHFLOW_PATH}$`));
  });

  it.each([
    ["internal error", 500, "Cash flow is unavailable right now"],
    ["unauthorized", 401, "Not signed in"],
    ["other failure", 404, "Could not load cash flow"],
  ])("throws a fixed message on %s without the response body", async (_name, status, expected) => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(LEAKED_BODY, { status })));

    const error = await fetchCashflowSummary().catch((caught: unknown) => caught);
    expect(error).toBeInstanceOf(Error);
    expect((error as Error).message).toBe(expected);
    expect((error as Error).message).not.toContain(LEAKED_BODY);
  });
});
