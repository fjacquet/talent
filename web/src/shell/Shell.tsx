import { useQuery } from '@tanstack/react-query'
import { ChevronDown, CircleCheck, Grid2x2, House, Layers, ListChecks, Minimize2, Plus, Settings, SlidersHorizontal, Wallet, type LucideIcon } from 'lucide-react'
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
import { chooseMode, useMenu, useMode } from '../theme'
import { Stale } from '../ui/Pending'
import { Money } from '../ui/Money'
import { ShortcutsHelp } from '../ui/ShortcutsHelp'
import { useChart } from '../ui/useChart'
import { placed } from '../ui/popover'
import { useWide } from '../ui/useWide'
import { areas, placeOf, type Area } from './areas'
import { Brand } from './Brand'
import { Eye } from './Eye'
import { FamilyChoice } from './FamilyChoice'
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

/** The frame of the app: a bottom bar with + on a phone; from 900 px the areas and their screens, in a column or a bar at the top. */
export function Shell({ children }: { children: ReactNode }) {
  const { pathname, hash } = useLocation()
  const wide = useWide()
  // While typing: no key that would leave the form, and nothing over its button.
  const entering = /^\/operations\/(new|[^/]+\/edit)$/.test(pathname)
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
    <div className={entering ? 'shell entering' : 'shell'}>
      {!entering && <Shortcuts />}
      {/* One of the two only: a screen reader hears one navigation. */}
      {wide ? <Column /> : <Bar />}
      <main>
        {!entering && <Stale />}
        <ShowCodes.Provider value={setShown}>{children}</ShowCodes.Provider>
        {!entering && <Network />}
      </main>
    </div>
  )
}

/** The screens of the phone's bar: the wheel of the settings is at their top. */
const wheeled = ['/', '/check', '/reports/forecast', '/areas', '/accounts']

/** On a phone: what one does there, or in the advanced mode everything. Each says how to pass to the other. */
function Bar() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const plus = useNewOperation()
  const { pathname, hash } = useLocation()
  const advanced = useMode() === 'advanced'
  const place = placeOf(pathname, hash)
  const under = (path: string) => `${pathname}/`.startsWith(`${path}/`)
  const pass = () => {
    chooseMode(advanced ? 'simple' : 'advanced')
    navigate(advanced ? '/' : '/areas')
  }
  const simulating = place?.screen?.to === '/reports/forecast'
  return (
    <header className="topbar">
      <Brand />
      <FamilyChoice />
      <Eye />
      {wheeled.includes(pathname) && (
        <Link to="/settings" className="wheel" aria-label={t('navSettings')}>
          <Settings aria-hidden="true" />
        </Link>
      )}
      <nav aria-label={t('mainNavigation')}>
        <Entry to="/" icon={House} label={t('navHome')} />
        {advanced ? (
          <Entry to="/areas" icon={Grid2x2} label={t('areas')} current={under('/areas') || !!place} />
        ) : (
          <Entry to="/check" icon={CircleCheck} label={t('navCheck')} current={['/check', '/accounts', '/operations', '/portfolio', '/holdings'].some(under)} />
        )}
        {/* Pressed on the entry itself, it would empty what is typed. */}
        <Link to={plus} className="plus" aria-label={t('newOperation')} onClick={(event) => pathname === newOperation && event.preventDefault()}>
          <Plus aria-hidden="true" />
        </Link>
        {advanced ? (
          <Entry to="/accounts" icon={Wallet} label={t('navAccounts')} />
        ) : (
          <Entry to="/reports/forecast" icon={SlidersHorizontal} label={t('navSimulate')} current={simulating} />
        )}
        <button type="button" onClick={pass} aria-label={t(advanced ? 'modeSimpleAll' : 'modeAdvancedAll')}>
          {advanced ? <Minimize2 aria-hidden="true" /> : <Layers aria-hidden="true" />}
          {t(advanced ? 'modeSimple' : 'modeAdvanced')}
        </button>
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

/** On a computer, to work: the areas, at the left or at the top as chosen, each with its screens. */
function Column() {
  const { t } = useTranslation()
  const top = useMenu() === 'top'
  const plus = useNewOperation()
  const Group = top ? Drop : Fold
  const groups = useShortcuts()
  const { pathname, hash } = useLocation()
  const here = placeOf(pathname, hash)
  const under = (path: string) => `${pathname}/`.startsWith(`${path}/`)
  const group = (area: Area) => (
    <Group key={area.id} id={area.id} to={area.to} icon={area.icon} label={t(area.label)} said={t('areaScreens', { area: t(area.label) })} here={here?.area !== area ? undefined : here.screen ? 'inside' : 'page'}>
      <Screens area={area} shown={here?.screen?.to} />
    </Group>
  )
  return (
    <header ref={top ? measured : undefined} className={top ? 'menubar' : 'sidebar'}>
      <Brand />
      <FamilyChoice />
      <Eye />
      <nav aria-label={t('mainNavigation')}>
        <Link to={plus} className="button primary">
          <Plus aria-hidden="true" />
          {t('newOperation')}
        </Link>
        <Todo />
        <Entry to="/" icon={House} label={t('navHome')} />
        {areas.filter((area) => area.id !== 'settings').map(group)}
        <Group
          id="accounts"
          to="/accounts"
          icon={Wallet}
          label={t('navAccounts')}
          said={t('accountShortcuts')}
          usual="open"
          here={!under('/accounts') ? undefined : groups.some((s) => s.accounts.some((a) => under(`/accounts/${a.id}`))) ? 'inside' : 'page'}
        >
          {groups.length > 0 && <ShortcutList groups={groups} />}
        </Group>
        {/* Last: what one seldom opens. */}
        {areas.filter((area) => area.id === 'settings').map(group)}
      </nav>
    </header>
  )
}

/** The screens of an area, the one shown marked. */
function Screens({ area, shown }: { area: Area; shown?: string }) {
  const { t } = useTranslation()
  return (
    <ul className="screens" aria-label={t(area.label)}>
      {area.screens.map(({ to, label }) => (
        <li key={to}>
          {/* Not NavLink: two of them may share the path of their page. */}
          <Link to={to} aria-current={shown === to ? 'page' : undefined}>
            {t(label)}
          </Link>
        </li>
      ))}
    </ul>
  )
}

type GroupProps = {
  id: string
  to: string
  icon: LucideIcon
  label: string
  /** What its button says to a screen reader. */
  said: string
  /** Its own page is shown, or one of its screens. */
  here?: 'page' | 'inside'
  usual?: 'open' | 'shut'
  /** Nothing: no button. */
  children: ReactNode
}

/** In the column: a name that leads to its page, and under it, unless folded, its screens. That of the screen shown opens. */
function Fold({ id, to, icon, label, said, here, usual = 'shut', children }: GroupProps) {
  const [kept, keep] = useChart(`menu-${id}`, usual === 'open' ? ['open', 'shut'] : ['shut', 'open'])
  // What was pressed holds until one goes to another place.
  const [pressed, press] = useState<{ here: typeof here; open: boolean }>()
  if (pressed && pressed.here !== here) press(undefined)
  const open = !!children && (pressed ? pressed.open : (!!here && usual === 'shut') || kept === 'open')
  return (
    <>
      <div className="entry-fold">
        <Entry to={to} icon={icon} label={label} current={here === 'page' || (here === 'inside' && !open)} />
        {children && (
          <button
            type="button"
            className="fold"
            aria-expanded={open}
            aria-label={said}
            onClick={() => {
              press({ here, open: !open })
              keep(open ? 'shut' : 'open')
            }}
          >
            <ChevronDown aria-hidden="true" />
          </button>
        )}
      </div>
      {open && <div className="shortcuts">{children}</div>}
    </>
  )
}

/** In the bar at the top, the same under a button. The browser closes it on Escape or a click elsewhere. */
function Drop({ id, to, icon, label, said, here, children }: GroupProps) {
  const { pathname, hash } = useLocation()
  const panel = useRef<HTMLDivElement>(null)
  useEffect(() => panel.current?.hidePopover(), [pathname, hash])
  // The arrows open it and go from one entry to the next, round the ends.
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
      <Entry to={to} icon={icon} label={label} current={!!here} />
      {children && (
        <button type="button" className="fold" popoverTarget={`menu-${id}`} aria-label={said} onKeyDown={arrows}>
          <ChevronDown aria-hidden="true" />
        </button>
      )}
      <div
        id={`menu-${id}`}
        ref={panel}
        popover="auto"
        className="shortcuts"
        onKeyDown={arrows}
        onBeforeToggle={placed}
        // The one already shown changes no address.
        onClick={(event) => (event.target as Element).closest('a') && panel.current!.hidePopover()}
      >
        {children}
      </div>
    </div>
  )
}

/** The accounts that are neither hidden nor closed, as their page lists them. */
function useShortcuts() {
  const { space } = useSession()
  const list = useQuery(accountsQuery(space.id)).data?.accounts ?? []
  return sections(list).filter((s) => s.kind === 'group')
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

type EntryProps = { to: string; icon: LucideIcon; label: string; current?: boolean; children?: ReactNode }

/** A screen of the menu, marked while it or one under it is shown, or when `current` says so. */
function Entry({ to, icon: Icon, label, current, children }: EntryProps) {
  const said = (
    <>
      <Icon aria-hidden="true" />
      {label}
      {children}
    </>
  )
  return current === undefined ? (
    <NavLink to={to} end={to === '/'}>
      {said}
    </NavLink>
  ) : (
    <Link to={to} aria-current={current ? 'page' : undefined}>
      {said}
    </Link>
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
