import type { ReactNode, RefObject } from "react";

// Numbers are unique on the page, so the id is stable and unique without a prop.
export function sectionTitleId(number: number): string {
  return `cashflow-section-${number}-title`;
}

export function CashflowSection({
  number,
  title,
  containerRef,
  children,
}: {
  number: number;
  title: string;
  containerRef?: RefObject<HTMLElement | null>;
  children: ReactNode;
}) {
  return (
    <section ref={containerRef} className="min-w-0 rounded-[2rem] border border-white/15 bg-white/10 p-5 sm:p-6">
      <div className="flex min-w-0 items-center gap-3">
        <span
          aria-hidden="true"
          className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-white/25 text-xs font-medium text-white/55"
        >
          {number}
        </span>
        <h2 id={sectionTitleId(number)} className="min-w-0 break-words text-2xl font-semibold leading-tight sm:text-3xl">
          {title}
        </h2>
      </div>
      <div className="mt-5 flex min-w-0 flex-col gap-5">{children}</div>
    </section>
  );
}
