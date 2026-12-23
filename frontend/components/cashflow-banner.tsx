import { STATUS_TONE, STATUS_TONE_STYLE, banner } from "@/lib/cashflow-status";
import type { CashflowStatus } from "@/lib/cashflow-types";

export function CashflowBanner({ status }: { status: CashflowStatus }) {
  const content = banner(status);
  if (content === null) return null;
  const style = STATUS_TONE_STYLE[STATUS_TONE.FAILED];

  return (
    <section role="status" className={`min-w-0 rounded-[2rem] border p-5 sm:p-6 ${style.card}`}>
      <h2 className={`break-words text-xl font-semibold ${style.heading}`}>{content.title}</h2>
      <div className={`mt-3 flex flex-col gap-1 text-sm leading-6 ${style.body}`}>
        {content.lines.map((line, index) => (
          <p key={index} className="break-words">
            {line}
          </p>
        ))}
      </div>
    </section>
  );
}
