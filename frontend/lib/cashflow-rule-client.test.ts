import { afterEach, describe, expect, it, vi } from "vitest";
import { CashflowFetchError } from "./cashflow-messages";
import {
  API_BASE,
  createCashflowRule,
  fetchCashflowRules,
  previewCashflowRule,
  rulesPreviewUrl,
  rulesUrl,
  ruleUrl,
  updateCashflowRule,
} from "./cashflow-client";
import type { RuleBody } from "./cashflow-rule-form";

const FAKE_ID = "r-fake1";
const FAKE_MATCH = "FAKE NEEDLE";
const RULE_SAVE_FAILED = "Could not save the rule.";
const RULE_PREVIEW_FAILED = "Could not check this rule.";
const BODY: RuleBody = { match: FAKE_MATCH, account_type: "BANK", result: { class: "investment_move", move_type: "investment" } };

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

describe("rule URLs", () => {
  it("carry the rule id and never the match text", () => {
    expect(rulesUrl()).toBe(`${API_BASE}/cashflow/rules`);
    expect(rulesPreviewUrl()).toBe(`${API_BASE}/cashflow/rules/preview`);
    expect(ruleUrl(FAKE_ID)).toBe(`${API_BASE}/cashflow/rules/${FAKE_ID}`);
    for (const url of [rulesUrl(), rulesPreviewUrl(), ruleUrl(FAKE_ID)]) {
      expect(url).not.toContain("NEEDLE");
    }
  });
});

describe("rule requests", () => {
  it("POSTs the preview with the match text in the body only", async () => {
    const mock = stubFetch(jsonResponse({ matches: 1 }));
    await previewCashflowRule({ rule_id: FAKE_ID, ...BODY });
    expect(mock).toHaveBeenCalledWith(rulesPreviewUrl(), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ rule_id: FAKE_ID, ...BODY }),
    });
  });

  it("PUTs an edit with its revision", async () => {
    const mock = stubFetch(jsonResponse({ rule: { id: FAKE_ID } }));
    await updateCashflowRule(FAKE_ID, BODY, 4);
    expect(mock).toHaveBeenCalledWith(ruleUrl(FAKE_ID), {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...BODY, revision: 4 }),
    });
  });

  it("POSTs a create", async () => {
    const mock = stubFetch(jsonResponse({ rule: { id: FAKE_ID } }, 201));
    await createCashflowRule(BODY);
    expect(mock).toHaveBeenCalledWith(rulesUrl(), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(BODY),
    });
  });

  it("reads the list", async () => {
    stubFetch(jsonResponse({ rules: [], owner_categories: [], imported: true, rules_import: { failed: false, rule: 0 } }));
    await expect(fetchCashflowRules()).resolves.toMatchObject({ rules: [], imported: true });
  });

  it("a 409 on a stale edit keeps the API's detail for the form to recognise", async () => {
    stubFetch(jsonResponse({ detail: "rule changed" }, 409));
    const failure = await updateCashflowRule(FAKE_ID, BODY, 1).catch((error: unknown) => error);
    expect(failure).toBeInstanceOf(CashflowFetchError);
    expect(failure).toMatchObject({ status: 409, message: "rule changed" });
  });

  it("a 400 shows the API's fixed detail", async () => {
    stubFetch(jsonResponse({ detail: "invalid rule" }, 400));
    await expect(createCashflowRule(BODY)).rejects.toThrow("invalid rule");
  });

  it("a save failure without a detail uses the save text", async () => {
    stubFetch(new Response("", { status: 500 }));
    await expect(createCashflowRule(BODY)).rejects.toThrow(RULE_SAVE_FAILED);
  });

  it("a preview failure uses the preview text", async () => {
    stubFetch(new Response("", { status: 500 }));
    await expect(previewCashflowRule(BODY)).rejects.toThrow(RULE_PREVIEW_FAILED);
  });
});
