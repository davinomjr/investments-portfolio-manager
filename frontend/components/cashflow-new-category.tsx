"use client";

import { useId } from "react";
import { TAKEN_MESSAGE, type NewCategoryDraft } from "@/lib/cashflow-new-category";
import { HOVER_BUTTON_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";

const LABEL = "New Category Name";
const BACK_LABEL = "Choose from the list";
const FIELD_LABEL_CLASS = "block text-xs uppercase tracking-[0.2em] text-white/60";
const CONTROL_CLASS =
  "mt-1 w-full min-w-0 rounded-xl border border-white/20 bg-white/5 px-3 py-2 text-sm text-white focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:opacity-60 [color-scheme:dark]";
const BUTTON_CLASS = `rounded-2xl border border-white/20 px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:opacity-50 ${HOVER_BUTTON_CLASS}`;

// The name field under the Category list when "+ New category…" is chosen. The owner's text stays
// in the draft, so a refused or failed save keeps it. Existing is the stored category to offer, or null.
export function CashflowNewCategory({
  draft,
  existing,
  disabled,
  onName,
  onUseExisting,
  onBack,
}: {
  draft: NewCategoryDraft;
  existing: string | null;
  disabled: boolean;
  onName: (name: string) => void;
  onUseExisting: (name: string) => void;
  onBack: () => void;
}) {
  const inputId = useId();
  const messageId = useId();
  return (
    <div className="mt-3 flex flex-col gap-2">
      <label htmlFor={inputId} className={FIELD_LABEL_CLASS}>
        {LABEL}
      </label>
      <input
        id={inputId}
        type="text"
        value={draft.name}
        disabled={disabled}
        autoComplete="off"
        autoCapitalize="sentences"
        spellCheck={false}
        onChange={(event) => onName(event.target.value)}
        aria-invalid={draft.taken}
        aria-describedby={draft.taken ? messageId : undefined}
        className={CONTROL_CLASS}
      />
      {draft.taken ? (
        <div id={messageId} role="alert" className="flex flex-wrap items-center gap-2 text-sm text-amber-200">
          <span className="break-words">{TAKEN_MESSAGE}</span>
          {existing !== null ? (
            <button type="button" onClick={() => onUseExisting(existing)} disabled={disabled} className={BUTTON_CLASS}>
              {`Use ${existing}`}
            </button>
          ) : null}
        </div>
      ) : null}
      <button type="button" onClick={onBack} disabled={disabled} className={`self-start ${TEXT_BUTTON_CLASS} text-sm ${MUTED_TEXT_CLASS}`}>
        {BACK_LABEL}
      </button>
    </div>
  );
}
