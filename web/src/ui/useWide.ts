import { useSyncExternalStore } from 'react'

// From the width of a computer, the screens say more: the same figures, in detail.
const wide = '(min-width: 900px)'

export const useWide = () =>
  useSyncExternalStore(
    (changed) => {
      const media = matchMedia(wide)
      media.addEventListener('change', changed)
      return () => media.removeEventListener('change', changed)
    },
    () => matchMedia(wide).matches,
  )
