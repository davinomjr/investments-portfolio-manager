import { biggestIncreases, categoryColumns, categoryRows, monthsUsedNote } from "@/lib/cashflow-categories";
import { CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import type { CategoriesReport } from "@/lib/cashflow-types";

const EMPTY_TEXT = "No spending in the last full months.";
const INCREASES_TITLE = "Biggest Increases";
const CATEGORY_HEADER = "Category";
const AVERAGE_HEADER = "Average";
const LAST_MONTH_HEADER = "Last Month";
const HEADER_CELL_CLASS = "whitespace-nowrap px-3 py-2 text-right font-normal text-white/75";

export function CashflowCategories({ categories }: { categories: CategoriesReport }) {
  if (categories.categories.length === 0) {
    return <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{EMPTY_TEXT}</p>;
  }

  const note = monthsUsedNote(categories.months_used);
  const increases = biggestIncreases(categories);
  const columns = categoryColumns(categories);
  const rows = categoryRows(categories);

  return (
    <>
      {note !== null ? <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{note}</p> : null}

      {increases.length > 0 ? (
        <div className="flex min-w-0 flex-col gap-2">
          <h3 className="text-sm font-medium text-white/85">{INCREASES_TITLE}</h3>
          <ul className="flex min-w-0 flex-wrap gap-2">
            {increases.map((item) => (
              <li key={item.category} className="min-w-0 break-words rounded-2xl border border-white/15 px-3 py-2 text-sm">
                <span className="font-medium">{item.category}</span>{" "}
                <span className={MUTED_TEXT_CLASS}>{item.text}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <div className="min-w-0 overflow-x-auto">
        <table className="min-w-[36rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
                {CATEGORY_HEADER}
              </th>
              {columns.map((column) => (
                <th key={column.month} scope="col" className={HEADER_CELL_CLASS}>
                  {column.label}
                </th>
              ))}
              <th scope="col" className={HEADER_CELL_CLASS}>
                {AVERAGE_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {LAST_MONTH_HEADER}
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
                  {row.name}
                </th>
                {row.cells.map((cell, index) => (
                  <td
                    key={columns[index].month}
                    className={`whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right ${cell.tone}`}
                  >
                    {cell.text}
                  </td>
                ))}
                <td className={`whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right`}>{row.average}</td>
                <td className={`whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right ${row.last.tone}`}>{row.last.text}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
