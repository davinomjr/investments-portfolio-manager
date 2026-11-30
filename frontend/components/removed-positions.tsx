"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { dismissRemovedPosition, restorePosition, type RemovedPosition } from "@/lib/api";
import { formatHoldingLabel } from "@/lib/asset-style";
import { useVisibility } from "@/components/visibility-context";

const ALL = "__all__";

const brl = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", maximumFractionDigits: 0 });

function formatDay(day: string): string {
  const [y, m, d] = day.split("-").map(Number);
  if (!y || !m || !d) return day;
  return new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" }).format(new Date(y, m - 1, d));
}

// Positions held in the last two weeks that a sync removed. Lets the user put
// back holdings an Open Finance feed glitch dropped.
export function RemovedPositions({ positions }: { positions: RemovedPosition[] }) {
  const router = useRouter();
  const { visible } = useVisibility();
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  if (positions.length === 0) return null;

  const run = async (ticker: string, action: (t: string) => Promise<void>, failure: string) => {
    setBusy(ticker);
    setError(null);
    try {
      await action(ticker);
      router.refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : failure);
    } finally {
      setBusy(null);
    }
  };

  // Hides every listed position at once (the card disappears).
  const dismissAll = async () => {
    setBusy(ALL);
    setError(null);
    try {
      for (const p of positions) {
        await dismissRemovedPosition(p.ticker);
      }
      router.refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to dismiss positions.");
    } finally {
      setBusy(null);
    }
  };

  return (
    <section className="rounded-[2rem] border border-amber-300/25 bg-[#222530] p-4 md:p-6">
      <div className="flex items-center justify-between gap-3">
        <p className="text-xs uppercase tracking-[0.3em] text-amber-300/80">Recently removed</p>
        <button
          type="button"
          onClick={() => void dismissAll()}
          disabled={busy !== null}
          className="rounded-full border border-white/30 px-3 py-1 text-xs font-semibold text-white/80 transition hover:border-white hover:text-white disabled:opacity-50"
        >
          {busy === ALL ? "Dismissing..." : "Dismiss all"}
        </button>
      </div>
      <p className="mt-2 text-sm text-white/65">
        These positions were in your portfolio in the last two weeks but a sync removed them. Restore the ones you still hold; dismiss the ones you sold.
      </p>
      <ul className="mt-4 flex flex-col gap-2">
        {positions.map((p) => (
          <li key={p.ticker} className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-2xl border border-white/10 bg-[#272a36] px-4 py-3">
            <div className="min-w-0 flex-1">
              <p className="font-semibold">{formatHoldingLabel(p.ticker, p.company_name, p.asset_type)}</p>
              <p className="text-xs text-white/50">
                {visible ? `${p.quantity} · ${brl.format(p.market_value_brl)}` : "**"} · last seen {formatDay(p.last_seen)}
              </p>
            </div>
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => void run(p.ticker, dismissRemovedPosition, "Failed to dismiss position.")}
                disabled={busy !== null}
                className="rounded-full border border-white/30 px-4 py-2 text-sm font-semibold text-white/80 transition hover:border-white hover:text-white disabled:opacity-50"
              >
                Dismiss
              </button>
              <button
                type="button"
                onClick={() => void run(p.ticker, restorePosition, "Failed to restore position.")}
                disabled={busy !== null}
                className="rounded-full border border-white bg-white px-4 py-2 text-sm font-semibold text-[#1a1d25] transition hover:bg-transparent hover:text-white disabled:opacity-50"
              >
                {busy === p.ticker ? "Working..." : "Restore"}
              </button>
            </div>
          </li>
        ))}
      </ul>
      {error ? <p className="mt-3 text-sm text-rose-300">{error}</p> : null}
    </section>
  );
}
