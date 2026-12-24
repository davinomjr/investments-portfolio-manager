import { Banknote, Building2, ChartCandlestick, Home } from "lucide-react";

export const NAV_ITEMS = [
  { href: "/", label: "Portfolio", Icon: Home },
  { href: "/cashflow", label: "Cash Flow", Icon: Banknote },
  { href: "/fiis", label: "FIIs", Icon: Building2 },
  { href: "/simulator", label: "Simulator", Icon: ChartCandlestick },
] as const;
