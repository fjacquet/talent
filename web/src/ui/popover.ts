import type { ToggleEvent } from 'react'

/** For the browsers that cannot anchor a popover to its button, which comes just before it: where it stands. */
export function placed(event: ToggleEvent<HTMLElement>) {
  const panel = event.currentTarget
  const at = panel.previousElementSibling!.getBoundingClientRect()
  panel.style.setProperty('--menu-top', `${at.bottom}px`)
  panel.style.setProperty('--menu-left', `${at.left}px`)
}
