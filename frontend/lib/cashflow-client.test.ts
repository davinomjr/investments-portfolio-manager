import { afterEach, describe, expect, it, vi } from "vitest";
import { CashflowFetchError } from "./cashflow-messages";
import {
  API_BASE,
  fetchCashflowReview,
  fetchCashflowSearch,
  fetchCashflowTransactions,
  overrideUrl,
  patchTransactionOverride,
  reviewUrl,
  searchUrl,
  transactionsUrl,
} from "./cashflow-client";

const FAKE_ID = "fake-tx-1";
const NOT_SIGNED_IN = "Not signed in.";
const LOAD_FAILED = "Could not load cash flow.";
const SAVE_FAILED = "Could not save override.";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function stubFetch(response: Response): ReturnType<typeof vi.fn> {
  const mock = vi.fn().mockResolvedValue(response);
  vi.stubGlobal("fetch", mock);
  return mock;
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("URL building", () => {
  it.each([
    [{}, "/cashflow/transactions"],
    [{ month: "2026-03" }, "/cashflow/transactions?month=2026-03"],
    [
      { month: "2026-03", category: "fake-cat", bucket: "spending", throughDay: 21, page: 2, pageSize: 50 },
      "/cashflow/transactions?month=2026-03&category=fake-cat&bucket=spending&through_day=21&page=2&page_size=50",
    ],
    [
      { month: "2026-03", category: "fake-cat", bucket: "spending", page: 2, pageSize: 50 },
      "/cashflow/transactions?month=2026-03&category=fake-cat&bucket=spending&page=2&page_size=50",
    ],
    [{ ruleId: "rule-fake-1", page: 2, pageSize: 100 }, "/cashflow/transactions?rule_id=rule-fake-1&page=2&page_size=100"],
    [{ doubleCount: true, pageSize: 100 }, "/cashflow/transactions?double_count=1&page_size=100"],
    [{ doubleCount: false }, "/cashflow/transactions"],
  ])("transactionsUrl(%j) builds the query in a fixed order", (filter, path) => {
    expect(transactionsUrl(filter)).toBe(`${API_BASE}${path}`);
  });

  it("reviewUrl keeps the reason and page, and omits them when absent", () => {
    expect(reviewUrl()).toBe(`${API_BASE}/cashflow/review`);
    expect(reviewUrl("bank_transfers", 3)).toBe(`${API_BASE}/cashflow/review?reason=bank_transfers&page=3`);
    expect(reviewUrl("exchange", 2, 100)).toBe(`${API_BASE}/cashflow/review?reason=exchange&page=2&page_size=100`);
    expect(reviewUrl(undefined, undefined, 100)).toBe(`${API_BASE}/cashflow/review?page_size=100`);
  });

  it("searchUrl encodes q and keeps the page", () => {
    expect(searchUrl("fake term & more")).toBe(`${API_BASE}/cashflow/search?q=fake+term+%26+more`);
    expect(searchUrl("fake", 2)).toBe(`${API_BASE}/cashflow/search?q=fake&page=2`);
  });

  it("overrideUrl encodes the id into the path", () => {
    expect(overrideUrl("fake/id 1")).toBe(`${API_BASE}/transactions/fake%2Fid%201/override`);
  });
});

describe("fetchers", () => {
  it("GET transactions calls the built URL", async () => {
    const page = { items: [], total: 0, page: 1, page_size: 50 };
    const mock = stubFetch(jsonResponse(page));
    await expect(fetchCashflowTransactions({ month: "2026-03" })).resolves.toEqual(page);
    expect(mock).toHaveBeenCalledWith(`${API_BASE}/cashflow/transactions?month=2026-03`, undefined);
  });

  it("GET review and search call their URLs", async () => {
    const empty = { items: [], total: 0, page: 1, page_size: 50 };
    const mock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(empty))
      .mockResolvedValueOnce(jsonResponse(empty));
    vi.stubGlobal("fetch", mock);
    await fetchCashflowReview("exchange", 2);
    await fetchCashflowSearch("fake");
    expect(mock.mock.calls[0][0]).toBe(`${API_BASE}/cashflow/review?reason=exchange&page=2`);
    expect(mock.mock.calls[1][0]).toBe(`${API_BASE}/cashflow/search?q=fake`);
  });

  it("a 400 throws the API's detail text", async () => {
    stubFetch(jsonResponse({ detail: "invalid month" }, 400));
    const err = await fetchCashflowTransactions({ month: "2026-13" }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(CashflowFetchError);
    expect((err as CashflowFetchError).status).toBe(400);
    expect((err as Error).message).toBe("invalid month");
  });

  it("a non-JSON failure falls back to the fixed load text", async () => {
    stubFetch(new Response("<html>fake</html>", { status: 500 }));
    await expect(fetchCashflowReview()).rejects.toThrow(LOAD_FAILED);
  });

  it("a rejected fetch throws the fixed fallback, never the raw TypeError", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("fake network failure")));
    const err = await fetchCashflowSearch("fake").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(CashflowFetchError);
    expect((err as CashflowFetchError).status).toBe(0);
    expect((err as Error).message).toBe(LOAD_FAILED);
  });

  it("a 2xx with a body that is not JSON throws the fixed fallback, never a SyntaxError", async () => {
    stubFetch(new Response("<html>fake</html>", { status: 200 }));
    const err = await fetchCashflowReview().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(CashflowFetchError);
    expect((err as CashflowFetchError).status).toBe(200);
    expect((err as Error).message).toBe(LOAD_FAILED);
  });

  it("a PATCH that is rejected in flight throws the save fallback", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("fake network failure")));
    await expect(patchTransactionOverride(FAKE_ID, {})).rejects.toThrow(SAVE_FAILED);
  });

  it("a 401 keeps the sign-in text", async () => {
    stubFetch(jsonResponse({ detail: "unauthorized" }, 401));
    await expect(fetchCashflowSearch("fake")).rejects.toMatchObject({ status: 401, message: NOT_SIGNED_IN });
  });

  it("PATCH sends the JSON body to the override URL", async () => {
    const row = { id: FAKE_ID };
    const mock = stubFetch(jsonResponse(row));
    await expect(patchTransactionOverride(FAKE_ID, { kind: null, reviewed: true })).resolves.toEqual(row);
    expect(mock).toHaveBeenCalledWith(overrideUrl(FAKE_ID), {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ kind: null, reviewed: true }),
    });
  });

  it("a 400 on PATCH shows the API's detail", async () => {
    stubFetch(jsonResponse({ detail: "category does not fit the kind" }, 400));
    await expect(patchTransactionOverride(FAKE_ID, { kind: "move", category: "fake" })).rejects.toThrow(
      "category does not fit the kind",
    );
  });

  it("a PATCH failure without a detail uses the save text", async () => {
    stubFetch(new Response("", { status: 500 }));
    await expect(patchTransactionOverride(FAKE_ID, {})).rejects.toThrow(SAVE_FAILED);
  });
});
