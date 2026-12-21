"use client";

import { useRouter } from "next/navigation";
import { useState, useTransition } from "react";
import type { ImportJobResponse } from "@/lib/api";

const API_BASE = (process.env.NEXT_PUBLIC_BASE_PATH ?? "") + (process.env.NEXT_PUBLIC_API_BASE_URL ?? "/api");

type ImportMethod = "pluggy" | "ibkr";

type RemoteSource = "ibkr" | "pluggy" | "pluggy-accounts";

const JOB_SOURCE: Record<RemoteSource, string> = {
  ibkr: "ibkr",
  pluggy: "pluggy",
  "pluggy-accounts": "pluggy_accounts",
};

const POLL_INTERVAL_MS = 5000;
// The accounts job can run up to five minutes on a full history refetch; the others finish sooner.
const MAX_POLLS: Record<RemoteSource, number> = { ibkr: 30, pluggy: 30, "pluggy-accounts": 66 };

const TABS: { id: ImportMethod; label: string; shortLabel: string }[] = [
  { id: "pluggy", label: "Open Finance", shortLabel: "Pluggy" },
  { id: "ibkr", label: "IBKR sync", shortLabel: "IBKR" },
];

function formatTimestamp(iso: string): string {
  try {
    return new Intl.DateTimeFormat("en-US", {
      month: "short",
      day: "numeric",
      hour: "numeric",
      minute: "2-digit",
    }).format(new Date(iso));
  } catch {
    return iso;
  }
}

function ImportStatusBadge({ label, job }: { label: string; job: ImportJobResponse | null }) {
  if (!job) {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3 py-1 text-xs font-medium text-white/55">
        <span className="h-1.5 w-1.5 rounded-full bg-white/40" />
        {label}: never synced
      </span>
    );
  }
  if (job.status === "completed") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/15 px-3 py-1 text-xs font-medium text-emerald-400">
        <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
        {label} synced: {formatTimestamp(job.updated_at)}
      </span>
    );
  }
  if (job.status === "failed") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-red-500/15 px-3 py-1 text-xs font-medium text-red-400">
        <span className="h-1.5 w-1.5 rounded-full bg-red-400" />
        {label} import failed: {job.detail ?? "unknown error"}
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3 py-1 text-xs font-medium text-white/55">
      <span className="h-1.5 w-1.5 rounded-full bg-white/40" />
      {label}: {job.status}
    </span>
  );
}

export function SyncPanel({
  latestIbkrJob,
  latestPluggyJob,
  latestAccountsJob,
}: {
  latestIbkrJob?: ImportJobResponse | null;
  latestPluggyJob?: ImportJobResponse | null;
  latestAccountsJob?: ImportJobResponse | null;
}) {
  const router = useRouter();
  const [activeMethod, setActiveMethod] = useState<ImportMethod>("pluggy");
  const [ibkrResult, setIbkrResult] = useState<string | null>(null);
  const [isIbkrSyncing, startIbkrSyncTransition] = useTransition();
  const [pluggyResult, setPluggyResult] = useState<string | null>(null);
  const [isPluggySyncing, startPluggySyncTransition] = useTransition();

  // Kicks off a background sync job and polls the latest job for that source. ok is true only
  // when the job completed, so a caller can chain the next sync; message is the last text shown.
  const runRemoteSync = async (
    source: RemoteSource,
    label: string,
    setShown: (msg: string | null) => void,
  ): Promise<{ ok: boolean; message: string }> => {
    let message = "";
    const setResult = (msg: string | null) => {
      message = msg ?? "";
      setShown(msg);
    };
    setResult(null);
    try {
      const response = await fetch(`${API_BASE}/portfolio/import-${source}`, { method: "POST" });
      if (!response.ok) {
        const payload = await response.json().catch(() => ({}));
        setResult(payload.detail ?? `${label} sync failed.`);
        return { ok: false, message };
      }
      setResult(`Syncing ${label}… this may take a moment.`);
      for (let i = 0; i < MAX_POLLS[source]; i++) {
        await new Promise((r) => setTimeout(r, POLL_INTERVAL_MS));
        const jobRes = await fetch(`${API_BASE}/portfolio/import-jobs/latest?source=${JOB_SOURCE[source]}`).catch(() => null);
        if (!jobRes?.ok) continue;
        const job = await jobRes.json().catch(() => null);
        if (!job) continue;
        if (job.status === "completed") {
          setResult(job.detail ?? `${label} sync complete.`);
          router.refresh();
          return { ok: true, message };
        }
        if (job.status === "failed") {
          setResult(job.detail ?? `${label} sync failed.`);
          return { ok: false, message };
        }
      }
      setResult(`${label} sync is taking longer than expected — check back shortly.`);
      return { ok: false, message };
    } catch (error) {
      setResult(error instanceof Error ? error.message : `${label} sync failed.`);
      return { ok: false, message };
    }
  };

  const onSyncIBKR = () =>
    startIbkrSyncTransition(async () => {
      await runRemoteSync("ibkr", "IBKR", setIbkrResult);
    });
  // Positions first, then the accounts sync, the same order the scheduler uses. Both results
  // stay on screen, one per line.
  const onSyncPluggy = () =>
    startPluggySyncTransition(async () => {
      const positions = await runRemoteSync("pluggy", "Open Finance", setPluggyResult);
      if (!positions.ok) return;
      await runRemoteSync("pluggy-accounts", "Accounts", (msg) =>
        setPluggyResult(msg ? `${positions.message}\n${msg}` : positions.message),
      );
    });

  return (
    <section className="rounded-[2rem] border border-white/15 bg-[#222530] p-5 shadow-[0_18px_60px_rgba(0,0,0,0.25)] md:p-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-white/55">Import</p>
          <h2 className="mt-2 text-xl font-semibold md:text-2xl">Sync positions</h2>
        </div>
        <div className="flex flex-col items-start gap-2 sm:items-end">
          <ImportStatusBadge label="Open Finance" job={latestPluggyJob ?? null} />
          <ImportStatusBadge label="Accounts" job={latestAccountsJob ?? null} />
          <ImportStatusBadge label="IBKR" job={latestIbkrJob ?? null} />
        </div>
      </div>

      <div
        role="tablist"
        aria-label="Import method"
        className="mt-4 flex w-full rounded-full border border-white/10 bg-black/20 p-1 sm:w-auto sm:self-start"
      >
        {TABS.map((tab) => {
          const isActive = activeMethod === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={isActive}
              onClick={() => setActiveMethod(tab.id)}
              className={`flex-1 rounded-full px-4 py-2 text-sm font-medium transition sm:flex-none ${
                isActive ? "bg-white text-[#1a1d25]" : "text-white/65 hover:text-white"
              }`}
            >
              <span className="sm:hidden">{tab.shortLabel}</span>
              <span className="hidden sm:inline">{tab.label}</span>
            </button>
          );
        })}
      </div>

      <div className="mt-5">
        {activeMethod === "ibkr" && (
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
            <p className="text-sm text-white/65">Pull the latest positions from your IBKR Flex query.</p>
            <button
              type="button"
              onClick={onSyncIBKR}
              disabled={isIbkrSyncing}
              className="inline-flex cursor-pointer items-center justify-center rounded-full border border-white bg-white px-5 py-3 text-sm font-semibold text-[#1a1d25] transition hover:bg-transparent hover:text-white disabled:opacity-50"
            >
              {isIbkrSyncing ? "Syncing..." : "Sync from IBKR"}
            </button>
          </div>
        )}

        {activeMethod === "pluggy" && (
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
            <p className="text-sm text-white/65">Pull your Brazilian positions from your brokers via Open Finance (Meu Pluggy).</p>
            <button
              type="button"
              onClick={onSyncPluggy}
              disabled={isPluggySyncing}
              className="inline-flex cursor-pointer items-center justify-center rounded-full border border-white bg-white px-5 py-3 text-sm font-semibold text-[#1a1d25] transition hover:bg-transparent hover:text-white disabled:opacity-50"
            >
              {isPluggySyncing ? "Syncing..." : "Sync Open Finance"}
            </button>
          </div>
        )}

        {activeMethod === "ibkr" && ibkrResult ? <p className="mt-3 text-sm text-white/65">{ibkrResult}</p> : null}
        {activeMethod === "pluggy" && pluggyResult ? <p className="mt-3 whitespace-pre-line text-sm text-white/65">{pluggyResult}</p> : null}
      </div>
    </section>
  );
}
