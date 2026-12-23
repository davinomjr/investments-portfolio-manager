import { sectionTitleId } from "@/components/cashflow-section";
import { Money } from "@/components/money";
import { BILL_NOTE, billRows } from "@/lib/cashflow-bills";
import { BODY_CELL_CLASS, CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, HEADER_CELL_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import type { Bill } from "@/lib/cashflow-types";

const SECTION_NUMBER = 8;
const EMPTY_TEXT = "No card bills.";
const CARD_HEADER = "Card";
const DUE_HEADER = "Due";
const TOTAL_HEADER = "Total";
const MATCH_HEADER = "Match";
const MATCH_TAG_CLASS = "inline-block rounded-full border border-white/25 px-2 py-0.5 text-xs text-white/75";

export function CashflowBills({ bills, currentYear }: { bills: Bill[]; currentYear: number }) {
  const rows = billRows(bills, currentYear);
  if (rows.length === 0) {
    return <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{EMPTY_TEXT}</p>;
  }

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <div className="min-w-0 overflow-x-auto">
        <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="min-w-[24rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
                {CARD_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {DUE_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {TOTAL_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {MATCH_HEADER}
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.key}>
                <th
                  scope="row"
                  className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left font-normal whitespace-nowrap`}
                >
                  {row.card}
                </th>
                <td className={BODY_CELL_CLASS}>{row.due}</td>
                <td className={BODY_CELL_CLASS}>{row.totalMoney ? <Money>{row.total}</Money> : row.total}</td>
                <td className={BODY_CELL_CLASS}>
                  <span className={MATCH_TAG_CLASS}>
                    {row.match.symbol !== null ? <span aria-hidden="true">{row.match.symbol} </span> : null}
                    {row.match.text}
                    {row.match.amount !== null ? (
                      <>
                        {" "}
                        {row.match.amount.money ? <Money>{row.match.amount.text}</Money> : row.match.amount.text}
                      </>
                    ) : null}
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{BILL_NOTE}</p>
    </div>
  );
}
