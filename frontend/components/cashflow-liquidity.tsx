import {
  DONUT_KEY,
  LIQUIDITY_STATE,
  MESSAGE_TONE,
  donut,
  donutSummary,
  historyBars,
  historyLines,
  liquidityState,
  LIQUIDITY_NOT_CONFIGURED_TEXT,
  message,
  rows,
  type DonutKey,
  type MessageTone,
} from "@/lib/cashflow-liquidity";
import {
  BAD_BAR_CLASS,
  BAD_STROKE_CLASS,
  BAD_TEXT_CLASS,
  GOOD_BAR_CLASS,
  GOOD_STROKE_CLASS,
  GOOD_TEXT_CLASS,
  MUTED_TEXT_CLASS,
  NEUTRAL_STROKE_CLASS,
  TRACK_STROKE_CLASS,
} from "@/lib/cashflow-style";
import { Money } from "@/components/money";
import type { Liquidity } from "@/lib/cashflow-types";

const RESERVE_LABEL = "Reserve";
const HISTORY_TITLE = "Month-End Liquidity";
const RING_RADIUS = 40;
const RING_STROKE = 14;
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;

const TONE_TEXT_CLASS: Record<MessageTone, string> = {
  [MESSAGE_TONE.GOOD]: GOOD_TEXT_CLASS,
  [MESSAGE_TONE.BAD]: BAD_TEXT_CLASS,
  [MESSAGE_TONE.MUTED]: MUTED_TEXT_CLASS,
};

const RING_STROKE_CLASS: Record<DonutKey, string> = {
  [DONUT_KEY.HELD]: GOOD_STROKE_CLASS,
  [DONUT_KEY.AVAILABLE]: NEUTRAL_STROKE_CLASS,
  [DONUT_KEY.MISSING]: BAD_STROKE_CLASS,
};

export function CashflowLiquidity({ liquidity }: { liquidity: Liquidity }) {
  if (liquidityState(liquidity) === LIQUIDITY_STATE.NOT_CONFIGURED) {
    return <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{LIQUIDITY_NOT_CONFIGURED_TEXT}</p>;
  }

  const reserve = liquidity.reserve_setting_cents;
  const ring = donut(liquidity);
  const lines = rows(liquidity);
  const summary = message(liquidity);
  const chart = historyBars(liquidity.history, reserve);
  const chartLines = historyLines(liquidity.history, reserve);
  const donutLine = donutSummary(liquidity);

  let offset = 0;
  return (
    <div className="flex min-w-0 flex-col gap-6">
      <div className="flex min-w-0 flex-col gap-6 sm:flex-row sm:items-center sm:gap-8">
        <div className="relative h-36 w-36 shrink-0 self-center" aria-hidden="true">
          <svg viewBox="0 0 100 100" className="h-full w-full -rotate-90" focusable="false">
            <circle cx="50" cy="50" r={RING_RADIUS} fill="none" strokeWidth={RING_STROKE} className={TRACK_STROKE_CLASS} />
            {ring.segments
              .filter((segment) => segment.fraction > 0)
              .map((segment) => {
                const length = segment.fraction * RING_CIRCUMFERENCE;
                const dashOffset = -offset * RING_CIRCUMFERENCE;
                offset += segment.fraction;
                return (
                  <circle
                    key={segment.key}
                    cx="50"
                    cy="50"
                    r={RING_RADIUS}
                    fill="none"
                    strokeWidth={RING_STROKE}
                    className={RING_STROKE_CLASS[segment.key]}
                    strokeDasharray={`${length} ${RING_CIRCUMFERENCE}`}
                    strokeDashoffset={dashOffset}
                  />
                );
              })}
          </svg>
          <span className="absolute inset-0 flex items-center justify-center text-lg font-semibold tabular-nums">{ring.centre}</span>
        </div>

        <ul className="flex min-w-0 flex-1 flex-col">
          {lines.map((line) => (
            <li key={line.key} className="flex min-w-0 items-baseline justify-between gap-4 border-t border-white/10 py-2 first:border-t-0">
              <span className="min-w-0">
                <span className="block break-words text-sm text-white/85">{line.label}</span>
                {line.note !== null ? (
                  <span className={`block break-words text-xs ${MUTED_TEXT_CLASS}`}>
                    {line.noteMoney ? <Money>{line.note}</Money> : line.note}
                  </span>
                ) : null}
              </span>
              <span className="whitespace-nowrap text-right text-base font-semibold tabular-nums">
                {line.valueMoney ? <Money>{line.value}</Money> : line.value}
              </span>
            </li>
          ))}
        </ul>
      </div>

      <p className={`break-words text-sm ${TONE_TEXT_CLASS[summary.tone]}`}>
        {summary.parts.map((part, index) => (part.money ? <Money key={index}>{part.text}</Money> : part.text))}
      </p>

      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-1">
          <h3 className={`text-sm ${MUTED_TEXT_CLASS}`}>{HISTORY_TITLE}</h3>
          {chart.reserveLine !== null ? (
            <span className={`flex items-center gap-2 text-xs ${MUTED_TEXT_CLASS}`}>
              <span aria-hidden="true" className="w-5 border-t border-dashed border-white/70" />
              {RESERVE_LABEL}
            </span>
          ) : null}
        </div>
        <div className="min-w-0 overflow-x-auto" aria-hidden="true">
          <div className="flex min-w-0 flex-col gap-2">
            <div className="relative flex h-40 gap-1 border-b border-white/15">
              {chart.bars.map((bar, index) => (
                <div key={index} className="relative flex h-full min-w-0 flex-1 items-end justify-center">
                  {bar.hasData ? (
                    <div
                      className={`w-full max-w-[1.5rem] rounded-t ${bar.below ? BAD_BAR_CLASS : GOOD_BAR_CLASS}`}
                      style={{ height: `${bar.height * 100}%` }}
                    />
                  ) : (
                    <span className={`absolute bottom-1 left-0 right-0 text-center text-[10px] ${MUTED_TEXT_CLASS}`}>—</span>
                  )}
                </div>
              ))}
              {chart.reserveLine !== null ? (
                <div
                  className="pointer-events-none absolute inset-x-0 border-t border-dashed border-white/70"
                  style={{ bottom: `${chart.reserveLine * 100}%` }}
                />
              ) : null}
            </div>
            <div className="flex gap-1">
              {chart.bars.map((bar, index) => (
                <span key={index} className={`min-w-0 flex-1 text-center text-[10px] leading-4 ${MUTED_TEXT_CLASS}`}>
                  <span className="sm:hidden">{bar.initial}</span>
                  <span className="hidden sm:inline">{bar.label}</span>
                </span>
              ))}
            </div>
          </div>
        </div>
        <ul className="sr-only">
          {donutLine !== null ? <li>{donutLine}</li> : null}
          {chartLines.map((parts, index) => (
            <li key={index}>{parts.map((part, partIndex) => (part.money ? <Money key={partIndex}>{part.text}</Money> : part.text))}</li>
          ))}
        </ul>
      </div>
    </div>
  );
}
