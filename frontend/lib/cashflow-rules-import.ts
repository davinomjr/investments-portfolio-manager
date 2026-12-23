import type { Banner } from "@/lib/cashflow-status";
import type { CashflowRulesImport } from "@/lib/cashflow-types";

export const RULES_IMPORT_TITLE = "Cashflow Rules Not Applied";
const RULES_IMPORT_BODY =
  "Spending may be overstated: the rules from CASHFLOW_RULES were not imported at startup, so they are not applied. The import is retried on the next restart.";
// The red notice on /cashflow when the startup import failed. It names a rule only when that rule failed
// validation, and it never shows rule text.
export function rulesImportBanner(status: CashflowRulesImport): Banner | null {
  if (!status.failed) return null;
  const lines = [RULES_IMPORT_BODY];
  if (status.rule > 0) lines.push(`Rule ${status.rule} failed validation: fix it in CASHFLOW_RULES, then restart.`);
  return { title: RULES_IMPORT_TITLE, lines };
}
