import type { ReactNode } from "react";

// Hiding is done in CSS (see the data-values-hidden rule in globals.css), so this
// stays free of hooks and works in server components.
export function Money({ children }: { children: ReactNode }) {
  return <span data-money>{children}</span>;
}
