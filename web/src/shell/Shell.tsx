import { House, List, Plus, Settings, Wallet } from 'lucide-react'
import { useEffect, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, NavLink, useLocation } from 'react-router'
import { Brand } from './Brand'

const newOperation = '/operations/new'

/** The frame of the app: a bottom bar with + on a phone, a top bar from 900 px. */
export function Shell({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  // Braces: scrollTo may answer a promise, which React would take for a clean-up.
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])
  return (
    <div className="shell">
      <header className="topbar">
        <Brand />
        <nav aria-label={t('mainNavigation')}>
          <NavLink to="/" end>
            <House aria-hidden="true" />
            {t('navHome')}
          </NavLink>
          <NavLink to="/operations">
            <List aria-hidden="true" />
            {t('navOperations')}
          </NavLink>
          <Link to={newOperation} className="plus" aria-label={t('newOperation')}>
            <Plus aria-hidden="true" />
          </Link>
          <NavLink to="/accounts">
            <Wallet aria-hidden="true" />
            {t('navAccounts')}
          </NavLink>
          <NavLink to="/settings">
            <Settings aria-hidden="true" />
            {t('navSettings')}
          </NavLink>
        </nav>
        <Link to={newOperation} className="button primary add">
          <Plus aria-hidden="true" />
          {t('newOperation')}
        </Link>
      </header>
      <main>{children}</main>
    </div>
  )
}
