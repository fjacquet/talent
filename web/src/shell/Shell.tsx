import { House, List, Plus, Settings, Wallet } from 'lucide-react'
import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, NavLink, useLocation, useNavigate, useNavigationType } from 'react-router'
import { AuthScreen } from '../auth/AuthScreen'
import { RecoveryCodes } from '../auth/RecoveryCodes'
import { useKeys } from '../lib/shortcuts'
import { Network } from '../offline/Offline'
import { useUndo } from '../operations/UndoDialog'
import { Stale } from '../ui/Pending'
import { ShortcutsHelp } from '../ui/ShortcutsHelp'
import { Brand } from './Brand'

const newOperation = '/operations/new'

type Codes = { codes: string[]; onDone: () => void }

const ShowCodes = createContext<(codes: Codes) => void>(() => {})

/** New recovery codes take the whole screen: nothing to tap or go back to until they are kept. */
export const useShowCodes = () => useContext(ShowCodes)

/** The frame of the app: a bottom bar with + on a phone, a top bar from 900 px. */
export function Shell({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const navigation = useNavigationType()
  // Braces: scrollTo may answer a promise, which React would take for a clean-up.
  useEffect(() => {
    // Back or forward keeps its place.
    if (navigation !== 'POP') window.scrollTo(0, 0)
  }, [pathname])
  // Held here, above the routes: the browser's back button changes them and leaves the codes.
  const [shown, setShown] = useState<Codes>()
  if (shown) {
    return (
      <NewCodes
        codes={shown.codes}
        onDone={() => {
          setShown(undefined)
          shown.onDone()
        }}
      />
    )
  }
  return (
    <div className="shell">
      <Shortcuts />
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
          {/* On a phone, from the home screen: no sixth tab. */}
          <NavLink to="/budgets" className="wide">
            {t('budgets')}
          </NavLink>
          <NavLink to="/reports" className="wide">
            {t('reports')}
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
      <main>
        <Stale />
        <ShowCodes.Provider value={setShown}>{children}</ShowCodes.Provider>
        <Network />
      </main>
    </div>
  )
}

/** The keys that work on every screen of the app. */
function Shortcuts() {
  const navigate = useNavigate()
  const undo = useUndo()
  const [help, setHelp] = useState(false)
  // On a list already: its search, with the filters as they are.
  const search = () => {
    const field = document.querySelector<HTMLInputElement>('.search input')
    if (field) field.focus()
    else navigate('/operations', { state: { search: true } })
  }
  useKeys({
    n: () => navigate(newOperation),
    r: search,
    '/': search,
    z: undo,
    '?': () => setHelp(true),
  })
  return help && <ShortcutsHelp onClose={() => setHelp(false)} />
}

function NewCodes({ codes, onDone }: Codes) {
  const { t } = useTranslation()
  // The dialog that asked for them is gone: without this, the focus is nowhere.
  useEffect(() => document.querySelector('h1')?.focus(), [])
  return (
    <AuthScreen title={t('codesTitle')}>
      <RecoveryCodes codes={codes} done={t('done')} onDone={onDone} />
    </AuthScreen>
  )
}
