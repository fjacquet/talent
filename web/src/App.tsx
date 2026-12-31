import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { Invitation } from './auth/Invitation'
import { SessionGate } from './auth/session'
import { AccountPage } from './accounts/AccountPage'
import { Accounts } from './accounts/Accounts'
import { NewAccount } from './accounts/NewAccount'
import { PensionPage } from './accounts/PensionPage'
import { SharePage } from './accounts/Share'
import { BudgetScreen } from './budgets/BudgetForm'
import { Budgets } from './budgets/Budgets'
import { Claims } from './claims/Claims'
import { GoalScreen } from './budgets/GoalForm'
import { DeleteFamily } from './family/DeleteFamily'
import { NewFamily } from './family/NewFamily'
import { Family } from './family/Family'
import { NeedsNetwork } from './offline/Offline'
import { Check } from './home/Check'
import { Home } from './home/Home'
import { AllPositions } from './invest/AllPositions'
import { HoldingPage } from './invest/HoldingPage'
import { TradeScreen } from './invest/TradeForm'
import { ImportFlow } from './imports/ImportFlow'
import { LinesPage } from './linking/LinesPage'
import { LinesToLink } from './linking/LinesToLink'
import { MatchPage } from './linking/MatchPage'
import { EntryScreen } from './operations/EntryScreen'
import { OperationDetail } from './operations/OperationDetail'
import { OperationsScreen } from './operations/OperationList'
import { ForecastPage } from './reports/ForecastPage'
import { NetWorthPage } from './reports/NetWorthPage'
import { Reports } from './reports/Reports'
import { Tax } from './reports/Tax'
import { Year } from './reports/Year'
import { Leeway } from './home/Leeway'
import { UndoProvider } from './operations/UndoDialog'
import { Categories } from './settings/Categories'
import { ExportData } from './settings/ExportData'
import { KnownNames } from './settings/KnownNames'
import { Logos } from './settings/Logos'
import { Payees } from './settings/Payees'
import { Settings } from './settings/Settings'
import { AreaPage, AreasPage } from './shell/AreaPage'
import { Shell } from './shell/Shell'
import { ControlPage } from './statements/ControlPage'
import { ProjectPage, Projects } from './projects/Projects'
import { StatementPage } from './statements/StatementPage'
import { StatementsPage } from './statements/StatementsPage'
import { ReconcilePage } from './reconcile/ReconcilePage'
import { TodoPage } from './todo/TodoPage'
import { RegularPage } from './schedules/RegularPage'
import { Schedules } from './schedules/Schedules'
import { useAmountsHidden } from './theme'
import { UpdatePrompt } from './UpdatePrompt'

const online = (screen: React.ReactNode) => <NeedsNetwork>{screen}</NeedsNetwork>

export function App() {
  // Every screen is drawn again: what prints an amount reads the choice itself.
  useAmountsHidden()
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/invitation" element={<Invitation />} />
        <Route
          path="*"
          element={
            <SessionGate>
              <UndoProvider>
                <Routes>
                  <Route
                    path="*"
                    element={
                      <Shell>
                        <Routes>
                          <Route path="/" element={<Home />} />
                          <Route path="/todo" element={online(<TodoPage />)} />
                          <Route path="/check" element={<Check />} />
                          <Route path="/areas" element={<AreasPage />} />
                          <Route path="/areas/:id" element={<AreaPage />} />
                          <Route path="/bank/control" element={online(<ControlPage />)} />
                          <Route path="/bank/lines" element={online(<LinesToLink />)} />
                          <Route path="/bank/transfers" element={online(<ReconcilePage />)} />
                          <Route path="/pension" element={online(<PensionPage />)} />
                          <Route path="/operations" element={<OperationsScreen />} />
                          <Route path="/operations/new" element={<EntryScreen />} />
                          <Route path="/operations/:id" element={<OperationDetail />} />
                          <Route path="/operations/:id/edit" element={<EntryScreen />} />
                          <Route path="/claims" element={online(<Claims />)} />
                          <Route path="/schedules" element={<Schedules />} />
                          <Route path="/schedules/regular" element={online(<RegularPage />)} />
                          <Route path="/accounts" element={<Accounts />} />
                          <Route path="/accounts/new" element={online(<NewAccount />)} />
                          <Route path="/accounts/:id" element={<AccountPage />} />
                          <Route path="/accounts/:id/edit" element={online(<AccountPage edit />)} />
                          <Route path="/accounts/:id/share" element={online(<SharePage />)} />
                          <Route path="/accounts/:id/statements" element={online(<StatementsPage />)} />
                          <Route path="/accounts/:id/statements/:statement" element={online(<StatementPage />)} />
                          <Route path="/accounts/:id/lines" element={online(<LinesPage />)} />
                          <Route path="/accounts/:id/lines/:line" element={online(<MatchPage />)} />
                          <Route path="/accounts/:id/trade" element={online(<TradeScreen />)} />
                          <Route path="/accounts/:id/trade/:trade" element={online(<TradeScreen />)} />
                          <Route path="/holdings/:id" element={online(<HoldingPage />)} />
                          <Route path="/portfolio" element={online(<AllPositions />)} />
                          <Route path="/settings/payees" element={online(<Payees />)} />
                          <Route path="/reports" element={online(<Reports />)} />
                          <Route path="/reports/net-worth" element={online(<NetWorthPage />)} />
                          <Route path="/reports/forecast" element={online(<ForecastPage />)} />
                          <Route path="/reports/tax" element={online(<Tax />)} />
                          <Route path="/reports/year" element={online(<Year />)} />
                          <Route path="/reports/leeway" element={online(<Leeway />)} />
                          <Route path="/budgets" element={online(<Budgets />)} />
                          <Route path="/budgets/new" element={online(<BudgetScreen />)} />
                          <Route path="/budgets/:id" element={online(<BudgetScreen />)} />
                          <Route path="/projects" element={online(<Projects />)} />
                          <Route path="/projects/:id" element={online(<ProjectPage />)} />
                          <Route path="/goals/new" element={online(<GoalScreen />)} />
                          <Route path="/goals/:id" element={online(<GoalScreen />)} />
                          <Route path="/import/*" element={online(<ImportFlow />)} />
                          <Route path="/settings" element={<Settings />} />
                          <Route path="/settings/family" element={online(<Family />)} />
                          <Route path="/settings/family/new" element={online(<NewFamily />)} />
                          <Route path="/settings/family/delete" element={online(<DeleteFamily />)} />
                          <Route path="/settings/categories" element={online(<Categories />)} />
                          <Route path="/settings/known-names" element={online(<KnownNames />)} />
                          <Route path="/settings/export" element={online(<ExportData />)} />
                          <Route path="/settings/logos" element={online(<Logos />)} />
                          <Route path="*" element={<Navigate to="/" replace />} />
                        </Routes>
                      </Shell>
                    }
                  />
                </Routes>
              </UndoProvider>
            </SessionGate>
          }
        />
      </Routes>
      <UpdatePrompt />
    </BrowserRouter>
  )
}
