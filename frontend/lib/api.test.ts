import { afterEach, describe, expect, it, vi } from "vitest";
import {
  CASHFLOW_LOAD_FAILED_MESSAGE,
  CASHFLOW_NOT_SIGNED_IN_MESSAGE,
  CASHFLOW_UNAVAILABLE_MESSAGE,
  CashflowFetchError,
  cashflowErrorMessage,
  fetchCashflowSummary,
} from "./api";

vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => undefined }),
}));

const CASHFLOW_PATH = "/cashflow/summary";
const LEAKED_BODY = "database path /secret/portfolio.db";

const ERROR_CASES = [
  ["internal error", 500, CASHFLOW_UNAVAILABLE_MESSAGE],
  ["unauthorized", 401, CASHFLOW_NOT_SIGNED_IN_MESSAGE],
  ["not found", 404, CASHFLOW_LOAD_FAILED_MESSAGE],
  ["bad gateway", 502, CASHFLOW_LOAD_FAILED_MESSAGE],
] as const;

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("cashflowErrorMessage", () => {
  it.each(ERROR_CASES)("%s (%i)", (_name, status, expected) => {
    expect(cashflowErrorMessage(status)).toBe(expected);
  });
});

describe("fetchCashflowSummary", () => {
  it("returns the parsed summary from the cash flow endpoint", async () => {
    const summary = { invested_unreliable: false };
    const fetchMock = vi.fn(async (_input: RequestInfo | URL) => new Response(JSON.stringify(summary), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    await expect(fetchCashflowSummary()).resolves.toEqual(summary);
    expect(String(fetchMock.mock.calls[0][0])).toMatch(new RegExp(`${CASHFLOW_PATH}$`));
  });

  it.each(ERROR_CASES)("throws a fixed message on %s without the response body", async (_name, status, expected) => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(LEAKED_BODY, { status })));

    const error = await fetchCashflowSummary().catch((caught: unknown) => caught);
    expect(error).toBeInstanceOf(CashflowFetchError);
    expect((error as CashflowFetchError).status).toBe(status);
    expect((error as CashflowFetchError).message).toBe(expected);
    expect((error as CashflowFetchError).message).not.toContain(LEAKED_BODY);
  });

  it("throws the fixed load-failed message when a 200 body is not JSON", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("<html>secret</html>", { status: 200 })));

    const error = await fetchCashflowSummary().catch((caught: unknown) => caught);
    expect(error).toBeInstanceOf(CashflowFetchError);
    expect((error as CashflowFetchError).message).toBe(CASHFLOW_LOAD_FAILED_MESSAGE);
    expect((error as CashflowFetchError).message).not.toContain("secret");
  });
});
