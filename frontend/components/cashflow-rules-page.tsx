"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { CashflowOverrideProvider } from "@/components/cashflow-override-context";
import { CashflowOwnerCategories } from "@/components/cashflow-owner-categories";
import { PreviewGateProvider } from "@/components/cashflow-preview-gate";
import { CashflowRuleDelete } from "@/components/cashflow-rule-delete";
import { CashflowRuleForm } from "@/components/cashflow-rule-form";
import { CashflowRuleRows } from "@/components/cashflow-rule-rows";
import { CashflowRulesImportBanner } from "@/components/cashflow-rules-import-banner";
import { fetchCashflowRules, fetchCashflowSummaryClient } from "@/lib/cashflow-client";
import { CASHFLOW_LOAD_FAILED_MESSAGE, CashflowFetchError, STATUS_UNAUTHORIZED } from "@/lib/cashflow-messages";
import { createRequestGate } from "@/lib/cashflow-refresh";
import { RULES_MANAGE_LABEL, ruleCardElementId, ruleIdFromSearch } from "@/lib/cashflow-rules-manage";
import { RULES_PAGE_LABEL, ruleCardView, rulesLoadError } from "@/lib/cashflow-rules-page";
import { HOVER_BUTTON_CLASS, HOVER_TINT_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CashflowRuleView, CashflowRulesList, OverrideCategories } from "@/lib/cashflow-types";

// The rules and the category lists load separately: a failed summary read does not hide the rules.
type RulesState = {
  status: "loading" | "ready" | "error";
  rules: CashflowRulesList | null;
  error: string | null;
  // Set after a save, edit or delete whose reload failed, until a read succeeds.
  saved: boolean;
};
type CategoriesState = { categories: OverrideCategories | null; error: string | null };

const INITIAL_RULES: RulesState = { status: "loading", rules: null, error: null, saved: false };
const INITIAL_CATEGORIES: CategoriesState = { categories: null, error: null };
const EMPTY_CATEGORIES: OverrideCategories = { spending: [], income: [] };
const NEW_BUTTON_CLASS = `rounded-2xl border border-amber-300/60 bg-amber-300/15 px-4 py-2 text-sm font-medium text-amber-100 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:cursor-not-allowed disabled:opacity-50 ${HOVER_BUTTON_CLASS}`;
const RETRY_BUTTON_CLASS = `rounded-full border border-rose-200/50 px-3 py-1 text-sm text-rose-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_TINT_CLASS}`;
const ALERT_CLASS = "flex min-w-0 flex-wrap items-center gap-3 rounded-2xl border border-rose-300/40 bg-rose-500/10 p-4 text-sm text-rose-100";
const CARD_CLASS = "flex w-full min-w-0 flex-col gap-3 rounded-2xl border border-white/10 bg-white/5 p-4";
const CARD_OPEN_CLASS = `flex min-w-0 flex-col gap-2 rounded-xl p-1 text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;
const CARD_FOCUS_CLASS = "ring-2 ring-amber-300/70";
const ACTION_BUTTON_CLASS = `rounded-2xl border border-white/20 px-3 py-1.5 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:cursor-not-allowed disabled:opacity-50 ${HOVER_BUTTON_CLASS}`;
const DELETE_BUTTON_CLASS = `rounded-2xl border border-rose-300/50 px-3 py-1.5 text-sm font-medium text-rose-100 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_TINT_CLASS}`;

function errorMessage(error: unknown): string {
  return error instanceof CashflowFetchError ? error.message : CASHFLOW_LOAD_FAILED_MESSAGE;
}

// The stored rules, newest first as the server lists them, with the shared rule form for a new or edited rule,
// the delete confirmation, the rows of a tapped card and the owner's categories. A save, edit or delete reloads
// the list; a failed reload keeps what is on screen, says the change was saved, and offers a Retry.
export function CashflowRulesPage() {
  const router = useRouter();
  const [rules, setRules] = useState<RulesState>(INITIAL_RULES);
  const [categoryState, setCategoryState] = useState<CategoriesState>(INITIAL_CATEGORIES);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<CashflowRuleView | null>(null);
  const [deleting, setDeleting] = useState<CashflowRuleView | null>(null);
  const [openRule, setOpenRule] = useState<CashflowRuleView | null>(null);
  // Set from the URL: the card of the rule the Transaction form's "Edit the rule" opened this page for.
  const [focusedRuleId, setFocusedRuleId] = useState<string | null>(null);
  // Only the newest read of each kind may apply, so an older response cannot overwrite a newer one.
  const rulesGate = useRef(createRequestGate()).current;
  const categoriesGate = useRef(createRequestGate()).current;

  const signedOut = useCallback(
    (error: unknown) => error instanceof CashflowFetchError && error.status === STATUS_UNAUTHORIZED,
    [],
  );

  const loadRules = useCallback(
    (afterSave = false) => {
      const id = rulesGate.next();
      setRules((previous) => ({ ...previous, status: "loading" }));
      return fetchCashflowRules()
        .then((list) => {
          if (!rulesGate.isLatest(id)) return;
          setRules({ status: "ready", rules: list, error: null, saved: false });
        })
        .catch((error: unknown) => {
          if (!rulesGate.isLatest(id)) return;
          if (signedOut(error)) {
            router.replace("/login");
            return;
          }
          setRules((previous) => {
            const saved = afterSave || previous.saved;
            return { ...previous, status: "error", error: rulesLoadError(saved, errorMessage(error)), saved };
          });
        });
    },
    [rulesGate, router, signedOut],
  );

  const loadCategories = useCallback(() => {
    const id = categoriesGate.next();
    return fetchCashflowSummaryClient()
      .then((summary) => {
        if (!categoriesGate.isLatest(id)) return;
        setCategoryState({ categories: summary.override_categories, error: null });
      })
      .catch((error: unknown) => {
        if (!categoriesGate.isLatest(id)) return;
        if (signedOut(error)) {
          router.replace("/login");
          return;
        }
        // Keeps the categories already loaded; only a first load leaves New Rule off.
        setCategoryState((previous) => ({ ...previous, error: RULES_PAGE_LABEL.CATEGORIES_FAILED }));
      });
  }, [categoriesGate, router, signedOut]);

  useEffect(() => {
    void loadRules();
    void loadCategories();
  }, [loadRules, loadCategories]);

  // Reads the rule id from the URL after mount, so the server render and the first client render match.
  useEffect(() => {
    setFocusedRuleId(ruleIdFromSearch(window.location.search));
  }, []);

  const list = rules.rules;
  // Brings the named card into view once per id; a later reload leaves the owner's scroll position alone.
  const scrolledIdRef = useRef<string | null>(null);
  useEffect(() => {
    if (focusedRuleId === null || list === null || scrolledIdRef.current === focusedRuleId) return;
    scrolledIdRef.current = focusedRuleId;
    document.getElementById(ruleCardElementId(focusedRuleId))?.scrollIntoView({ block: "center" });
  }, [focusedRuleId, list]);

  const categories = categoryState.categories ?? EMPTY_CATEGORIES;

  return (
    <CashflowOverrideProvider categories={categories} onSaved={() => void loadRules(true)} onRefreshCategories={loadCategories}>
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
              <button type="button" onClick={() => setCreating(true)} disabled={categoryState.categories === null} className={NEW_BUTTON_CLASS}>
                {RULES_PAGE_LABEL.NEW_RULE}
              </button>
            </div>
          </header>

          {categoryState.error !== null ? (
            <div role="alert" className={ALERT_CLASS}>
              <p className="min-w-0 break-words">{categoryState.error}</p>
              <button type="button" onClick={() => void loadCategories()} className={RETRY_BUTTON_CLASS}>
                {RULES_PAGE_LABEL.RETRY}
              </button>
            </div>
          ) : null}

          {list !== null ? <CashflowRulesImportBanner status={list.rules_import} /> : null}

          {list !== null && list.imported ? <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{RULES_PAGE_LABEL.IMPORTED}</p> : null}

          {rules.status === "loading" && list === null ? (
            <p role="status" className={`text-sm ${MUTED_TEXT_CLASS}`}>
              {RULES_PAGE_LABEL.LOADING}
            </p>
          ) : null}

          {rules.error !== null ? (
            <div role="alert" className={ALERT_CLASS}>
              <p className="min-w-0 break-words">{rules.error}</p>
              <button type="button" onClick={() => void loadRules()} className={RETRY_BUTTON_CLASS}>
                {RULES_PAGE_LABEL.RETRY}
              </button>
            </div>
          ) : null}

          {list !== null && list.rules.length === 0 ? <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{RULES_PAGE_LABEL.EMPTY}</p> : null}

          {list !== null && list.rules.length > 0 ? (
            <ul className="grid list-none gap-3 md:grid-cols-2">
              {list.rules.map((rule) => {
                const view = ruleCardView(rule);
                const focused = view.id === focusedRuleId;
                return (
                  <li key={view.id} id={ruleCardElementId(view.id)} className="min-w-0">
                    <div className={`${CARD_CLASS} ${focused ? CARD_FOCUS_CLASS : ""}`}>
                      <button type="button" onClick={() => setOpenRule(rule)} className={CARD_OPEN_CLASS}>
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
                      <div className="flex flex-wrap gap-2">
                        {rule.editable ? (
                          <button
                            type="button"
                            onClick={() => setEditing(rule)}
                            disabled={categoryState.categories === null}
                            className={ACTION_BUTTON_CLASS}
                          >
                            {RULES_MANAGE_LABEL.EDIT}
                          </button>
                        ) : null}
                        <button type="button" onClick={() => setDeleting(rule)} className={DELETE_BUTTON_CLASS}>
                          {RULES_MANAGE_LABEL.DELETE}
                        </button>
                      </div>
                    </div>
                  </li>
                );
              })}
            </ul>
          ) : null}

          {list !== null ? (
            <CashflowOwnerCategories
              categories={list.owner_categories}
              onChanged={() => {
                // Runs after a failed delete too, so it re-reads without claiming a save.
                void loadRules();
                void loadCategories();
              }}
            />
          ) : null}
        </main>

        {openRule !== null ? (
          <CashflowRuleRows
            ruleId={openRule.id}
            heading={ruleCardView(openRule).matchLine}
            skipped={ruleCardView(openRule).skipped}
            onClose={() => setOpenRule(null)}
          />
        ) : null}

        {creating ? (
          <CashflowRuleForm
            rule={null}
            onBack={() => setCreating(false)}
            onSaved={() => {
              setCreating(false);
              void loadRules(true);
              void loadCategories();
            }}
          />
        ) : null}

        {editing !== null ? (
          <CashflowRuleForm
            rule={editing}
            // Closing re-reads the list, so a rule that was gone or changed is shown as it is now.
            onBack={() => {
              setEditing(null);
              void loadRules();
            }}
            onStale={() => void loadRules()}
            onSaved={() => {
              setEditing(null);
              void loadRules(true);
              void loadCategories();
            }}
          />
        ) : null}

        {/* A 409 or 404 on delete saved nothing: the list was changed elsewhere, so it is only read again. */}
        {deleting !== null ? (
          <CashflowRuleDelete
            rule={deleting}
            onClose={() => setDeleting(null)}
            onDeleted={() => {
              setDeleting(null);
              void loadRules(true);
              void loadCategories();
            }}
            onListChanged={() => void loadRules()}
          />
        ) : null}
      </PreviewGateProvider>
    </CashflowOverrideProvider>
  );
}
