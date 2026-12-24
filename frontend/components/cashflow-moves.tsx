import { Money } from "@/components/money";
import { moveTable } from "@/lib/cashflow-moves";
import { CashflowScroll } from "@/components/cashflow-scroll";
import { BODY_CELL_CLASS, CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, HEADER_CELL_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import type { Moves } from "@/lib/cashflow-types";
import { sectionTitleId } from "@/components/cashflow-section";

const SECTION_NUMBER = 9;
const EMPTY_TEXT = "No moves in the last full months.";
const MOVE_HEADER = "Move";
const MUTED_NOTE_CLASS = `break-words text-sm ${MUTED_TEXT_CLASS}`;
const LABEL_CELL_CLASS = `${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left font-normal`;

export function CashflowMoves({ moves }: { moves: Moves }) {
  const table = moveTable(moves);

  if (table === null) {
    return <p className={MUTED_NOTE_CLASS}>{EMPTY_TEXT}</p>;
  }

  return (
    <>
      <CashflowScroll>
        <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="w-full min-w-[36rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
                {MOVE_HEADER}
              </th>
              {table.columns.map((column) => (
                <th key={column.month} scope="col" className={HEADER_CELL_CLASS}>
                  {column.label}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {table.rows.map((row) => (
              <tr key={row.key} className={HOVER_ROW_CLASS}>
                <th scope="row" className={LABEL_CELL_CLASS}>
                  <span className="block">{row.label}</span>
                  {row.note !== null ? <span className={`block text-xs ${MUTED_TEXT_CLASS}`}>{row.note}</span> : null}
                </th>
                {row.cells.map((cell) => (
                  <td key={cell.month} className={BODY_CELL_CLASS}>
                    {cell.money ? <Money>{cell.text}</Money> : cell.text}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </CashflowScroll>
      <p className={MUTED_NOTE_CLASS}>{table.note}</p>
    </>
  );
}
