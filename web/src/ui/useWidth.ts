import { useLayoutEffect, useState, type RefObject } from 'react'

/** The width of an element in pixels, followed as it changes; 320 before it is measured. */
export function useWidth(ref: RefObject<Element | null>): number {
  const [width, setWidth] = useState(320)
  // At every rendering: the element may come only after the first.
  useLayoutEffect(() => {
    if (!ref.current) return
    // A folded element has no width.
    const watch = new ResizeObserver(([seen]) => seen.contentRect.width && setWidth(seen.contentRect.width))
    watch.observe(ref.current)
    return () => watch.disconnect()
  })
  return width
}
