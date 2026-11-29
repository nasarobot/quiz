import { Navigate, Route, Routes } from 'react-router'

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

      {/* Players have no account: these pages are public. */}
      <Route path="/play" element={<JoinPage />} />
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

      {/* "/" and any unknown path go to the quiz list (or login, via RequireAuth). */}
      <Route path="*" element={<Navigate to="/quizzes" replace />} />
    </Routes>
  )
}
