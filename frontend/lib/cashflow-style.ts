export const MUTED_TEXT_CLASS = "text-white/55";

// A form field's label and its input, shared by the override and rule forms.
export const FIELD_LABEL_CLASS = "block text-xs uppercase tracking-[0.2em] text-white/60";
export const CONTROL_CLASS =
  "mt-1 w-full min-w-0 rounded-xl border border-white/20 bg-white/5 px-3 py-2 text-sm text-white focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:opacity-60 [color-scheme:dark]";

// Hover styles apply only where a pointer can hover (`hover: hover`). A tap on a
// touch screen leaves the element in its hover state, so an ungated hover sticks.
// Scoped to Cash Flow: the rest of the app keeps Tailwind's default hover variant.
// The classes are written out in full so Tailwind's content scan generates them.

// Tint for table rows, body cells and chart hit targets.
export const HOVER_TINT_CLASS = "[@media(hover:hover)]:hover:bg-white/5";
// The row sets `group` so its sticky cells can follow the row tint.
export const HOVER_ROW_CLASS = `group ${HOVER_TINT_CLASS}`;
export const HOVER_CELL_CLASS = HOVER_TINT_CLASS;
// The sticky cell's solid background hides the row tint, so it repeats the tint as a solid colour:
// the card's solid background with bg-white/5 on top.
export const HOVER_STICKY_CLASS = "[@media(hover:hover)]:group-hover:bg-[#3f414e]";
export const HOVER_CHIP_CLASS = "[@media(hover:hover)]:hover:border-white/40 [@media(hover:hover)]:hover:bg-white/10";
// Amber for the buttons and pills that already carry the amber look.
export const HOVER_AMBER_CHIP_CLASS = "[@media(hover:hover)]:hover:border-amber-300/80 [@media(hover:hover)]:hover:bg-amber-300/25";
// Disabled and aria-disabled (loading) buttons keep their resting look.
export const HOVER_BUTTON_CLASS =
  "[@media(hover:hover)]:[&:not(:disabled):not([aria-disabled=true])]:hover:border-white/40 [@media(hover:hover)]:[&:not(:disabled):not([aria-disabled=true])]:hover:bg-white/10 [@media(hover:hover)]:[&:not(:disabled):not([aria-disabled=true])]:hover:text-white";
export const HOVER_AMBER_BUTTON_CLASS =
  "[@media(hover:hover)]:[&:not(:disabled):not([aria-disabled=true])]:hover:border-amber-300/80 [@media(hover:hover)]:[&:not(:disabled):not([aria-disabled=true])]:hover:bg-amber-300/25 [@media(hover:hover)]:[&:not(:disabled):not([aria-disabled=true])]:hover:text-amber-50";

// A name that opens a panel: looks like text, underlines on hover and shows a focus ring.
export const TEXT_BUTTON_CLASS =
  "text-left underline-offset-2 [@media(hover:hover)]:[&:not([aria-disabled=true])]:hover:underline [@media(hover:hover)]:[&:not([aria-disabled=true])]:hover:text-white focus-visible:outline focus-visible:outline-2 focus-visible:outline-white";

// The card's bg-white/10 blended over the dark page gradient, as a solid
// colour, so scrolled cells in a sticky column do not show through.
export const CARD_SOLID_BG_CLASS = "bg-[#353745]";

export const FAINT_TEXT_CLASS = "text-white/45";

// The sticky label column sits over the cells when the table scrolls sideways.
// Its edge is an absolutely positioned line, shown only once the scroll container
// reports data-edge="on" (see CashflowScroll). A pseudo-element adds no width.
export const STICKY_EDGE_CLASS = `sticky left-0 z-10 after:pointer-events-none after:absolute after:inset-y-0 after:right-0 after:w-px group-data-[edge=on]/scroll:after:bg-white/10 ${HOVER_STICKY_CLASS}`;
export const CELL_BORDER_CLASS = "border-t border-white/10";
export const HEADER_CELL_CLASS = "whitespace-nowrap px-3 py-2 text-right font-normal text-white/75";
export const BODY_CELL_CLASS = `whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right ${HOVER_CELL_CLASS}`;

export const GOOD_TEXT_CLASS = "text-emerald-300";
export const BAD_TEXT_CLASS = "text-rose-300";
export const GOOD_DOT_CLASS = "bg-emerald-300";
export const BAD_DOT_CLASS = "bg-rose-300";
export const GOOD_CARD_CLASS = "border-emerald-300/30 bg-emerald-500/10";
export const BAD_CARD_CLASS = "border-rose-300/40 bg-rose-500/10";
export const GOOD_HEADING_CLASS = "text-emerald-100";
export const BAD_HEADING_CLASS = "text-rose-100";
export const GOOD_BODY_CLASS = "text-emerald-50/85";
export const BAD_BODY_CLASS = "text-rose-50/85";
export const GOOD_BAR_CLASS = "bg-emerald-300/60";
export const BAD_BAR_CLASS = "bg-rose-300/70";
export const GOOD_STROKE_CLASS = "stroke-emerald-300";
export const BAD_STROKE_CLASS = "stroke-rose-300";
export const NEUTRAL_STROKE_CLASS = "stroke-white/50";
export const TRACK_STROKE_CLASS = "stroke-white/10";

// Indents a sub-line under its parent line in a detail list.
export const DETAIL_INDENT_CLASS = "pl-6";
