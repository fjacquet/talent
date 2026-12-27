import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { Invitation } from './auth/Invitation'
import { SessionGate } from './auth/session'
import { AccountPage } from './accounts/AccountPage'
import { Accounts } from './accounts/Accounts'
import { NewAccount } from './accounts/NewAccount'
import { SharePage } from './accounts/Share'
import { Family } from './family/Family'
import { Home } from './home/Home'
import { ImportFlow } from './imports/ImportFlow'
import { LinesPage } from './linking/LinesPage'
import { MatchPage } from './linking/MatchPage'
import { EntryScreen } from './operations/EntryScreen'
import { OperationDetail } from './operations/OperationDetail'
import { OperationsScreen } from './operations/OperationList'
import { Reports } from './reports/Reports'
import { UndoProvider } from './operations/UndoDialog'
import { Categories } from './settings/Categories'
import { ExportData } from './settings/ExportData'
import { KnownNames } from './settings/KnownNames'
import { Logos } from './settings/Logos'
import { Payees } from './settings/Payees'
import { Settings } from './settings/Settings'
import { Shell } from './shell/Shell'
import { StatementPage } from './statements/StatementPage'
import { StatementsPage } from './statements/StatementsPage'
import { UpdatePrompt } from './UpdatePrompt'

export function App() {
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
                  {/* On their own: nothing else to reach for while typing. */}
                  <Route path="/operations/new" element={<EntryScreen />} />
                  <Route path="/operations/:id/edit" element={<EntryScreen />} />
                  <Route
                    path="*"
                    element={
                      <Shell>
                        <Routes>
                          <Route path="/" element={<Home />} />
                          <Route path="/operations" element={<OperationsScreen />} />
                          <Route path="/operations/:id" element={<OperationDetail />} />
                          <Route path="/accounts" element={<Accounts />} />
                          <Route path="/accounts/new" element={<NewAccount />} />
                          <Route path="/accounts/:id" element={<AccountPage />} />
                          <Route path="/accounts/:id/edit" element={<AccountPage edit />} />
                          <Route path="/accounts/:id/share" element={<SharePage />} />
                          <Route path="/accounts/:id/statements" element={<StatementsPage />} />
                          <Route path="/accounts/:id/statements/:statement" element={<StatementPage />} />
                          <Route path="/accounts/:id/lines" element={<LinesPage />} />
                          <Route path="/accounts/:id/lines/:line" element={<MatchPage />} />
                          <Route path="/settings/payees" element={<Payees />} />
                          <Route path="/reports" element={<Reports />} />
                          <Route path="/import/*" element={<ImportFlow />} />
                          <Route path="/settings" element={<Settings />} />
                          <Route path="/settings/family" element={<Family />} />
                          <Route path="/settings/categories" element={<Categories />} />
                          <Route path="/settings/known-names" element={<KnownNames />} />
                          <Route path="/settings/export" element={<ExportData />} />
                          <Route path="/settings/logos" element={<Logos />} />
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
