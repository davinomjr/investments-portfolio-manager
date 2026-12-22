import type { DetailRow } from "@/lib/cashflow-twelve-months";
import { DETAIL_INDENT_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";

export function DetailLine({ line }: { line: DetailRow }) {
  return (
    <li
      className={`flex min-w-0 items-baseline justify-between gap-4 border-t border-white/10 py-2 text-sm first:border-t-0 ${
        line.depth === 1 ? DETAIL_INDENT_CLASS : ""
      } ${line.muted ? MUTED_TEXT_CLASS : ""}`}
    >
      <span className="min-w-0 break-words">{line.label}</span>
      <span className="whitespace-nowrap tabular-nums">{line.value}</span>
    </li>
  );
}
