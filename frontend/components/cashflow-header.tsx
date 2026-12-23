"use client";

import Link from "next/link";
import { useId, useState, type FormEvent } from "react";
import { CashflowSearchResults } from "@/components/cashflow-search-results";
import { sectionTitleId } from "@/components/cashflow-section";
import { STATUS_TONE_STYLE, statusLine } from "@/lib/cashflow-status";
import { REVIEW_SECTION_NUMBER, reviewPillText } from "@/lib/cashflow-review";
import { SEARCH_LABEL, searchQuery } from "@/lib/cashflow-search";
import type { CashflowStatus, Review } from "@/lib/cashflow-types";
import { HOVER_AMBER_CHIP_CLASS, HOVER_BUTTON_CLASS, HOVER_CHIP_CLASS } from "@/lib/cashflow-style";

const REVIEW_PILL_CLASS =
  `inline-flex items-center rounded-full border border-amber-300/60 bg-amber-300/15 px-3 py-1 text-sm font-semibold text-amber-100 underline-offset-2 [@media(hover:hover)]:hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_AMBER_CHIP_CLASS}`;
const RULES_LINK_CLASS =
  `inline-flex items-center rounded-full border border-white/20 px-3 py-1 text-sm font-medium text-white/85 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_CHIP_CLASS}`;
const SEARCH_INPUT_CLASS =
  "min-w-0 flex-1 rounded-2xl border border-white/20 bg-white/5 px-3 py-2 text-sm text-white placeholder:text-white/45 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white";
const SEARCH_BUTTON_CLASS =
  `shrink-0 rounded-2xl border border-white/20 px-4 py-2 text-sm font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;

export function CashflowHeader({ status, now, review }: { status: CashflowStatus; now: Date; review: Review }) {
  const line = statusLine(status, now);
  const style = STATUS_TONE_STYLE[line.tone];
  const pill = reviewPillText(review.total);
  const [draft, setDraft] = useState("");
  const [submitted, setSubmitted] = useState<string | null>(null);
  const inputId = useId();

  // Only Enter or the button searches; blank input leaves the current results alone.
  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const query = searchQuery(draft);
    if (query !== null) setSubmitted(query);
  }

  return (
    <header className="flex flex-col gap-3">
      <div className="min-w-0">
        <p className="text-xs uppercase tracking-[0.3em] text-white/55">Cash Flow</p>
        <h1 className="mt-2 break-words text-3xl font-semibold leading-tight sm:text-4xl md:text-5xl">Monthly Cash Flow</h1>
        <p className="mt-3 max-w-2xl break-words text-sm leading-6 text-white/60">
          Income, spending and what you kept, from your connected accounts.
        </p>
        <p className="mt-3">
          <Link href="/cashflow/rules" className={RULES_LINK_CLASS}>
            Rules
          </Link>
        </p>
      </div>
      <p className={`flex min-w-0 flex-wrap items-center gap-2 text-sm font-semibold ${style.text}`}>
        <span aria-hidden="true" className={`inline-block h-2 w-2 shrink-0 rounded-full ${style.dot}`} />
        <span className="min-w-0 break-words">{line.outcome}</span>
        {line.syncing ? <span className="min-w-0 break-words text-white/45">· syncing</span> : null}
      </p>
      {pill !== null ? (
        <p>
          <a href={`#${sectionTitleId(REVIEW_SECTION_NUMBER)}`} className={REVIEW_PILL_CLASS}>
            {pill}
          </a>
        </p>
      ) : null}
      <form role="search" onSubmit={onSubmit} className="flex w-full min-w-0 gap-2">
        <label htmlFor={inputId} className="sr-only">
          {SEARCH_LABEL.INPUT}
        </label>
        <input
          id={inputId}
          type="search"
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          placeholder={SEARCH_LABEL.PLACEHOLDER}
          className={SEARCH_INPUT_CLASS}
        />
        <button type="submit" className={SEARCH_BUTTON_CLASS}>
          {SEARCH_LABEL.SUBMIT}
        </button>
      </form>
      {submitted !== null ? (
        <CashflowSearchResults key={submitted} query={submitted} onClose={() => setSubmitted(null)} />
      ) : null}
    </header>
  );
}
