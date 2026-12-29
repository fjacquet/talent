// The way back of a screen: to « À faire », an area or another screen when it was opened from there, else the
// screen's own link.
import { ChevronLeft } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation } from 'react-router'
import { placeOf } from '../shell/areas'

/** The state of a link to a screen that must lead back here. */
export const useHere = () => ({ from: useLocation().pathname })

/** Where the screen was opened from, as its history entry says it. */
export const useCameFrom = () => (useLocation().state as { from?: string } | null)?.from

/** `from` is for a flow of several screens, which keeps what its first one was told. */
export function BackLink({ from, children }: { from?: string; children?: ReactNode }) {
  const { t } = useTranslation()
  const came = useCameFrom()
  const to = from ?? came
  const place = to ? placeOf(to) : undefined
  const label = to === '/todo' ? 'todo' : (place?.screen?.label ?? place?.area.label)
  if (!to || !label) return children
  return (
    <Link to={to} className="back">
      <ChevronLeft aria-hidden="true" />
      {t(label)}
    </Link>
  )
}
