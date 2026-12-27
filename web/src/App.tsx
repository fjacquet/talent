import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { Invitation } from './auth/Invitation'
import { SessionGate } from './auth/session'
import { AccountPage } from './accounts/AccountPage'
import { Accounts } from './accounts/Accounts'
import { NewAccount } from './accounts/NewAccount'
import { Home } from './home/Home'
import { Soon } from './pages/Soon'
import { Categories } from './settings/Categories'
import { Settings } from './settings/Settings'
import { Shell } from './shell/Shell'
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
              <Shell>
                <Routes>
                  <Route path="/" element={<Home />} />
                  <Route path="/operations" element={<Soon title="navOperations" />} />
                  <Route path="/operations/new" element={<Soon title="newOperation" />} />
                  <Route path="/accounts" element={<Accounts />} />
                  <Route path="/accounts/new" element={<NewAccount />} />
                  <Route path="/accounts/:id" element={<AccountPage />} />
                  <Route path="/settings" element={<Settings />} />
                  <Route path="/settings/categories" element={<Categories />} />
                  <Route path="*" element={<Navigate to="/" replace />} />
                </Routes>
              </Shell>
            </SessionGate>
          }
        />
      </Routes>
      <UpdatePrompt />
    </BrowserRouter>
  )
}
