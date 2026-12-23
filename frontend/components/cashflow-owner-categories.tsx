"use client";

import { useState } from "react";
import { CashflowSidePanel } from "@/components/cashflow-side-panel";
import { deleteCashflowCategory } from "@/lib/cashflow-client";
import { CashflowFetchError } from "@/lib/cashflow-messages";
import { RULES_MANAGE_LABEL, categoryDeleteNote, ownerCategoryAction } from "@/lib/cashflow-rules-manage";
import { HOVER_BUTTON_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";

const STATUS_NO_RESPONSE = 0;
const ROW_CLASS = "flex min-w-0 flex-wrap items-center justify-between gap-3 rounded-2xl border border-white/10 bg-white/5 p-3";
const BUTTON_BASE_CLASS = "rounded-2xl border px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:cursor-not-allowed disabled:opacity-50";
const BUTTON_SECONDARY_CLASS = `${BUTTON_BASE_CLASS} border-white/20 ${HOVER_BUTTON_CLASS}`;
const BUTTON_DANGER_CLASS = `${BUTTON_BASE_CLASS} border-rose-300/60 bg-rose-500/15 text-rose-100`;

export type OwnerCategory = { name: string; in_use: boolean };

// The owner's own categories. Only a category no row or rule names has a Delete; the others say "In use".
// The list is reloaded after every attempt, so a refused delete shows the category as it is now.
export function CashflowOwnerCategories({ categories, onChanged }: { categories: OwnerCategory[]; onChanged: () => void }) {
  const [pending, setPending] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [note, setNote] = useState<string | null>(null);

  async function remove(name: string) {
    setDeleting(true);
    setNote(null);
    try {
      await deleteCashflowCategory(name);
    } catch (failure) {
      const status = failure instanceof CashflowFetchError ? failure.status : STATUS_NO_RESPONSE;
      setNote(categoryDeleteNote(status));
    } finally {
      setDeleting(false);
      setPending(null);
      onChanged();
    }
  }

  const closeConfirm = () => {
    if (!deleting) setPending(null);
  };

  return (
    <section aria-labelledby="owner-categories-heading" className="flex min-w-0 flex-col gap-3">
      <h2 id="owner-categories-heading" className="break-words text-xl font-semibold leading-tight">
        {RULES_MANAGE_LABEL.CATEGORIES_HEADING}
      </h2>
      {note !== null ? (
        <p role="alert" className="break-words text-sm text-rose-200">
          {note}
        </p>
      ) : null}
      {categories.length === 0 ? <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{RULES_MANAGE_LABEL.CATEGORIES_EMPTY}</p> : null}
      {categories.length > 0 ? (
        <ul className="flex list-none flex-col gap-2">
          {categories.map((category) => (
            <li key={category.name} className={ROW_CLASS}>
              <span className="min-w-0 break-words text-sm font-medium">{category.name}</span>
              {ownerCategoryAction(category) === "delete" ? (
                <button type="button" onClick={() => setPending(category.name)} className={BUTTON_DANGER_CLASS}>
                  {RULES_MANAGE_LABEL.DELETE}
                </button>
              ) : (
                <span className={`text-sm ${MUTED_TEXT_CLASS}`}>{RULES_MANAGE_LABEL.IN_USE}</span>
              )}
            </li>
          ))}
        </ul>
      ) : null}

      {pending !== null ? (
        <CashflowSidePanel
          title={RULES_MANAGE_LABEL.CATEGORY_DELETE_HEADING}
          onClose={closeConfirm}
          closeDisabled={deleting}
          footer={
            <div className="flex flex-wrap justify-end gap-2">
              <button type="button" onClick={closeConfirm} disabled={deleting} className={BUTTON_SECONDARY_CLASS}>
                {RULES_MANAGE_LABEL.CANCEL}
              </button>
              <button type="button" onClick={() => void remove(pending)} disabled={deleting} className={BUTTON_DANGER_CLASS}>
                {RULES_MANAGE_LABEL.DELETE}
              </button>
            </div>
          }
        >
          <div className="flex min-w-0 flex-col gap-3">
            <p className="break-words text-base font-semibold">{pending}</p>
            <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{RULES_MANAGE_LABEL.CATEGORY_DELETE_TEXT}</p>
          </div>
        </CashflowSidePanel>
      ) : null}
    </section>
  );
}
