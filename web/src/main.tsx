import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import './index.css'
import { ApiError, errorMessage, useSession } from './lib/api'
import { SideProvider } from './lib/side'
import { ViewerContext, type Viewer } from './lib/viewer'
import { OwnerOnly, Panel, SiteLayout } from './components/Layout'
import { Button, ErrorNote, Spinner, ToastProvider } from './components/ui'
import { ConsentPage, LoginPage, SetupPage } from './pages/Auth'
import { DiscoverPage } from './pages/Discover'
import { GroupPage } from './pages/Group'
import { GroupsPage, ManageGroupsPage } from './pages/Groups'
import { TimelinePage } from './pages/Timeline'
import { InsightsPage } from './pages/Insights'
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
    noAuth: data.no_auth,
    domain: data.domain,
    baseURL: data.base_url,
    profilePath: data.profile_path || '/',
    profile: data.profile,
    unread: data.unread ?? 0,
    version: data.version,
    update: data.update,
  }
  // Until the owner has registered a passkey there is no site to show,
  // unless signing in without one is allowed.
  const needsSetup = data.setup && !data.owner && !data.no_auth
  if (needsSetup && location.pathname !== '/setup') {
    return <Navigate to="/setup" replace />
  }

  return (
    <ViewerContext.Provider value={viewer}>
      <SideProvider>
        <Routes>
          <Route path="/setup" element={<SetupPage needed={needsSetup} />} />
          <Route path="/login" element={<LoginPage />} />
          <Route path="/oauth/authorize" element={<ConsentPage />} />

          <Route element={<SiteLayout />}>
            <Route path={viewer.profilePath} element={<ProfilePage />} />
            <Route path="/posts/:id" element={<ThreadPage />} />
            <Route path="/groups/:slug" element={<GroupPage />} />
            <Route path="/groups/:slug/about" element={<GroupPage about />} />
          </Route>

          <Route element={<OwnerOnly />}>
            <Route path="/timeline" element={<TimelinePage />} />
            <Route path="/discover" element={<DiscoverPage />} />
            <Route path="/notifications" element={<NotificationsPage />} />
            <Route path="/groups" element={<GroupsPage />} />
            <Route path="/manage-groups" element={<ManageGroupsPage />} />
            <Route path="/people" element={<PeoplePage />} />
            <Route path="/people/:domain" element={<PersonPage />} />
            <Route path="/people/:domain/posts/:id" element={<ThreadPage />} />
            <Route path="/people/:domain/groups/:slug" element={<GroupPage />} />
            <Route path="/people/:domain/groups/:slug/about" element={<GroupPage about />} />
            <Route path="/insights" element={<InsightsPage />} />
            <Route path="/settings" element={<SettingsPage />} />
          </Route>

          <Route path="*" element={<Navigate to={viewer.profilePath} replace />} />
        </Routes>
      </SideProvider>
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
