import { moveColumns, moveNotes, moveRows } from "@/lib/cashflow-moves";
import { CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import type { Moves } from "@/lib/cashflow-types";
import { sectionTitleId } from "@/components/cashflow-section";

const SECTION_NUMBER = 9;
const EMPTY_TEXT = "No moves in the last full months.";
const MOVE_HEADER = "Move";
const MUTED_NOTE_CLASS = `break-words text-sm ${MUTED_TEXT_CLASS}`;
const HEADER_CELL_CLASS = "whitespace-nowrap px-3 py-2 text-right font-normal text-white/75";
const NUMBER_CELL_CLASS = `whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right`;
const LABEL_CELL_CLASS = `${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left font-normal`;

export function CashflowMoves({ moves }: { moves: Moves }) {
  const columns = moveColumns(moves);
  const rows = moveRows(moves);

  if (columns === null || rows === null) {
    return <p className={MUTED_NOTE_CLASS}>{EMPTY_TEXT}</p>;
  }

  return (
    <>
      <div className="min-w-0 overflow-x-auto">
        <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="min-w-[36rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
                {MOVE_HEADER}
              </th>
              {columns.map((column) => (
                <th key={column.month} scope="col" className={HEADER_CELL_CLASS}>
                  {column.label}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.key}>
                <th scope="row" className={LABEL_CELL_CLASS}>
                  <span className="block">{row.label}</span>
                  {row.note !== null ? <span className={`block text-xs ${MUTED_TEXT_CLASS}`}>{row.note}</span> : null}
                </th>
                {row.cells.map((cell) => (
                  <td key={cell.month} className={NUMBER_CELL_CLASS}>
                    {cell.text}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className={MUTED_NOTE_CLASS}>{moveNotes()}</p>
    </>
  );
}
