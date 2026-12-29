import { useState } from 'react'

/** A form that shows what changes elsewhere wherever nothing was typed. */
export function useFollowing<T extends Record<string, string | boolean>>(server: T) {
  const [{ seen, before, draft }, set] = useState({ seen: server, before: server, draft: server })
  const keys = Object.keys(server) as (keyof T)[]
  if (keys.some((k) => server[k] !== seen[k])) {
    const typed = Object.fromEntries(keys.filter((k) => draft[k] !== before[k]).map((k) => [k, draft[k]])) as Partial<T>
    set({ seen: server, before: server, draft: { ...server, ...typed } })
  }
  return {
    draft,
    before,
    change: (part: Partial<T>) => set((s) => ({ ...s, draft: { ...s.draft, ...part } })),
    saved: (value: T) => set((s) => ({ ...s, before: value, draft: value })),
  }
}
