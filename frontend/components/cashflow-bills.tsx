import { CashflowBillsTable } from "@/components/cashflow-bills-table";
import { BILL_INTRO, BILL_NOTE, billRows } from "@/lib/cashflow-bills";
import { MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { Bill } from "@/lib/cashflow-types";

const EMPTY_TEXT = "No card bills.";

export function CashflowBills({ bills, currentYear }: { bills: Bill[]; currentYear: number }) {
  const rows = billRows(bills, currentYear);
  if (rows.length === 0) {
    return <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{EMPTY_TEXT}</p>;
  }

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{BILL_INTRO}</p>
      <CashflowBillsTable rows={rows} />
      <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{BILL_NOTE}</p>
    </div>
  );
}
