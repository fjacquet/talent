import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { Invitation } from './auth/Invitation'
import { SessionGate } from './auth/session'
import { Home } from './pages/Home'
import { Settings } from './pages/Settings'
import { Soon } from './pages/Soon'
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
                  <Route path="/accounts" element={<Soon title="navAccounts" />} />
                  <Route path="/settings" element={<Settings />} />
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
