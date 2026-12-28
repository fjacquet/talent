// The way back of a screen: to « À faire » when it was opened from there, else the screen's own link.
import { ChevronLeft } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation } from 'react-router'

/** The state of a link of « À faire ». */
export const fromTodo = { from: '/todo' }

/** Where the screen was opened from, as its history entry says it. */
export const useCameFrom = () => (useLocation().state as { from?: string } | null)?.from

/** `from` is for a flow of several screens, which keeps what its first one was told. */
export function BackLink({ from, children }: { from?: string; children?: ReactNode }) {
  const { t } = useTranslation()
  const came = useCameFrom()
  if ((from ?? came) !== fromTodo.from) return children
  return (
    <Link to={fromTodo.from} className="back">
      <ChevronLeft aria-hidden="true" />
      {t('todo')}
    </Link>
  )
}
