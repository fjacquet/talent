import { useQuery } from '@tanstack/react-query'
import { CalendarClock, ChartColumn, ChevronDown, FileUp, House, List, ListChecks, PiggyBank, Plus, Settings, Target, TrendingUp, Wallet, type LucideIcon } from 'lucide-react'
import { createContext, useContext, useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, NavLink, useLocation, useNavigate, useNavigationType } from 'react-router'
import { AccountMark } from '../accounts/AccountMark'
import { sections } from '../accounts/arrange'
import { Balance } from '../accounts/Balance'
import { accountsQuery } from '../api/queries'
import { AuthScreen } from '../auth/AuthScreen'
import { RecoveryCodes } from '../auth/RecoveryCodes'
import { useSession } from '../auth/session'
import { useKeys } from '../lib/shortcuts'
import { Estimate, Network } from '../offline/Offline'
import { useUndo } from '../operations/UndoDialog'
import { useMenu } from '../theme'
import { Stale } from '../ui/Pending'
import { Money } from '../ui/Money'
import { ShortcutsHelp } from '../ui/ShortcutsHelp'
import { useChart } from '../ui/useChart'
import { useWide } from '../ui/useWide'
import { Brand } from './Brand'
import { useTodoCount } from '../todo/useTodo'

const newOperation = '/operations/new'

/** « + » on the page of an account or of a security comes with it chosen. */
function useNewOperation() {
  const [, of, id] = /^\/(accounts|holdings)\/([^/]+)/.exec(useLocation().pathname) ?? []
  return id && id !== 'new' ? `${newOperation}?${of === 'accounts' ? 'account' : 'holding'}=${id}` : newOperation
}

type Codes = { codes: string[]; onDone: () => void }

const ShowCodes = createContext<(codes: Codes) => void>(() => {})

/** New recovery codes take the whole screen: nothing to tap or go back to until they are kept. */
export const useShowCodes = () => useContext(ShowCodes)

/** The frame of the app: a bottom bar with + on a phone; from 900 px every screen named, in a column or a bar at the top. */
export function Shell({ children }: { children: ReactNode }) {
  const { pathname, hash } = useLocation()
  const wide = useWide()
  const navigation = useNavigationType()
  // Braces: scrollTo may answer a promise, which React would take for a clean-up.
  useEffect(() => {
    // Back or forward keeps its place, and a part of a page that is asked for is shown by the page.
    if (navigation !== 'POP' && !hash) window.scrollTo(0, 0)
  }, [pathname, hash])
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
      {/* One of the two only: a screen reader hears one navigation. */}
      {wide ? <Column /> : <Bar />}
      <main>
        <Stale />
        <ShowCodes.Provider value={setShown}>{children}</ShowCodes.Provider>
        <Network />
      </main>
    </div>
  )
}

/** The goals are a part of the page of budgets, or a goal of its own. */
const onGoals = (pathname: string, hash: string) => pathname.startsWith('/goals') || (pathname === '/budgets' && hash === '#goals')

/** The screens of the phone's bar: the wheel of the settings is at their top. */
const wheeled = ['/', '/operations', '/budgets', '/accounts']

/** On a phone, to look: five entries, and the settings behind a wheel. */
function Bar() {
  const { t } = useTranslation()
  const plus = useNewOperation()
  const { pathname } = useLocation()
  const budget = pathname.startsWith('/budgets') || pathname.startsWith('/goals')
  return (
    <header className="topbar">
      <Brand />
      {wheeled.includes(pathname) && (
        <Link to="/settings" className="wheel" aria-label={t('navSettings')}>
          <Settings aria-hidden="true" />
        </Link>
      )}
      <nav aria-label={t('mainNavigation')}>
        <Entry to="/" icon={House} label={t('navHome')} />
        <Entry to="/operations" icon={List} label={t('navOperations')} />
        <Link to={plus} className="plus" aria-label={t('newOperation')}>
          <Plus aria-hidden="true" />
        </Link>
        <Link to="/budgets" aria-current={budget ? 'page' : undefined}>
          <PiggyBank aria-hidden="true" />
          {t('navBudget')}
        </Link>
        <Entry to="/accounts" icon={Wallet} label={t('navAccounts')} />
      </nav>
    </header>
  )
}

/** The bar stays at the top: its height, which changes with the width, is left clear of it. */
function measured(bar: HTMLElement) {
  const root = document.documentElement
  const watch = new ResizeObserver(() => root.style.setProperty('--menubar', `${bar.offsetHeight}px`))
  watch.observe(bar)
  return () => {
    watch.disconnect()
    root.style.removeProperty('--menubar')
  }
}

/** On a computer, to work: every screen named, at the left or at the top as chosen. */
function Column() {
  const { t } = useTranslation()
  const top = useMenu() === 'top'
  const plus = useNewOperation()
  const { pathname, hash } = useLocation()
  const goals = onGoals(pathname, hash)
  const budget = pathname.startsWith('/budgets') && !goals
  return (
    <header ref={top ? measured : undefined} className={top ? 'menubar' : 'sidebar'}>
      <Brand />
      <nav aria-label={t('mainNavigation')}>
        <Link to={plus} className="button primary">
          <Plus aria-hidden="true" />
          {t('newOperation')}
        </Link>
        <Todo />
        <Entry to="/" icon={House} label={t('navHome')} />
        <Entry to="/operations" icon={List} label={t('navOperations')} />
        <Entry to="/schedules" icon={CalendarClock} label={t('schedules')} />
        <Entry to="/import" icon={FileUp} label={t('import')} />
        {/* Not NavLink: the two share the path of their page. */}
        <Link to="/budgets" aria-current={budget ? 'page' : undefined}>
          <PiggyBank aria-hidden="true" />
          {t('navBudget')}
        </Link>
        <Link to="/budgets#goals" aria-current={goals ? 'page' : undefined}>
          <Target aria-hidden="true" />
          {t('navGoals')}
        </Link>
        {top ? <AccountMenu /> : <AccountShortcuts />}
        <Entry to="/portfolio" icon={TrendingUp} label={t('marketTitle')} />
        <Entry to="/reports" icon={ChartColumn} label={t('reports')} />
        <Entry to="/settings" icon={Settings} label={t('navSettings')} />
      </nav>
    </header>
  )
}

/** The accounts that are neither hidden nor closed, as their page lists them. */
function useShortcuts() {
  const { space } = useSession()
  const list = useQuery(accountsQuery(space.id)).data?.accounts ?? []
  return sections(list).filter((s) => s.kind === 'group')
}

/** « Comptes » and under it, unless folded, its shortcuts. */
function AccountShortcuts() {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const [fold, setFold] = useChart('menu-accounts', ['open', 'shut'])
  const groups = useShortcuts()
  const open = fold === 'open' && groups.length > 0
  // A shortcut to the screen shown is the current one, in place of « Comptes ».
  const shortcut = open && groups.some((s) => s.accounts.some((a) => `${pathname}/`.startsWith(`/accounts/${a.id}/`)))
  return (
    <>
      <div className="entry-fold">
        <NavLink to="/accounts" end={shortcut}>
          <Wallet aria-hidden="true" />
          {t('navAccounts')}
        </NavLink>
        {groups.length > 0 && (
          <button type="button" className="fold" aria-expanded={open} aria-label={t('accountShortcuts')} onClick={() => setFold(open ? 'shut' : 'open')}>
            <ChevronDown aria-hidden="true" />
          </button>
        )}
      </div>
      {open && (
        <div className="shortcuts">
          <ShortcutList groups={groups} />
        </div>
      )}
    </>
  )
}

/** In the bar at the top, the shortcuts are a menu under « Comptes ». The browser closes it on Escape or a click elsewhere. */
function AccountMenu() {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const groups = useShortcuts()
  const panel = useRef<HTMLDivElement>(null)
  useEffect(() => panel.current?.hidePopover(), [pathname])
  // The arrows open it and go from one account to the next, round the ends.
  const arrows = (event: KeyboardEvent) => {
    const step = event.key === 'ArrowDown' ? 1 : event.key === 'ArrowUp' ? -1 : 0
    if (!step) return
    event.preventDefault()
    panel.current!.showPopover()
    const links = [...panel.current!.querySelectorAll('a')]
    const at = links.indexOf(document.activeElement as HTMLAnchorElement)
    links.at(at < 0 ? Math.min(step, 0) : (at + step) % links.length)?.focus()
  }
  return (
    <div className="entry-fold">
      <NavLink to="/accounts">
        <Wallet aria-hidden="true" />
        {t('navAccounts')}
      </NavLink>
      {groups.length > 0 && (
        <button type="button" className="fold" popoverTarget="account-menu" aria-label={t('accountShortcuts')} onKeyDown={arrows}>
          <ChevronDown aria-hidden="true" />
        </button>
      )}
      <div
        id="account-menu"
        ref={panel}
        popover="auto"
        className="shortcuts"
        onKeyDown={arrows}
        // For the browsers that cannot anchor it to its button.
        onBeforeToggle={(event) => {
          const panel = event.currentTarget
          const at = panel.previousElementSibling!.getBoundingClientRect()
          panel.style.setProperty('--menu-top', `${at.bottom}px`)
          panel.style.setProperty('--menu-left', `${at.left}px`)
        }}
        // The one already shown changes no address.
        onClick={(event) => (event.target as Element).closest('a') && panel.current!.hidePopover()}
      >
        <ShortcutList groups={groups} />
      </div>
    </div>
  )
}

function ShortcutList({ groups }: { groups: ReturnType<typeof useShortcuts> }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const named = groups.some((s) => s.group)
  return groups.map(({ group, accounts }) => (
    <div key={group}>
      {named && <p>{group || t('noGroup')}</p>}
      <ul aria-label={named ? group || t('noGroup') : t('accountShortcuts')}>
        {accounts.map((account) => (
          <li key={account.id}>
            <NavLink to={`/accounts/${account.id}`}>
              <AccountMark account={account} space={space.id} />
              <span className="name">{account.name}</span>
              {/* Without the cents, to fit on the line; a screen reader has them. */}
              {account.balance && (
                <>
                  <span aria-hidden="true">
                    <Money value={account.balance.amount} currency={account.currency} round />
                  </span>
                  <span className="sr-only">
                    <Balance currency={account.currency} amount={account.balance.amount} />
                  </span>
                </>
              )}
              <Estimate account={account} />
            </NavLink>
          </li>
        ))}
      </ul>
    </div>
  ))
}

/** What is left to do, first, with its number while there is something. */
function Todo() {
  const { t } = useTranslation()
  const count = useTodoCount()
  return (
    <Entry to="/todo" icon={ListChecks} label={t('todo')}>
      {!!count && (
        <>
          <span className="count" aria-hidden="true">
            {count}
          </span>
          <span className="sr-only">, {t('todoCount', { count })}</span>
        </>
      )}
    </Entry>
  )
}

/** A screen of the menu, marked while it or one under it is shown. */
function Entry({ to, icon: Icon, label, children }: { to: string; icon: LucideIcon; label: string; children?: ReactNode }) {
  return (
    <NavLink to={to} end={to === '/'}>
      <Icon aria-hidden="true" />
      {label}
      {children}
    </NavLink>
  )
}

/** The keys that work on every screen of the app. */
function Shortcuts() {
  const navigate = useNavigate()
  const plus = useNewOperation()
  const undo = useUndo()
  const [help, setHelp] = useState(false)
  // On a list already: its search, with the filters as they are.
  const search = () => {
    const field = document.querySelector<HTMLInputElement>('.search input')
    if (field) field.focus()
    else navigate('/operations', { state: { search: true } })
  }
  useKeys({
    n: () => navigate(plus),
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
