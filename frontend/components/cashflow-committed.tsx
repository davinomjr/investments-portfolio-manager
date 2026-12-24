import { sectionTitleId } from "@/components/cashflow-section";
import { Money } from "@/components/money";
import { committedRows } from "@/lib/cashflow-committed";
import { CashflowScroll } from "@/components/cashflow-scroll";
import { BODY_CELL_CLASS, CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, HEADER_CELL_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import type { Committed } from "@/lib/cashflow-types";

const SECTION_NUMBER = 7;
const EMPTY_TEXT = "No committed purchases.";
const MONTH_HEADER = "Month";
const AMOUNT_HEADER = "Amount";
const PURCHASES_HEADER = "Purchases";

export function CashflowCommitted({ committed, currentMonth }: { committed: Committed; currentMonth: string }) {
  const rows = committedRows(committed, currentMonth);
  if (rows === null) {
    return <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{EMPTY_TEXT}</p>;
  }

  return (
    <CashflowScroll>
      <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="w-full min-w-[20rem] border-separate border-spacing-0 text-sm tabular-nums">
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
            <tr key={row.key} className={`${HOVER_ROW_CLASS} ${row.total ? "font-medium" : ""}`}>
              <th
                scope="row"
                className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left whitespace-nowrap ${row.emphasis ? "font-semibold text-white" : "font-normal"}`}
              >
                {row.label}
              </th>
              <td className={`${BODY_CELL_CLASS} ${row.emphasis ? "font-semibold text-white" : ""}`}>
                {row.amountMoney ? <Money>{row.amount}</Money> : row.amount}
              </td>
              <td className={`${BODY_CELL_CLASS} ${MUTED_TEXT_CLASS}`}>{row.purchases}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </CashflowScroll>
  );
}
