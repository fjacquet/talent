// Where everything is: one area for each trade, with its screens, what one does there and what it has left
// to do. The menus of the computer and of the phone and the pages of the areas all read it, and a test holds
// every screen of the app to it.
import { ChartColumn, Landmark, List, PiggyBank, Settings, TrendingUp, type LucideIcon } from 'lucide-react'

type AreaId = 'daily' | 'bank' | 'budget' | 'invest' | 'reports' | 'settings'

/** The steps of « À faire ». */
export type Step = 'import' | 'classify' | 'names' | 'tie' | 'check' | 'confirm' | 'loan' | 'claim' | 'budget'

/** `also` are the addresses of its details. */
type Screen = { to: string; label: string; also?: readonly string[] }

export type Area = { id: AreaId; to: string; label: string; icon: LucideIcon; screens: readonly Screen[]; actions: readonly Screen[]; steps: readonly Step[] }

export const areas: readonly Area[] = [
  {
    id: 'daily',
    to: '/areas/daily',
    label: 'areaDaily',
    icon: List,
    screens: [
      { to: '/operations', label: 'navOperations' },
      { to: '/claims', label: 'claims' },
      { to: '/settings/payees', label: 'payees' },
    ],
    actions: [{ to: '/operations/new', label: 'newOperation' }],
    steps: ['classify', 'claim'],
  },
  {
    id: 'bank',
    to: '/areas/bank',
    label: 'areaBank',
    icon: Landmark,
    screens: [
      { to: '/import', label: 'import' },
      { to: '/bank/control', label: 'bankControl' },
      { to: '/bank/lines', label: 'bankLines' },
      { to: '/bank/transfers', label: 'reconcile' },
      { to: '/settings/known-names', label: 'knownNames' },
    ],
    actions: [{ to: '/import', label: 'importStatement' }],
    steps: ['import', 'names', 'tie', 'check'],
  },
  {
    id: 'budget',
    to: '/areas/budget',
    label: 'navBudget',
    icon: PiggyBank,
    screens: [
      { to: '/budgets', label: 'budgets' },
      { to: '/budgets#goals', label: 'navGoals', also: ['/goals'] },
      { to: '/projects', label: 'projects' },
      { to: '/schedules', label: 'schedules' },
      { to: '/schedules/regular', label: 'regulars' },
      { to: '/reports/forecast', label: 'forecast', also: ['/reports/leeway'] },
    ],
    actions: [
      { to: '/budgets/new', label: 'newBudget' },
      { to: '/goals/new', label: 'newGoal' },
    ],
    steps: ['confirm', 'loan', 'budget'],
  },
  {
    id: 'invest',
    to: '/areas/invest',
    label: 'areaInvest',
    icon: TrendingUp,
    screens: [
      { to: '/portfolio', label: 'marketTitle', also: ['/holdings'] },
      { to: '/pension', label: 'pension' },
    ],
    actions: [],
    steps: [],
  },
  {
    id: 'reports',
    to: '/areas/reports',
    label: 'areaReports',
    icon: ChartColumn,
    screens: [
      { to: '/reports', label: 'spendingReport' },
      { to: '/reports/net-worth', label: 'netWorth' },
      { to: '/reports/year', label: 'yearSummary' },
      { to: '/reports/tax', label: 'taxFile' },
    ],
    actions: [],
    steps: [],
  },
  {
    id: 'settings',
    // Its page is that of the settings themselves.
    to: '/settings',
    label: 'navSettings',
    icon: Settings,
    screens: [
      { to: '/settings/family', label: 'family' },
      { to: '/settings/categories', label: 'categories' },
      { to: '/settings/logos', label: 'logos' },
      { to: '/settings/export', label: 'exportTitle' },
    ],
    actions: [],
    steps: [],
  },
]

/** The screens that serve every trade, and so are in no area. */
export const unplaced: readonly string[] = ['/', '/todo', '/check', '/areas', '/accounts', '/invitation']

type Place = { area: Area; screen?: Screen }

/** The area and the screen of an address: the longest that begins it, a part of a page before its page. */
export function placeOf(pathname: string, hash = ''): Place | undefined {
  const reach = (to: string) => {
    const [path, part] = to.split('#')
    return (pathname === path || pathname.startsWith(`${path}/`)) && (!part || hash === `#${part}`) ? to.length : 0
  }
  const places = areas.flatMap((area): (Place & { length: number })[] => [
    { area, length: reach(area.to) },
    ...area.screens.map((screen) => ({ area, screen, length: Math.max(...[screen.to, ...(screen.also ?? [])].map(reach)) })),
  ])
  const best = places.reduce((a, b) => (b.length > a.length ? b : a))
  return best.length ? { area: best.area, screen: best.screen } : undefined
}
