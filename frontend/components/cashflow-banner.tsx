import { banner } from "@/lib/cashflow-status";
import type { CashflowStatus } from "@/lib/cashflow-types";

export function CashflowBanner({ status }: { status: CashflowStatus }) {
  const content = banner(status);
  if (content === null) return null;

  return (
    <section role="alert" className="min-w-0 rounded-[2rem] border border-rose-300/40 bg-rose-500/10 p-5 sm:p-6">
      <h2 className="break-words text-xl font-semibold text-rose-100">{content.title}</h2>
      <div className="mt-3 flex flex-col gap-1 text-sm leading-6 text-rose-50/85">
        {content.lines.map((line, index) => (
          <p key={index} className="break-words">
            {line}
          </p>
        ))}
      </div>
    </section>
  );
}
