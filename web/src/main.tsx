import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import './index.css'
import { ApiError, errorMessage, useSession } from './lib/api'
import { ViewerContext, type Viewer } from './lib/viewer'
import { OwnerOnly, Panel, SiteLayout } from './components/Layout'
import { Button, ErrorNote, Spinner, ToastProvider } from './components/ui'
import { ConsentPage, LoginPage, SetupPage } from './pages/Auth'
import { GroupPage } from './pages/Group'
import { GroupsPage } from './pages/Groups'
import { HomePage } from './pages/Home'
import { NotificationsPage } from './pages/Notifications'
import { PeoplePage, PersonPage } from './pages/People'
import { ProfilePage } from './pages/Profile'
import { SettingsPage } from './pages/Settings'
import { ThreadPage } from './pages/Thread'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 20_000,
      // Asking again does not help when the answer was "no".
      retry: (count, error) => !(error instanceof ApiError && error.status >= 400 && error.status < 500) && count < 2,
    },
  },
})

function App() {
  const session = useSession()
  const location = useLocation()

  if (session.isLoading) {
    return (
      <div className="flex min-h-dvh items-center justify-center">
        <Spinner />
      </div>
    )
  }
  if (!session.data) {
    return (
      <Panel title="Atoll is not answering">
        <ErrorNote>{errorMessage(session.error)}</ErrorNote>
        <Button className="mt-4 w-full" onClick={() => session.refetch()}>
          Try again
        </Button>
      </Panel>
    )
  }

  const data = session.data
  const viewer: Viewer = {
    owner: data.owner,
    dev: data.dev,
    domain: data.domain,
    baseURL: data.base_url,
    profile: data.profile,
    unread: data.unread ?? 0,
  }
  // Until the owner has registered a passkey there is no site to show. A
  // development instance is used without one.
  const needsSetup = data.setup && !data.owner && !data.dev
  if (needsSetup && location.pathname !== '/setup') {
    return <Navigate to="/setup" replace />
  }

  return (
    <ViewerContext.Provider value={viewer}>
      <Routes>
        <Route path="/setup" element={<SetupPage needed={needsSetup} />} />
        <Route path="/login" element={<LoginPage />} />
        <Route path="/oauth/authorize" element={<ConsentPage />} />

        <Route element={<SiteLayout />}>
          <Route path="/" element={<ProfilePage />} />
          <Route path="/p/:id" element={<ThreadPage />} />
          <Route path="/g/:slug" element={<GroupPage />} />
        </Route>

        <Route element={<OwnerOnly />}>
          <Route path="/home" element={<HomePage />} />
          <Route path="/thread" element={<ThreadPage />} />
          <Route path="/notifications" element={<NotificationsPage />} />
          <Route path="/groups" element={<GroupsPage />} />
          <Route path="/group" element={<GroupPage />} />
          <Route path="/people" element={<PeoplePage />} />
          <Route path="/person" element={<PersonPage />} />
          <Route path="/settings" element={<SettingsPage />} />
        </Route>

        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </ViewerContext.Provider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <ToastProvider>
          <App />
        </ToastProvider>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
