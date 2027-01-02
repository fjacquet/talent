// The files still to import, kept while the person leaves the import to enter a rejected row by hand.
import type { Queue } from './ImportFlow'

let wanted = false
let kept: { space: string; queue: Queue } | undefined

/** The next leaving of the import keeps its files. */
export const keepQueue = () => void (wanted = true)

export function leaveQueue(space: string, queue: Queue) {
  kept = wanted ? { space, queue } : undefined
  wanted = false
}

export const keptQueue = (space: string): Queue => (kept?.space === space ? kept.queue : { files: [], index: 0 })
