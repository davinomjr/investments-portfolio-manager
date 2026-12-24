"use client";

import { useState } from "react";
import { CashflowDoubleCountPanel } from "@/components/cashflow-double-count";
import { HOVER_BUTTON_CLASS } from "@/lib/cashflow-style";
import { investedNotice, warningRows } from "@/lib/cashflow-status";
import { WARNING_CODE, type CashflowWarning } from "@/lib/cashflow-types";

const SHOW_ROWS_LABEL = "Show rows";
const SHOW_ROWS_CLASS =
  `mt-2 block rounded-full border border-amber-100/50 px-3 py-1 text-sm text-amber-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`;

// The side panel sits outside the section, so it stays open after its last warning clears on a save.
export function CashflowWarnings({ warnings, investedUnreliable }: { warnings: CashflowWarning[]; investedUnreliable: boolean }) {
  const [doubleOpen, setDoubleOpen] = useState(false);
  const rows = warningRows(warnings);
  const notice = investedNotice(investedUnreliable);
  const panel = doubleOpen ? <CashflowDoubleCountPanel onClose={() => setDoubleOpen(false)} /> : null;

  return (
    <>
      {rows.length === 0 && notice === null ? null : (
        <section className="min-w-0 rounded-[2rem] border border-amber-300/35 bg-amber-300/10 p-5 sm:p-6">
          <h2 className="text-xs uppercase tracking-[0.3em] text-amber-100/70">Data Warnings</h2>
          {rows.length > 0 ? (
            <ul className="mt-3 flex flex-col gap-2 text-sm leading-6 text-amber-50">
              {rows.map((row, index) => (
                <li key={index} className="break-words">
                  {row.text}
                  {row.code === WARNING_CODE.PROVIDER_DOUBLE_COUNT ? (
                    <button type="button" onClick={() => setDoubleOpen(true)} className={SHOW_ROWS_CLASS}>
                      {SHOW_ROWS_LABEL}
                    </button>
                  ) : null}
                </li>
              ))}
            </ul>
          ) : null}
          {notice !== null ? <p className="mt-3 break-words text-sm leading-6 text-amber-100/85">{notice}</p> : null}
        </section>
      )}
      {panel}
    </>
  );
}
