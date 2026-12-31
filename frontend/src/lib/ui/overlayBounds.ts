/** Space and CSS offsets for fixed popovers above or below a viewport anchor. */
export function overlayBounds(
  rect: Pick<DOMRect, 'top' | 'bottom'>,
  height: number,
  edge: number,
  gap: number,
  insetTop: number,
) {
  const start = insetTop + edge
  const end = height - edge
  const belowTop = Math.max(start, rect.bottom + gap)
  const aboveEnd = Math.min(end, rect.top - gap)
  return {
    above: Math.max(0, aboveEnd - start),
    below: Math.max(0, end - belowTop),
    aboveBottom: height - aboveEnd,
    belowTop,
  }
}
