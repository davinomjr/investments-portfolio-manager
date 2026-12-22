import { STATUS_TONE, statusLine, SYNCING_SUFFIX, type StatusTone } from "@/lib/cashflow-status";
import type { CashflowStatus } from "@/lib/cashflow-types";

const DOT_CLASS: Record<StatusTone, string> = {
  [STATUS_TONE.OK]: "bg-emerald-300",
  [STATUS_TONE.FAILED]: "bg-rose-300",
};
const TEXT_CLASS: Record<StatusTone, string> = {
  [STATUS_TONE.OK]: "text-emerald-300",
  [STATUS_TONE.FAILED]: "text-rose-300",
};

export function CashflowHeader({ status, now }: { status: CashflowStatus; now: Date }) {
  const line = statusLine(status, now);
  const outcome = status.syncing ? line.text.slice(0, -SYNCING_SUFFIX.length) : line.text;

  return (
    <header className="flex flex-col gap-3">
      <div className="min-w-0">
        <p className="text-xs uppercase tracking-[0.3em] text-white/55">Cash Flow</p>
        <h1 className="mt-2 break-words text-3xl font-semibold leading-tight sm:text-4xl md:text-5xl">Monthly Cash Flow</h1>
        <p className="mt-3 max-w-2xl break-words text-sm leading-6 text-white/60">
          Income, spending and what happened to your surplus, from your connected accounts.
        </p>
      </div>
      <p className={`flex min-w-0 flex-wrap items-center gap-2 text-sm font-semibold ${TEXT_CLASS[line.tone]}`}>
        <span aria-hidden="true" className={`inline-block h-2 w-2 shrink-0 rounded-full ${DOT_CLASS[line.tone]}`} />
        <span className="min-w-0 break-words">{outcome}</span>
        {status.syncing ? <span className="min-w-0 break-words text-white/45">{SYNCING_SUFFIX.trimStart()}</span> : null}
      </p>
    </header>
  );
}
