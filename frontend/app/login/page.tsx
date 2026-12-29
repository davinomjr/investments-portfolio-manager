"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { loginWaitMessage } from "@/lib/login-wait";

export default function LoginPage() {
  const router = useRouter();
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      const base = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
      const res = await fetch(`${base}/api/auth/login`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ password }),
        credentials: "include",
      });
      if (res.ok) {
        // Keep loading=true — page navigates away, no need to reset
        window.location.replace(`${base}/`);
        return;
      }
      if (res.status === 429) {
        setError(loginWaitMessage(res.headers.get("Retry-After")));
        setLoading(false);
        return;
      }
      const data = await res.json().catch(() => ({}));
      setError(data.detail ?? "Invalid password.");
    } catch {
      setError("Network error. Please try again.");
    }
    setLoading(false);
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-[#1a1d25] px-4">
      <div className="w-full max-w-sm rounded-2xl border border-white/10 bg-[#22262f] p-8">
        <p className="text-[11px] uppercase tracking-[0.35em] text-white/45">Portfolio Manager</p>
        <h1 className="mt-3 text-xl font-semibold text-white">Sign in</h1>
        <form onSubmit={handleSubmit} className="mt-6 flex flex-col gap-4">
          <input
            type="password"
            placeholder="Password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            className="w-full rounded-lg border border-white/15 bg-white/5 px-4 py-3 text-sm text-white placeholder-white/30 outline-none focus:border-white/40 focus:ring-0"
          />
          {error && <p className="text-sm text-red-400">{error}</p>}
          <button
            type="submit"
            disabled={loading}
            className="rounded-lg bg-white px-4 py-3 text-sm font-semibold text-[#1a1d25] transition hover:bg-white/90 disabled:opacity-50"
          >
            {loading ? "Signing in…" : "Sign in"}
          </button>
        </form>
      </div>
    </main>
  );
}
