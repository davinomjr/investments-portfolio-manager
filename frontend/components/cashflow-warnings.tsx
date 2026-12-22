import { investedNotice, warningRows } from "@/lib/cashflow-status";
import type { CashflowWarning } from "@/lib/cashflow-types";

export function CashflowWarnings({ warnings, investedUnreliable }: { warnings: CashflowWarning[]; investedUnreliable: boolean }) {
  const rows = warningRows(warnings);
  const notice = investedNotice(investedUnreliable);
  if (rows.length === 0 && notice === null) return null;

  return (
    <section className="min-w-0 rounded-[2rem] border border-amber-300/35 bg-amber-300/10 p-5 sm:p-6">
      <h2 className="text-xs uppercase tracking-[0.3em] text-amber-100/70">Data Warnings</h2>
      {rows.length > 0 ? (
        <ul className="mt-3 flex flex-col gap-2 text-sm leading-6 text-amber-50">
          {rows.map((row, index) => (
            <li key={index} className="break-words">
              {row.text}
            </li>
          ))}
        </ul>
      ) : null}
      {notice !== null ? <p className="mt-3 break-words text-sm leading-6 text-amber-100/85">{notice}</p> : null}
    </section>
  );
}
