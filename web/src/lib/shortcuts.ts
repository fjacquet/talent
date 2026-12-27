// Keys pressed alone, as in mockup 18. Character keys must be possible to switch off (WCAG 2.1.4).
import { useEffect, useRef } from 'react'

const stored = 'talent.singleKeys'

export function singleKeys(): boolean {
  try {
    return localStorage.getItem(stored) !== 'off'
  } catch {
    return true
  }
}

export function setSingleKeys(on: boolean) {
  try {
    if (on) localStorage.removeItem(stored)
    else localStorage.setItem(stored, 'off')
  } catch {
    // Not remembered.
  }
}

/** By lower-case key. Never while typing, with a dialog open or with a modifier. */
export function useKeys(keys: Record<string, () => void>) {
  const latest = useRef(keys)
  useEffect(() => {
    latest.current = keys
  })
  useEffect(() => {
    function press(event: KeyboardEvent) {
      if (event.defaultPrevented || event.repeat || event.ctrlKey || event.metaKey || event.altKey) return
      const run = latest.current[event.key.toLowerCase()]
      const typing = (event.target as Element).closest?.('input:not([type=checkbox], [type=radio]), textarea, select, [contenteditable]')
      if (!run || typing || document.querySelector('dialog[open]') || !singleKeys()) return
      // Else the letter is typed into the field that the key opens.
      event.preventDefault()
      run()
    }
    document.addEventListener('keydown', press)
    return () => document.removeEventListener('keydown', press)
  }, [])
}
