import { Navigate, Route, Routes } from 'react-router'

import Logout from './auth/Logout'
import RequireAuth from './auth/RequireAuth'
import Layout from './components/Layout'
import HostLivePage from './pages/HostLivePage'
import JoinPage from './pages/JoinPage'
import LoginPage from './pages/LoginPage'
import PlayerLivePage from './pages/PlayerLivePage'
import QuizEditorPage from './pages/QuizEditorPage'
import QuizListPage from './pages/QuizListPage'
import SessionResultsPage from './pages/SessionResultsPage'
import SignupPage from './pages/SignupPage'

/**
 * All routes. Nested <Route>s without a path wrap their children: RequireAuth checks login,
 * Layout adds the top bar, and each renders the matched child where it puts <Outlet />.
 */
export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/signup" element={<SignupPage />} />
      <Route path="/logout" element={<Logout />} />

      {/* Players have no account: these pages are public. The join page is the home page. */}
      <Route path="/" element={<JoinPage />} />
      <Route path="/play" element={<Navigate to="/" replace />} />
      <Route path="/play/:roomCode" element={<PlayerLivePage />} />

      <Route element={<RequireAuth />}>
        <Route element={<Layout />}>
          <Route path="/quizzes" element={<QuizListPage />} />
          <Route path="/quizzes/new" element={<QuizEditorPage />} />
          <Route path="/quizzes/:id/edit" element={<QuizEditorPage />} />
          <Route path="/host/sessions/:id" element={<HostLivePage />} />
          <Route path="/sessions/:id" element={<SessionResultsPage />} />
        </Route>
      </Route>

      {/* Any unknown path goes to the join page. */}
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
