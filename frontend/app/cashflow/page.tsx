export const dynamic = "force-dynamic";

import { redirect } from "next/navigation";
import { CASHFLOW_LOAD_FAILED_MESSAGE, CashflowFetchError, fetchCashflowSummary } from "@/lib/api";
import { CashflowLive } from "@/components/cashflow-live";
import type { CashflowSummary } from "@/lib/cashflow-types";

const STATUS_UNAUTHORIZED = 401;

export default async function CashflowPage() {
  let loadError: string | null = null;
  let summary: CashflowSummary | null = null;

  try {
    summary = await fetchCashflowSummary();
  } catch (error) {
    if (error instanceof CashflowFetchError && error.status === STATUS_UNAUTHORIZED) {
      redirect("/login");
    }
    loadError = error instanceof CashflowFetchError ? error.message : CASHFLOW_LOAD_FAILED_MESSAGE;
  }

  if (loadError !== null || summary === null) {
    return (
      <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-8 md:gap-8 md:px-10 md:py-10">
        <section className="rounded-[2rem] border border-white/15 bg-white/10 p-5 text-sm text-white">
          {loadError} Reload this page to try again.
        </section>
      </main>
    );
  }

  return <CashflowLive initial={summary} initialNow={new Date().toISOString()} />;
}
