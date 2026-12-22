import { committedRows } from "@/lib/cashflow-committed";
import { CELL_BORDER_CLASS, CARD_SOLID_BG_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import type { Committed } from "@/lib/cashflow-types";

const EMPTY_TEXT = "No committed purchases.";
const MONTH_HEADER = "Month";
const AMOUNT_HEADER = "Amount";
const PURCHASES_HEADER = "Purchases";
const HEADER_CELL_CLASS = "whitespace-nowrap px-3 py-2 text-right font-normal text-white/75";
const BODY_CELL_CLASS = `whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right`;

export function CashflowCommitted({ committed }: { committed: Committed }) {
  const rows = committedRows(committed);
  if (rows === null) {
    return <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{EMPTY_TEXT}</p>;
  }

  return (
    <div className="min-w-0 overflow-x-auto">
      <table className="min-w-[20rem] border-separate border-spacing-0 text-sm tabular-nums">
        <thead>
          <tr>
            <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
              {MONTH_HEADER}
            </th>
            <th scope="col" className={HEADER_CELL_CLASS}>
              {AMOUNT_HEADER}
            </th>
            <th scope="col" className={HEADER_CELL_CLASS}>
              {PURCHASES_HEADER}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.key} className={row.total ? "font-medium" : undefined}>
              <th
                scope="row"
                className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left whitespace-nowrap ${row.emphasis ? "font-semibold text-white" : "font-normal"}`}
              >
                {row.label}
              </th>
              <td className={`${BODY_CELL_CLASS} ${row.emphasis ? "font-semibold text-white" : ""}`}>{row.amount}</td>
              <td className={`${BODY_CELL_CLASS} ${MUTED_TEXT_CLASS}`}>{row.purchases}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
