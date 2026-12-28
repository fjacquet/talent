import { useState } from 'react'

/** The kind of chart of a screen, kept on the device; the first when nothing, or something else, is kept. */
export function useChart<T extends string>(where: string, kinds: readonly [T, ...T[]]): [T, (kind: T) => void] {
  const key = `talent.chart.${where}`
  const [kind, setKind] = useState<T>(() => {
    try {
      const kept = localStorage.getItem(key) as T
      return kinds.includes(kept) ? kept : kinds[0]
    } catch {
      return kinds[0]
    }
  })
  return [
    kind,
    (chosen) => {
      setKind(chosen)
      try {
        localStorage.setItem(key, chosen)
      } catch {
        // Refused: the choice lasts as long as the screen.
      }
    },
  ]
}
