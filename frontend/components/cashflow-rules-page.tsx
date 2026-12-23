"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { CashflowOverrideProvider } from "@/components/cashflow-override-context";
import { PreviewGateProvider } from "@/components/cashflow-preview-gate";
import { CashflowRuleForm } from "@/components/cashflow-rule-form";
import { CashflowRuleRows } from "@/components/cashflow-rule-rows";
import { CashflowRulesImportBanner } from "@/components/cashflow-rules-import-banner";
import { fetchCashflowRules, fetchCashflowSummaryClient } from "@/lib/cashflow-client";
import { CASHFLOW_LOAD_FAILED_MESSAGE, CashflowFetchError, STATUS_UNAUTHORIZED } from "@/lib/cashflow-messages";
import { createRequestGate } from "@/lib/cashflow-refresh";
import { RULES_PAGE_LABEL, ruleCardView } from "@/lib/cashflow-rules-page";
import { HOVER_BUTTON_CLASS, HOVER_TINT_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CashflowRuleView, CashflowRulesList, OverrideCategories } from "@/lib/cashflow-types";

type PageData = { rules: CashflowRulesList; categories: OverrideCategories };
type LoadState = { status: "loading" | "ready" | "error"; data: PageData | null; error: string | null };

const INITIAL_STATE: LoadState = { status: "loading", data: null, error: null };
const NEW_BUTTON_CLASS = `rounded-2xl border border-amber-300/60 bg-amber-300/15 px-4 py-2 text-sm font-medium text-amber-100 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;
const RETRY_BUTTON_CLASS = `rounded-full border border-rose-200/50 px-3 py-1 text-sm text-rose-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_TINT_CLASS}`;
const CARD_CLASS = `flex w-full min-w-0 flex-col gap-2 rounded-2xl border border-white/10 bg-white/5 p-4 text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;

function errorMessage(error: unknown): string {
  return error instanceof CashflowFetchError ? error.message : CASHFLOW_LOAD_FAILED_MESSAGE;
}

// The stored rules, newest first as the server lists them, with the shared rule form for a new rule and the
// rows of a tapped card. Both reads run on mount; a save reloads them, and a failed reload keeps the list with a Retry.
export function CashflowRulesPage() {
  const router = useRouter();
  const [state, setState] = useState<LoadState>(INITIAL_STATE);
  const [creating, setCreating] = useState(false);
  const [openRule, setOpenRule] = useState<CashflowRuleView | null>(null);
  // Only the newest read may apply, so an older response cannot overwrite a newer list.
  const gate = useRef(createRequestGate()).current;

  const load = useCallback(() => {
    const id = gate.next();
    setState((previous) => ({ ...previous, status: "loading", error: null }));
    return Promise.all([fetchCashflowRules(), fetchCashflowSummaryClient()])
      .then(([rules, summary]) => {
        if (!gate.isLatest(id)) return;
        setState({ status: "ready", data: { rules, categories: summary.override_categories }, error: null });
      })
      .catch((error: unknown) => {
        if (!gate.isLatest(id)) return;
        if (error instanceof CashflowFetchError && error.status === STATUS_UNAUTHORIZED) {
          router.replace("/login");
          return;
        }
        setState((previous) => ({ ...previous, status: "error", error: errorMessage(error) }));
      });
  }, [gate, router]);

  useEffect(() => {
    void load();
  }, [load]);

  // The rule form asks for category lists only after a refused name; the rules list is left as it is.
  const refreshCategories = useCallback(() => {
    return fetchCashflowSummaryClient()
      .then((summary) => {
        setState((previous) => (previous.data === null ? previous : { ...previous, data: { ...previous.data, categories: summary.override_categories } }));
      })
      .catch((error: unknown) => {
        if (error instanceof CashflowFetchError && error.status === STATUS_UNAUTHORIZED) router.replace("/login");
      });
  }, [router]);

  const data = state.data;
  const categories = data?.categories ?? { spending: [], income: [] };

  return (
    <CashflowOverrideProvider categories={categories} onSaved={() => void load()} onRefreshCategories={refreshCategories}>
      <PreviewGateProvider>
        <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-8 md:gap-8 md:px-10 md:py-10">
          <header className="flex min-w-0 flex-col gap-3">
            <p className="text-xs uppercase tracking-[0.3em] text-white/55">
              <Link href="/cashflow" className={`${TEXT_BUTTON_CLASS} text-white/55`}>
                Cash Flow
              </Link>
            </p>
            <div className="flex min-w-0 flex-wrap items-end justify-between gap-3">
              <h1 className="min-w-0 break-words text-3xl font-semibold leading-tight sm:text-4xl md:text-5xl">{RULES_PAGE_LABEL.HEADING}</h1>
              <button type="button" onClick={() => setCreating(true)} className={NEW_BUTTON_CLASS}>
                {RULES_PAGE_LABEL.NEW_RULE}
              </button>
            </div>
          </header>

          {data !== null ? <CashflowRulesImportBanner status={data.rules.rules_import} /> : null}

          {data !== null && data.rules.imported ? <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{RULES_PAGE_LABEL.IMPORTED}</p> : null}

          {state.status === "loading" && data === null ? (
            <p role="status" className={`text-sm ${MUTED_TEXT_CLASS}`}>
              {RULES_PAGE_LABEL.LOADING}
            </p>
          ) : null}

          {state.error !== null ? (
            <div role="alert" className="flex min-w-0 flex-wrap items-center gap-3 rounded-2xl border border-rose-300/40 bg-rose-500/10 p-4 text-sm text-rose-100">
              <p className="min-w-0 break-words">{state.error}</p>
              <button type="button" onClick={() => void load()} className={RETRY_BUTTON_CLASS}>
                {RULES_PAGE_LABEL.RETRY}
              </button>
            </div>
          ) : null}

          {data !== null && data.rules.rules.length === 0 ? <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{RULES_PAGE_LABEL.EMPTY}</p> : null}

          {data !== null && data.rules.rules.length > 0 ? (
            <ul className="grid list-none gap-3 md:grid-cols-2">
              {data.rules.rules.map((rule) => {
                const view = ruleCardView(rule);
                return (
                  <li key={view.id} className="min-w-0">
                    <button type="button" onClick={() => setOpenRule(rule)} className={CARD_CLASS}>
                      <span className="break-words text-base font-semibold">{view.matchLine}</span>
                      <span className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{view.scope}</span>
                      <span className="break-words text-sm">
                        {view.countText}
                        {view.lastMatchText !== null ? ` · ${view.lastMatchText}` : ""}
                      </span>
                      {view.warning !== null ? <span className="break-words text-sm text-amber-200">{view.warning}</span> : null}
                      {view.skipped ? (
                        <span className="break-words text-sm text-rose-200">
                          {RULES_PAGE_LABEL.NOT_WORKING}
                          {view.reason !== null ? `: ${view.reason}` : ""}
                        </span>
                      ) : null}
                    </button>
                  </li>
                );
              })}
            </ul>
          ) : null}
        </main>

        {openRule !== null ? (
          <CashflowRuleRows ruleId={openRule.id} heading={ruleCardView(openRule).matchLine} onClose={() => setOpenRule(null)} />
        ) : null}

        {creating ? (
          <CashflowRuleForm
            rule={null}
            onBack={() => setCreating(false)}
            onSaved={() => {
              setCreating(false);
              void load();
            }}
          />
        ) : null}
      </PreviewGateProvider>
    </CashflowOverrideProvider>
  );
}
