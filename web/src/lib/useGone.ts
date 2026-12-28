import { useEffect, useRef } from 'react'

/** True once the screen is left, for what goes on after an answer. */
export function useGone() {
  const gone = useRef(false)
  useEffect(() => {
    // Set again: in development the effect runs twice.
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])
  return gone
}
