"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useState, useEffect } from "react";
import { NAV_ITEMS } from "@/lib/nav-items";

export function BottomNav() {
  const pathname = usePathname();
  const [pendingHref, setPendingHref] = useState<string | null>(null);

  useEffect(() => {
    setPendingHref(null);
  }, [pathname]);

  return (
    <nav
      className="fixed inset-x-0 bottom-0 z-20 md:hidden flex justify-center"
      style={{
        paddingBottom: "max(1.25rem, env(safe-area-inset-bottom))",
        transform: "translateZ(0)",
        willChange: "transform",
      }}
    >
      <div className="flex items-center gap-2 rounded-full bg-[#0d0f14] px-3 py-2.5 shadow-2xl border border-white/[0.06]">
        {NAV_ITEMS.map((item) => {
          const active = pathname === item.href;
          const pending = pendingHref === item.href && !active;
          return (
            <Link
              key={item.href}
              href={item.href}
              onClick={() => { if (!active) setPendingHref(item.href); }}
              aria-label={item.label}
              className={`flex items-center justify-center rounded-full p-3.5 transition-all duration-150 ${
                active
                  ? "bg-white/90 text-[#0d0f14]"
                  : pending
                  ? "animate-pulse text-white/40"
                  : "text-white/30 hover:text-white/60 hover:bg-white/5"
              }`}
            >
              <item.Icon size={22} strokeWidth={1.75} />
            </Link>
          );
        })}
      </div>
    </nav>
  );
}
