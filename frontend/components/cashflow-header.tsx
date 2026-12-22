import { STATUS_TONE_STYLE, statusLine } from "@/lib/cashflow-status";
import type { CashflowStatus } from "@/lib/cashflow-types";

export function CashflowHeader({ status, now }: { status: CashflowStatus; now: Date }) {
  const line = statusLine(status, now);
  const style = STATUS_TONE_STYLE[line.tone];

  return (
    <header className="flex flex-col gap-3">
      <div className="min-w-0">
        <p className="text-xs uppercase tracking-[0.3em] text-white/55">Cash Flow</p>
        <h1 className="mt-2 break-words text-3xl font-semibold leading-tight sm:text-4xl md:text-5xl">Monthly Cash Flow</h1>
        <p className="mt-3 max-w-2xl break-words text-sm leading-6 text-white/60">
          Income, spending and what happened to your surplus, from your connected accounts.
        </p>
      </div>
      <p className={`flex min-w-0 flex-wrap items-center gap-2 text-sm font-semibold ${style.text}`}>
        <span aria-hidden="true" className={`inline-block h-2 w-2 shrink-0 rounded-full ${style.dot}`} />
        <span className="min-w-0 break-words">{line.outcome}</span>
        {line.syncing ? <span className="min-w-0 break-words text-white/45">· syncing</span> : null}
      </p>
    </header>
  );
}
