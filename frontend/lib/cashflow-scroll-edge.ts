// True once a table's scroll container is scrolled sideways, so its pinned
// column shows an edge. iOS overscroll can report a negative scrollLeft, which
// means the table is at rest.
export function isScrolledSideways(scrollLeft: number): boolean {
  return scrollLeft > 0;
}
